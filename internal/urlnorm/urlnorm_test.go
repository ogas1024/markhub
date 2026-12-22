package urlnorm_test

import (
	"encoding/json"
	"maps"
	"os"
	"path/filepath"
	"testing"

	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/urlnorm"
)

type fixtureFile struct {
	Cases []fixtureCase `json:"cases"`
}

type fixtureCase struct {
	Name          string            `json:"name"`
	Input         string            `json:"input"`
	Platform      string            `json:"platform"`
	Kind          string            `json:"kind"`
	CanonicalKey  string            `json:"canonical_key"`
	ExternalID    string            `json:"external_id"`
	NormalizedURL string            `json:"normalized_url"`
	Hints         map[string]string `json:"hints"`
	IsShortLink   bool              `json:"is_short_link"`
	ExpectError   bool              `json:"expect_error"`
}

func TestSharedURLRulesFixtures(t *testing.T) {
	t.Parallel()

	norm, err := urlnorm.Default()
	if err != nil {
		t.Fatalf("urlnorm.Default: %v", err)
	}

	raw, err := os.ReadFile(filepath.Join("..", "..", "shared", "url-rules-fixtures.json"))
	if err != nil {
		t.Fatalf("read fixtures: %v", err)
	}
	var ff fixtureFile
	if err := json.Unmarshal(raw, &ff); err != nil {
		t.Fatalf("unmarshal fixtures: %v", err)
	}
	if len(ff.Cases) == 0 {
		t.Fatal("expected non-empty url-rules fixtures")
	}

	for _, tc := range ff.Cases {
		t.Run(tc.Name, func(t *testing.T) {
			t.Parallel()
			res, err := norm.Normalize(tc.Input)
			if tc.ExpectError {
				if err == nil {
					t.Fatalf("expected error for %q, got %+v", tc.Input, res)
				}
				return
			}
			if err != nil {
				t.Fatalf("Normalize(%q) unexpected error: %v", tc.Input, err)
			}
			if res.Platform != tc.Platform {
				t.Errorf("platform: got %q, want %q", res.Platform, tc.Platform)
			}
			if res.Kind != domain.ItemKind(tc.Kind) {
				t.Errorf("kind: got %q, want %q", res.Kind, tc.Kind)
			}
			if res.CanonicalKey != tc.CanonicalKey {
				t.Errorf("canonical_key: got %q, want %q", res.CanonicalKey, tc.CanonicalKey)
			}
			if res.ExternalID != tc.ExternalID {
				t.Errorf("external_id: got %q, want %q", res.ExternalID, tc.ExternalID)
			}
			if res.NormalizedURL != tc.NormalizedURL {
				t.Errorf("normalized_url: got %q, want %q", res.NormalizedURL, tc.NormalizedURL)
			}
			if res.IsShortLink != tc.IsShortLink {
				t.Errorf("is_short_link: got %v, want %v", res.IsShortLink, tc.IsShortLink)
			}
			if len(tc.Hints) == 0 {
				if len(res.Hints) != 0 {
					t.Errorf("hints: got %v, want empty", res.Hints)
				}
			} else if !maps.Equal(res.Hints, tc.Hints) {
				t.Errorf("hints: got %v, want %v", res.Hints, tc.Hints)
			}
		})
	}
}

func TestAVToBVKnownPairs(t *testing.T) {
	t.Parallel()
	pairs := []struct {
		aid uint64
		bv  string
	}{
		{170001, "BV17x411w7KC"},
		{455017605, "BV1Q541167Qg"},
		{2, "BV1xx411c7mD"},
	}
	for _, p := range pairs {
		got, err := urlnorm.AVToBV(p.aid)
		if err != nil {
			t.Fatalf("AVToBV(%d): %v", p.aid, err)
		}
		if got != p.bv {
			t.Errorf("AVToBV(%d): got %q, want %q", p.aid, got, p.bv)
		}
	}
}

func TestFormatHintNote(t *testing.T) {
	t.Parallel()
	got := urlnorm.FormatHintNote(
		map[string]string{"t": "120", "p": "2"},
		"https://www.bilibili.com/video/BV17x411w7KC?p=2&t=120",
	)
	want := "P2 · t=120 (https://www.bilibili.com/video/BV17x411w7KC?p=2&t=120)"
	if got != want {
		t.Fatalf("FormatHintNote: got %q, want %q", got, want)
	}
}
