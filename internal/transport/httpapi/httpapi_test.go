package httpapi_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ogas1024/markhub/internal/adapter/crypto"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/store"
	"github.com/ogas1024/markhub/internal/transport/httpapi"
	"github.com/pquerna/otp/totp"
)

const testVersion = "v1.2.3-test"

func setupTestServer(t *testing.T) (*httpapi.Server, *core.Auth) {
	t.Helper()
	ctx := context.Background()
	st, err := store.Open(ctx, filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatalf("store.Open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	keyHex, _ := crypto.GenerateKeyHex()
	key, _ := crypto.ParseKey(keyHex)
	box, _ := crypto.NewSecretBox(key)

	auth := core.NewAuth(st, box, core.AuthOptions{
		MaxLoginFailures:  3,
		RateLimitWindow:   10 * time.Minute,
		RateLimitBaseLock: 5 * time.Minute,
		RateLimitMaxLock:  30 * time.Minute,
	})
	if _, err := auth.EnsureInitialAdmin(ctx, "ogas", "super-secret-password"); err != nil {
		t.Fatalf("EnsureInitialAdmin: %v", err)
	}

	lib := core.NewLibrary(st, core.LibraryOptions{})
	srv := httpapi.NewServer(auth, lib, httpapi.Config{Version: testVersion, SecureCookie: true, TrustProxy: false})
	return srv, auth
}

func doJSON(t *testing.T, handler http.Handler, method, path string, body any, headers map[string]string, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode body: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.RemoteAddr = "198.51.100.10:42424"
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	handler.ServeHTTP(rec, req)
	return rec
}

func TestA01PublicSecurityAndAuthLifecycle(t *testing.T) {
	t.Parallel()

	srv, _ := setupTestServer(t)
	h := srv.Handler()

	// 1. Healthz returns minimal ok with zero version fingerprint.
	rec := doJSON(t, h, http.MethodGet, "/healthz", nil, nil, nil)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"ok"`) {
		t.Fatalf("healthz: code=%d body=%s", rec.Code, rec.Body.String())
	}
	assertNoVersion := func(r *httptest.ResponseRecorder) {
		t.Helper()
		if strings.Contains(r.Body.String(), `"version"`) || strings.Contains(r.Body.String(), testVersion) {
			t.Fatal("public response leaked the server version")
		}
	}
	assertNoVersion(rec)

	// 2. Unauthenticated API calls return 401; OpenAPI/Docs must not be publicly exposed.
	for _, p := range []string{"/api/v1/auth/me", "/api/v1/tokens", "/api/v1/nonexistent"} {
		r := doJSON(t, h, http.MethodGet, p, nil, nil, nil)
		if r.Code != http.StatusUnauthorized {
			t.Fatalf("GET %s unauthenticated: got %d, want 401", p, r.Code)
		}
		assertNoVersion(r)
	}
	for _, p := range []string{"/openapi.json", "/docs"} {
		r := doJSON(t, h, http.MethodGet, p, nil, nil, nil)
		if strings.Contains(r.Body.String(), "openapi") || strings.Contains(r.Body.String(), "MarkHub API") {
			t.Fatalf("GET %s leaked OpenAPI schema publicly: %s", p, r.Body.String())
		}
	}

	// 3. Brute-force wrong password triggers 429 rate limit.
	for i := range 3 {
		r := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]string{
			"username": "ogas",
			"password": "bad-password",
		}, nil, nil)
		if r.Code != http.StatusUnauthorized {
			t.Fatalf("wrong password #%d: got %d, want 401", i+1, r.Code)
		}
		assertNoVersion(r)
	}
	r429 := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"username": "ogas",
		"password": "bad-password",
	}, nil, nil)
	if r429.Code != http.StatusTooManyRequests {
		t.Fatalf("expected 429 after 3 failures, got %d body=%s", r429.Code, r429.Body.String())
	}

	// 4. Fresh server for happy-path session + 2FA + API token boundaries.
	srv2, _ := setupTestServer(t)
	h2 := srv2.Handler()

	loginRec := doJSON(t, h2, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"username": "ogas",
		"password": "super-secret-password",
	}, nil, nil)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login: code=%d body=%s", loginRec.Code, loginRec.Body.String())
	}
	cookies := loginRec.Result().Cookies()
	if len(cookies) != 1 || !cookies[0].HttpOnly || !cookies[0].Secure {
		t.Fatalf("expected HttpOnly+Secure session cookie, got %+v", cookies)
	}

	// Session can access /me.
	meRec := doJSON(t, h2, http.MethodGet, "/api/v1/auth/me", nil, nil, cookies)
	if meRec.Code != http.StatusOK || !strings.Contains(meRec.Body.String(), `"ogas"`) {
		t.Fatalf("me: code=%d body=%s", meRec.Code, meRec.Body.String())
	}

	// Setup and verify TOTP 2FA.
	setupRec := doJSON(t, h2, http.MethodPost, "/api/v1/auth/totp/setup", nil, nil, cookies)
	if setupRec.Code != http.StatusOK {
		t.Fatalf("totp setup: code=%d body=%s", setupRec.Code, setupRec.Body.String())
	}
	var setupPayload struct {
		Secret     string `json:"secret"`
		OTPAuthURL string `json:"otpauth_url"`
	}
	if err := json.Unmarshal(setupRec.Body.Bytes(), &setupPayload); err != nil {
		t.Fatalf("unmarshal totp setup: %v", err)
	}
	code, err := totp.GenerateCode(setupPayload.Secret, time.Now().UTC())
	if err != nil {
		t.Fatalf("totp.GenerateCode: %v", err)
	}
	verifyRec := doJSON(t, h2, http.MethodPost, "/api/v1/auth/totp/verify", map[string]string{"code": code}, nil, cookies)
	if verifyRec.Code != http.StatusOK {
		t.Fatalf("totp verify: code=%d body=%s", verifyRec.Code, verifyRec.Body.String())
	}

	// Mint read_write Bearer token and confirm Web-Session-only enforcement.
	tokRec := doJSON(t, h2, http.MethodPost, "/api/v1/tokens", map[string]string{
		"name":  "claude-code",
		"scope": "read_write",
	}, nil, cookies)
	if tokRec.Code != http.StatusCreated {
		t.Fatalf("create token: code=%d body=%s", tokRec.Code, tokRec.Body.String())
	}
	var tokPayload struct {
		Token struct {
			ID string `json:"id"`
		} `json:"token"`
		RawToken string `json:"raw_token"`
	}
	if err := json.Unmarshal(tokRec.Body.Bytes(), &tokPayload); err != nil {
		t.Fatalf("unmarshal create token: %v", err)
	}
	bearer := map[string]string{"Authorization": "Bearer " + tokPayload.RawToken}

	// Bearer token can read /me...
	meTok := doJSON(t, h2, http.MethodGet, "/api/v1/auth/me", nil, bearer, nil)
	if meTok.Code != http.StatusOK || !strings.Contains(meTok.Body.String(), `"claude-code"`) {
		t.Fatalf("me with bearer: code=%d body=%s", meTok.Code, meTok.Body.String())
	}
	for name, r := range map[string]*httptest.ResponseRecorder{"login": loginRec, "session": meRec, "bearer": meTok} {
		var me httpapi.MeBody
		if err := json.Unmarshal(r.Body.Bytes(), &me); err != nil || me.Version != testVersion {
			t.Fatalf("%s: version = %q, want %q (err=%v)", name, me.Version, testVersion, err)
		}
	}
	// ...but MUST get 403 on Web-Session-only admin endpoints!
	forbidRec := doJSON(t, h2, http.MethodGet, "/api/v1/tokens", nil, bearer, nil)
	if forbidRec.Code != http.StatusForbidden {
		t.Fatalf("bearer GET /tokens: got %d, want 403", forbidRec.Code)
	}

	// Revoke token -> immediate 401.
	revRec := doJSON(t, h2, http.MethodDelete, "/api/v1/tokens/"+tokPayload.Token.ID, nil, nil, cookies)
	if revRec.Code != http.StatusOK {
		t.Fatalf("revoke token: code=%d body=%s", revRec.Code, revRec.Body.String())
	}
	afterRev := doJSON(t, h2, http.MethodGet, "/api/v1/auth/me", nil, bearer, nil)
	if afterRev.Code != http.StatusUnauthorized {
		t.Fatalf("revoked bearer /me: got %d, want 401", afterRev.Code)
	}

	// OpenAPI 3.1 spec marshals cleanly.
	specBytes, err := srv2.OpenAPIJSON()
	if err != nil || !strings.Contains(string(specBytes), "/api/v1/auth/login") {
		t.Fatalf("OpenAPIJSON: err=%v len=%d", err, len(specBytes))
	}
}

func TestAuthChangeUsernameEndpoint(t *testing.T) {
	t.Parallel()

	srv, _ := setupTestServer(t)
	h := srv.Handler()

	// Unauthenticated request -> 401.
	unauthRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/username", map[string]string{
		"current_password": "super-secret-password",
		"new_username":     "alice",
	}, nil, nil)
	if unauthRec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated POST /auth/username: got %d, want 401", unauthRec.Code)
	}

	// Login to get a Web session cookie.
	loginRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"username": "ogas",
		"password": "super-secret-password",
	}, nil, nil)
	if loginRec.Code != http.StatusOK {
		t.Fatalf("login: code=%d body=%s", loginRec.Code, loginRec.Body.String())
	}
	cookies := loginRec.Result().Cookies()

	// Mint a read_write API token and confirm it gets 403 on POST /api/v1/auth/username.
	tokRec := doJSON(t, h, http.MethodPost, "/api/v1/tokens", map[string]string{
		"name":  "rw-agent",
		"scope": "read_write",
	}, nil, cookies)
	if tokRec.Code != http.StatusCreated {
		t.Fatalf("create token: code=%d body=%s", tokRec.Code, tokRec.Body.String())
	}
	var tokPayload struct {
		RawToken string `json:"raw_token"`
	}
	if err := json.Unmarshal(tokRec.Body.Bytes(), &tokPayload); err != nil {
		t.Fatalf("unmarshal token: %v", err)
	}
	bearer := map[string]string{"Authorization": "Bearer " + tokPayload.RawToken}

	forbidRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/username", map[string]string{
		"current_password": "super-secret-password",
		"new_username":     "alice",
	}, bearer, nil)
	if forbidRec.Code != http.StatusForbidden {
		t.Fatalf("bearer POST /auth/username: got %d, want 403 body=%s", forbidRec.Code, forbidRec.Body.String())
	}

	// Invalid/empty/unchanged inputs -> 422.
	for _, bad := range []string{"", "   ", "bad name", "ogas"} {
		badRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/username", map[string]string{
			"current_password": "super-secret-password",
			"new_username":     bad,
		}, nil, cookies)
		if badRec.Code != http.StatusUnprocessableEntity {
			t.Fatalf("POST /auth/username (%q): got %d, want 422 body=%s", bad, badRec.Code, badRec.Body.String())
		}
	}

	// Wrong current password -> 401.
	wrongPassRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/username", map[string]string{
		"current_password": "wrong-password",
		"new_username":     "alice_admin",
	}, nil, cookies)
	if wrongPassRec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong current password: got %d, want 401 body=%s", wrongPassRec.Code, wrongPassRec.Body.String())
	}

	// Valid update trims whitespace and returns updated MeBody.
	okRec := doJSON(t, h, http.MethodPost, "/api/v1/auth/username", map[string]string{
		"current_password": "super-secret-password",
		"new_username":     "  alice_admin  ",
	}, nil, cookies)
	if okRec.Code != http.StatusOK {
		t.Fatalf("valid POST /auth/username: got %d, want 200 body=%s", okRec.Code, okRec.Body.String())
	}
	var meBody httpapi.MeBody
	if err := json.Unmarshal(okRec.Body.Bytes(), &meBody); err != nil {
		t.Fatalf("unmarshal response: %v", err)
	}
	if meBody.Actor != "alice_admin" || meBody.AuthMethod != "session" || meBody.Scope != "admin" || meBody.Version != testVersion {
		t.Fatalf("unexpected MeBody: %+v", meBody)
	}

	// Same Web session immediately reflects new username on /api/v1/auth/me.
	meRec := doJSON(t, h, http.MethodGet, "/api/v1/auth/me", nil, nil, cookies)
	if meRec.Code != http.StatusOK || !strings.Contains(meRec.Body.String(), `"alice_admin"`) {
		t.Fatalf("GET /auth/me after rename: code=%d body=%s", meRec.Code, meRec.Body.String())
	}

	// Login fails with old username and succeeds with new username.
	oldLogin := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"username": "ogas",
		"password": "super-secret-password",
	}, nil, nil)
	if oldLogin.Code != http.StatusUnauthorized {
		t.Fatalf("login with old username: got %d, want 401", oldLogin.Code)
	}
	newLogin := doJSON(t, h, http.MethodPost, "/api/v1/auth/login", map[string]string{
		"username": "alice_admin",
		"password": "super-secret-password",
	}, nil, nil)
	if newLogin.Code != http.StatusOK || !strings.Contains(newLogin.Body.String(), `"alice_admin"`) {
		t.Fatalf("login with new username: code=%d body=%s", newLogin.Code, newLogin.Body.String())
	}
}
