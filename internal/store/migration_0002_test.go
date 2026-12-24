package store

import (
	"context"
	"encoding/json"
	"io/fs"
	"path/filepath"
	"reflect"
	"testing"
	"testing/fstest"

	"github.com/ogas1024/markhub/internal/domain"
)

func TestMigration0002SimplifyTagsUpgrade(t *testing.T) {
	t.Parallel()

	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "markhub.db")

	// 1. Bootstrap a real file-backed v1 SQLite database using ONLY 0001_init.sql.
	initSQL, err := fs.ReadFile(migrationsFS, "migrations/0001_init.sql")
	if err != nil {
		t.Fatalf("read 0001_init.sql: %v", err)
	}
	v1FS := fstest.MapFS{
		"0001_init.sql": &fstest.MapFile{Data: initSQL},
	}

	db := openTestSQLiteForMigrate(t, dbPath)
	if err := runMigrationsFS(ctx, db, dbPath, v1FS); err != nil {
		_ = db.Close()
		t.Fatalf("apply v1 migration: %v", err)
	}

	// 2. Seed realistic v1 data covering all edge cases:
	// - Formal tag with distinct name_zh and existing aliases
	// - Draft tag with duplicate name_zh colliding with the formal tag's name_zh (must NOT abort migration)
	// - Draft tag whose name_zh collides with another tag's name_en (must skip safely)
	// - Draft tag whose name_zh collides with another tag's existing tag_aliases entry (must skip safely)
	// - CJK draft tag where name_zh == name_en (must NOT duplicate into aliases)
	// - Formal tag whose name_zh is already present in its own aliases_json (must NOT duplicate)
	// - Legacy ui_prefs containing tag_display + standalone ui.tag_display row
	// - Item attached to formal tag with stale items_search row missing name_zh
	seedStatements := []struct {
		sql  string
		args []any
	}{
		{
			`INSERT INTO tags (id, name_en, name_zh, aliases_json, status, description, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, '', ?, ?)`,
			[]any{"tag_formal", "tech/soft-router", "软路由", `["OpenWrt"]`, "formal", "2026-12-01T00:00:00Z", "2026-12-01T00:00:00Z"},
		},
		{
			`INSERT INTO tag_aliases (alias_norm, tag_id) VALUES (?, ?)`,
			[]any{"openwrt", "tag_formal"},
		},
		{
			`INSERT INTO tags (id, name_en, name_zh, aliases_json, status, description, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, '', ?, ?)`,
			[]any{"tag_dup_zh", "draft-router", "软路由", `[]`, "draft", "2026-12-02T00:00:00Z", "2026-12-02T00:00:00Z"},
		},
		{
			`INSERT INTO tags (id, name_en, name_zh, aliases_json, status, description, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, '', ?, ?)`,
			[]any{"tag_collide_en", "alt-router", "tech/soft-router", `[]`, "draft", "2026-12-03T00:00:00Z", "2026-12-03T00:00:00Z"},
		},
		{
			`INSERT INTO tags (id, name_en, name_zh, aliases_json, status, description, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, '', ?, ?)`,
			[]any{"tag_collide_alias", "router-os", "openwrt", `[]`, "draft", "2026-12-04T00:00:00Z", "2026-12-04T00:00:00Z"},
		},
		{
			`INSERT INTO tags (id, name_en, name_zh, aliases_json, status, description, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, '', ?, ?)`,
			[]any{"tag_cjk_same", "人工智能", "人工智能", `[]`, "draft", "2026-12-05T00:00:00Z", "2026-12-05T00:00:00Z"},
		},
		{
			`INSERT INTO tags (id, name_en, name_zh, aliases_json, status, description, created_at, updated_at)
			 VALUES (?, ?, ?, ?, ?, '', ?, ?)`,
			[]any{"tag_already_alias", "lang/go", "Go语言", `["Go语言","golang"]`, "formal", "2026-12-06T00:00:00Z", "2026-12-06T00:00:00Z"},
		},
		{
			`INSERT INTO tag_aliases (alias_norm, tag_id) VALUES (?, ?), (?, ?)`,
			[]any{"go语言", "tag_already_alias", "golang", "tag_already_alias"},
		},
		{
			`INSERT INTO app_settings (key, value_json, updated_at) VALUES
			 ('ui_prefs', '{"language":"zh-CN","tag_display":"zh","theme":"dark"}', '2026-12-10T00:00:00Z'),
			 ('ui.tag_display', '"zh"', '2026-12-10T00:00:00Z')`,
			nil,
		},
		{
			`INSERT INTO items (id, url, canonical_key, platform, kind, title, original_title, note, capture_channel, created_at, updated_at)
			 VALUES ('itm_mig1', 'https://example.com/openwrt', 'url:example.com/openwrt', 'web', 'link', 'Home Gateway', 'Home Gateway', '', 'web', '2026-12-10T00:00:00Z', '2026-12-10T00:00:00Z')`,
			nil,
		},
		{
			`INSERT INTO item_tags (item_id, tag_id, created_at) VALUES ('itm_mig1', 'tag_formal', '2026-12-10T00:00:00Z')`,
			nil,
		},
		{
			// Stale items_search row without "软路由" to verify migration clears it and store.Open rebuilds it.
			`INSERT INTO items_search (item_id, title_text, url_text, note_text, tags_text, keywords_text, meta_text, ai_summary_text)
			 VALUES ('itm_mig1', 'Home Gateway', 'https://example.com/openwrt', '', 'tech/soft-router', '', '', '')`,
			nil,
		},
	}

	for i, stmt := range seedStatements {
		if _, err := db.ExecContext(ctx, stmt.sql, stmt.args...); err != nil {
			_ = db.Close()
			t.Fatalf("seed statement #%d failed: %v", i+1, err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close v1 db: %v", err)
	}

	// 3. Reopen via store.Open -> triggers pre-migrate backup, 0002_simplify_tags.sql, and search reindex!
	st, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("store.Open upgrade v1->v2: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })

	// Pre-migrate backup exists.
	backups := listPreMigrateBackups(t, dbPath)
	if len(backups) != 1 {
		t.Fatalf("expected 1 pre-migrate backup after v1->v2 upgrade, got %v", backups)
	}

	// Schema has `name` and no `name_zh`.
	rows, err := st.readDB.QueryContext(ctx, `PRAGMA table_info(tags)`)
	if err != nil {
		t.Fatalf("pragma table_info(tags): %v", err)
	}
	cols := map[string]bool{}
	for rows.Next() {
		var cid int
		var name, ctype string
		var notnull, pk int
		var dflt any
		if err := rows.Scan(&cid, &name, &ctype, &notnull, &dflt, &pk); err != nil {
			_ = rows.Close()
			t.Fatalf("scan pragma: %v", err)
		}
		cols[name] = true
	}
	_ = rows.Close()
	if !cols["name"] || cols["name_en"] || cols["name_zh"] {
		t.Fatalf("unexpected tags columns after 0002 migration: %v", cols)
	}

	// Verify migrated tag records.
	assertTag := func(id, wantName string, wantAliases []string) {
		t.Helper()
		tag, err := st.GetTagByID(ctx, id)
		if err != nil {
			t.Fatalf("GetTagByID(%s): %v", id, err)
		}
		if tag.Name != wantName {
			t.Fatalf("tag %s name: got %q, want %q", id, tag.Name, wantName)
		}
		if !reflect.DeepEqual(tag.Aliases, wantAliases) {
			t.Fatalf("tag %s aliases: got %v, want %v", id, tag.Aliases, wantAliases)
		}
	}

	assertTag("tag_formal", "tech/soft-router", []string{"OpenWrt", "软路由"})
	assertTag("tag_dup_zh", "draft-router", []string{})
	assertTag("tag_collide_en", "alt-router", []string{})
	assertTag("tag_collide_alias", "router-os", []string{})
	assertTag("tag_cjk_same", "人工智能", []string{})
	assertTag("tag_already_alias", "lang/go", []string{"Go语言", "golang"})

	// Verify tag_aliases lookup resolves folded alias to formal tag.
	foundTag, err := st.FindTagByNameOrAlias(ctx, "软路由")
	if err != nil || foundTag.ID != "tag_formal" {
		t.Fatalf("FindTagByNameOrAlias(软路由): got %+v err=%v", foundTag, err)
	}

	// Verify ui_prefs removed tag_display while keeping language/theme, and ui.tag_display deleted.
	rawPrefs, _, found, err := st.GetAppSettingRaw(ctx, "ui_prefs")
	if err != nil || !found {
		t.Fatalf("GetAppSettingRaw(ui_prefs): found=%v err=%v", found, err)
	}
	var prefsMap map[string]any
	if err := json.Unmarshal([]byte(rawPrefs), &prefsMap); err != nil {
		t.Fatalf("unmarshal ui_prefs: %v", err)
	}
	if _, hasTagDisplay := prefsMap["tag_display"]; hasTagDisplay {
		t.Fatalf("expected tag_display removed from ui_prefs, got %v", prefsMap)
	}
	if prefsMap["language"] != "zh-CN" || prefsMap["theme"] != "dark" {
		t.Fatalf("expected language/theme preserved in ui_prefs, got %v", prefsMap)
	}
	if _, _, foundLegacyKey, err := st.GetAppSettingRaw(ctx, "ui.tag_display"); err != nil || foundLegacyKey {
		t.Fatalf("expected ui.tag_display deleted, found=%v err=%v", foundLegacyKey, err)
	}

	// Verify store.Open rebuilt items_search / items_fts so item is immediately searchable via folded alias!
	items, total, err := st.ListItems(ctx, domain.ItemFilter{Query: "软路由", Limit: 10})
	if err != nil || total != 1 || len(items) != 1 || items[0].ID != "itm_mig1" {
		t.Fatalf("post-migration search for folded alias '软路由' failed: total=%d items=%+v err=%v", total, items, err)
	}
}
