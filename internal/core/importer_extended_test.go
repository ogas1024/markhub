package core_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/ogas1024/markhub/internal/adapter/crypto"
	"github.com/ogas1024/markhub/internal/adapter/forum"
	"github.com/ogas1024/markhub/internal/adapter/proxyhttp"
	"github.com/ogas1024/markhub/internal/adapter/ximport"
	"github.com/ogas1024/markhub/internal/adapter/youtube"
	"github.com/ogas1024/markhub/internal/core"
	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/urlnorm"
	"github.com/ogas1024/markhub/internal/worker"
)

func TestExtendedPlatformImportersIdempotentTombstoneAndScrubbing(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	st := openTGTestStore(t)
	box, err := crypto.NewSecretBox(make([]byte, 32))
	if err != nil {
		t.Fatalf("secret box: %v", err)
	}
	admin := webAdmin()

	ytSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/playlists":
			_, _ = w.Write([]byte(`{"items":[{"id":"PL1","snippet":{"title":"Go Talks"}}]}`))
		case "/playlistItems":
			_, _ = w.Write([]byte(`{"pageInfo":{"totalResults":1},"items":[{"snippet":{"title":"Go Concurrency","videoOwnerChannelTitle":"Google","resourceId":{"videoId":"dQw4w9WgXcQ"}},"contentDetails":{"videoId":"dQw4w9WgXcQ"}}]}`))
		case "/subscriptions":
			_, _ = w.Write([]byte(`{"pageInfo":{"totalResults":1},"items":[{"snippet":{"title":"3Blue1Brown","resourceId":{"channelId":"UCYO_jab_esuFRV4b17AJtAw"}}}]}`))
		case "/videos":
			_, _ = w.Write([]byte(`{"items":[{"id":"dQw4w9WgXcQ","snippet":{"title":"Go Concurrency","channelTitle":"Google","description":"Talk"},"contentDetails":{"duration":"PT30M"}}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer ytSrv.Close()

	forumSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if strings.Contains(r.URL.Path, "/bookmarks.json") {
			_, _ = w.Write([]byte(`{"user_bookmark_list":{"bookmarks":[{"id":1,"topic_id":123456,"post_number":12,"title":"Linux.DO Bookmark","slug":"demo","category_name":"开发调优","name":"收藏备注"}]}}`))
			return
		}
		if strings.Contains(r.URL.Path, "/saved") {
			_, _ = w.Write([]byte(`{"kind":"Listing","data":{"children":[{"kind":"t3","data":{"id":"1AbCdEf","title":"Reddit Go Thread","subreddit":"golang","author":"gopher","permalink":"/r/golang/comments/1AbCdEf/go_thread/"}}]}}`))
			return
		}
		w.WriteHeader(http.StatusNotFound)
	}))
	defer forumSrv.Close()

	httpClient := proxyhttp.New(proxyhttp.Options{AllowPrivateTargets: true})
	jobWorker := worker.New(st, worker.Options{})
	lib := core.NewLibrary(st, core.LibraryOptions{Normalizer: urlnorm.MustDefault(), Jobs: jobWorker})
	imp := core.NewImporter(st, core.ImporterOptions{
		Normalizer: urlnorm.MustDefault(),
		Cipher:     box,
		Jobs:       jobWorker,
		YouTube:    youtube.New(youtube.Options{HTTP: httpClient, BaseURL: ytSrv.URL}),
		X:          ximport.New(),
		Forum:      forum.New(forum.Options{HTTP: httpClient, RedditBaseURL: forumSrv.URL}),
	})
	for _, kind := range []string{
		domain.JobKindImportYouTube,
		domain.JobKindImportX,
		domain.JobKindImportForum,
	} {
		jobWorker.Register(kind, imp.ProcessImportJob)
	}

	runJob := func(t *testing.T, jobID string) domain.ImportJob {
		t.Helper()
		processed, err := jobWorker.ProcessOne(ctx)
		if err != nil || !processed {
			t.Fatalf("ProcessOne for %s: processed=%v err=%v", jobID, processed, err)
		}
		got, err := imp.GetImportJob(ctx, admin, jobID)
		if err != nil {
			t.Fatalf("GetImportJob %s: %v", jobID, err)
		}
		if got.Status != domain.JobStatusDone {
			t.Fatalf("expected job %s done, got status=%s err=%s", jobID, got.Status, got.LastError)
		}
		return got
	}

	// 1. YouTube OAuth import (verifies AES-256-GCM encryption while queued & scrubbing after done).
	const secretYT = "yt-super-secret-oauth-token"
	ytJob, err := imp.StartYouTubeImport(ctx, admin, core.YouTubeImportInput{
		Mode:        "oauth",
		AccessToken: secretYT,
		Fetch: domain.YouTubeFetchOptions{
			IncludePlaylists:     true,
			IncludeLiked:         false,
			IncludeSubscriptions: true,
			EnrichVideos:         true,
		},
		Options: domain.ImportOptions{GroupAsDraftTag: true, SkipThumbnails: true},
	})
	if err != nil {
		t.Fatalf("StartYouTubeImport oauth: %v", err)
	}
	rawQueued, err := st.GetJobByID(ctx, ytJob.ID)
	if err != nil {
		t.Fatalf("get queued youtube job: %v", err)
	}
	if strings.Contains(rawQueued.PayloadJSON, secretYT) {
		t.Fatal("YouTube OAuth token stored in plaintext in jobs payload")
	}
	ytDone := runJob(t, ytJob.ID)
	if ytDone.Report.Created != 2 || ytDone.Report.DraftTagsCreated < 2 {
		t.Fatalf("unexpected YouTube OAuth report: %+v", ytDone.Report)
	}
	rawDone, _ := st.GetJobByID(ctx, ytJob.ID)
	if !strings.Contains(rawDone.PayloadJSON, "scrubbed") {
		t.Fatalf("expected scrubbed payload after YouTube completion, got %s", rawDone.PayloadJSON)
	}

	// Verify YouTube video -> kind=video and subscribed channel -> kind=account.
	ytVideos, err := lib.ListItems(ctx, admin, domain.ItemFilter{Platform: "youtube", Kind: domain.KindVideo, Limit: 10})
	if err != nil || ytVideos.Total != 1 {
		t.Fatalf("expected 1 youtube video, got total=%d err=%v", ytVideos.Total, err)
	}
	ytAccounts, err := lib.ListItems(ctx, admin, domain.ItemFilter{Platform: "youtube", Kind: domain.KindAccount, Limit: 10})
	if err != nil || ytAccounts.Total != 1 {
		t.Fatalf("expected 1 youtube account, got total=%d err=%v", ytAccounts.Total, err)
	}

	// Re-importing same YouTube video via Takeout CSV must be 100% idempotent (0 created, personal Note intact).
	customNote := "个人收藏笔记不可覆盖"
	if _, err := lib.UpdateItem(ctx, admin, ytVideos.Items[0].ID, core.UpdateItemInput{Note: &customNote}); err != nil {
		t.Fatalf("set custom note: %v", err)
	}
	takeoutJob, err := imp.StartYouTubeImport(ctx, admin, core.YouTubeImportInput{
		Mode:         "takeout",
		PlaylistName: "Watch Later",
		Content:      "Video ID,Playlist Video Creation Timestamp\ndQw4w9WgXcQ,2026-02-01T00:00:00Z\n",
		Options:      domain.ImportOptions{SkipThumbnails: true},
	})
	if err != nil {
		t.Fatalf("StartYouTubeImport takeout: %v", err)
	}
	takeoutDone := runJob(t, takeoutJob.ID)
	if takeoutDone.Report.Created != 0 {
		t.Fatalf("expected 0 duplicates created on Takeout re-import, got %+v", takeoutDone.Report)
	}
	reloadedYT, _ := lib.GetItem(ctx, admin, ytVideos.Items[0].ID)
	if reloadedYT.Note != customNote {
		t.Fatalf("personal note overwritten: got %q", reloadedYT.Note)
	}

	// 2. X / Twitter JSON import + Tombstone blocking (A03).
	xPayload := `[
		{"id":"1899999999999999999","screen_name":"karpathy","full_text":"Deep dive on tokenizers","bookmark_folder":"AI"},
		{"screen_name":"golang","name":"Go","description":"Go language","followers_count":1000}
	]`
	xJob1, err := imp.StartXImport(ctx, admin, core.XImportInput{
		RawJSON: []byte(xPayload),
		Options: domain.ImportOptions{GroupAsDraftTag: true, SkipThumbnails: true},
	})
	if err != nil {
		t.Fatalf("StartXImport: %v", err)
	}
	xDone1 := runJob(t, xJob1.ID)
	if xDone1.Report.Created != 2 {
		t.Fatalf("expected 2 X items created, got %+v", xDone1.Report)
	}
	xPosts, err := lib.ListItems(ctx, admin, domain.ItemFilter{Platform: "x", Kind: domain.KindLink, Limit: 10})
	if err != nil || xPosts.Total != 1 {
		t.Fatalf("expected 1 X post, got total=%d err=%v", xPosts.Total, err)
	}
	// Soft-delete and purge the X post to create a Tombstone, then re-import -> must be blocked!
	if err := lib.SoftDeleteItem(ctx, admin, xPosts.Items[0].ID); err != nil {
		t.Fatalf("soft delete X post: %v", err)
	}
	if _, err := lib.PurgeItem(ctx, admin, xPosts.Items[0].ID); err != nil {
		t.Fatalf("purge X post: %v", err)
	}
	xJob2, err := imp.StartXImport(ctx, admin, core.XImportInput{
		RawJSON: []byte(xPayload),
		Options: domain.ImportOptions{SkipThumbnails: true},
	})
	if err != nil {
		t.Fatalf("StartXImport second: %v", err)
	}
	xDone2 := runJob(t, xJob2.ID)
	if xDone2.Report.Created != 0 || xDone2.Report.Tombstoned != 1 {
		t.Fatalf("expected 1 tombstoned & 0 created on X re-import, got %+v", xDone2.Report)
	}

	// 3. Forum imports: Discourse (Linux.DO) API + Reddit API + NodeSeek/NGA JSON.
	discJob, err := imp.StartForumImport(ctx, admin, core.ForumImportInput{
		Mode:      "api",
		ForumType: "discourse",
		BaseURL:   forumSrv.URL,
		Username:  "ogas",
		APIKey:    "disc-secret-key",
		Options:   domain.ImportOptions{GroupAsDraftTag: true, SkipThumbnails: true},
	})
	if err != nil {
		t.Fatalf("StartForumImport discourse: %v", err)
	}
	discDone := runJob(t, discJob.ID)
	if discDone.Report.Created != 1 {
		t.Fatalf("expected 1 Discourse item, got %+v", discDone.Report)
	}

	redditJob, err := imp.StartForumImport(ctx, admin, core.ForumImportInput{
		Mode:        "api",
		ForumType:   "reddit",
		Username:    "gopher",
		AccessToken: "reddit-secret-token",
		Options:     domain.ImportOptions{GroupAsDraftTag: true, SkipThumbnails: true},
	})
	if err != nil {
		t.Fatalf("StartForumImport reddit: %v", err)
	}
	redditDone := runJob(t, redditJob.ID)
	if redditDone.Report.Created != 1 {
		t.Fatalf("expected 1 Reddit item, got %+v", redditDone.Report)
	}

	genericForumJob, err := imp.StartForumImport(ctx, admin, core.ForumImportInput{
		Mode:      "file",
		ForumType: "json",
		Content:   `{"items":[{"url":"https://www.nodeseek.com/post-298765-1","title":"NodeSeek Post","board":"日常"},{"url":"https://bbs.nga.cn/read.php?tid=41234567","title":"NGA Thread","board":"硬件"}]}`,
		Options:   domain.ImportOptions{GroupAsDraftTag: true, SkipThumbnails: true},
	})
	if err != nil {
		t.Fatalf("StartForumImport generic: %v", err)
	}
	genericDone := runJob(t, genericForumJob.ID)
	if genericDone.Report.Created != 2 {
		t.Fatalf("expected 2 NodeSeek/NGA forum items, got %+v", genericDone.Report)
	}

	nsItems, _ := lib.ListItems(ctx, admin, domain.ItemFilter{Platform: "nodeseek", Limit: 10})
	ngaItems, _ := lib.ListItems(ctx, admin, domain.ItemFilter{Platform: "nga", Limit: 10})
	redItems, _ := lib.ListItems(ctx, admin, domain.ItemFilter{Platform: "reddit", Limit: 10})
	if nsItems.Total != 1 || ngaItems.Total != 1 || redItems.Total != 1 {
		t.Fatalf("unexpected forum platform counts: nodeseek=%d nga=%d reddit=%d", nsItems.Total, ngaItems.Total, redItems.Total)
	}
}
