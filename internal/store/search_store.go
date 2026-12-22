package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/store/sqlcgen"
)

type itemSearchDoc struct {
	ItemID        string
	TitleText     string
	URLText       string
	NoteText      string
	TagsText      string
	KeywordsText  string
	MetaText      string
	AISummaryText string
}

// ReindexSearch rebuilds the materialized items_search table and items_fts trigram index
// for every Item in the database inside a single write transaction.
func (s *Store) ReindexSearch(ctx context.Context) (int64, error) {
	var indexed int64
	err := s.withWriteTxExec(ctx, func(tx *sql.Tx, q *sqlcgen.Queries) error {
		if err := q.DeleteAllItemSearch(ctx); err != nil {
			return fmt.Errorf("clear items_search: %w", err)
		}
		if _, err := tx.ExecContext(ctx, "DELETE FROM items_fts"); err != nil {
			return fmt.Errorf("clear items_fts: %w", err)
		}
		ids, err := q.ListAllItemIDs(ctx)
		if err != nil {
			return fmt.Errorf("list all item ids for reindex: %w", err)
		}
		for _, id := range ids {
			if err := syncItemSearchTx(ctx, tx, q, id); err != nil {
				return err
			}
			indexed++
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return indexed, nil
}

// SearchItems queries Items with Folder subtree, Inbox, Trash, 2-level Tag rollup, Platform,
// Kind, and hybrid CJK/ASCII metadata search:
//   - tokens with >= 3 runes use the FTS5 trigram inverted index (items_fts)
//   - tokens with 1-2 runes automatically fall back to case-insensitive LIKE on items_search
//   - multiple tokens combine via AND intersection inside one SQL query
func (s *Store) SearchItems(ctx context.Context, filter domain.ItemFilter) ([]domain.Item, int64, error) {
	var (
		cteSQL     string
		joinSQL    strings.Builder
		whereParts []string
		args       []any
	)

	if filter.FolderID != "" && filter.IncludeSubfolders {
		cteSQL = "WITH RECURSIVE folder_tree(id) AS (SELECT ? UNION ALL SELECT f.id FROM folders f JOIN folder_tree ft ON f.parent_id = ft.id) "
		args = append(args, filter.FolderID)
		whereParts = append(whereParts, "i.folder_id IN (SELECT id FROM folder_tree)")
	} else if filter.FolderID != "" {
		whereParts = append(whereParts, "i.folder_id = ?")
		args = append(args, filter.FolderID)
	}

	if filter.Trash {
		whereParts = append(whereParts, "i.deleted_at IS NOT NULL")
	} else {
		whereParts = append(whereParts, "i.deleted_at IS NULL")
	}

	if filter.Inbox {
		whereParts = append(whereParts, "i.folder_id IS NULL")
	}
	if filter.TagID != "" {
		whereParts = append(whereParts, "EXISTS (SELECT 1 FROM item_tags it JOIN tags t ON t.id = it.tag_id WHERE it.item_id = i.id AND (t.id = ? OR t.parent_id = ?))")
		args = append(args, filter.TagID, filter.TagID)
	}
	if filter.Platform != "" {
		whereParts = append(whereParts, "i.platform = ?")
		args = append(args, filter.Platform)
	}
	if filter.Kind != "" {
		whereParts = append(whereParts, "i.kind = ?")
		args = append(args, string(filter.Kind))
	}

	trigramTerms, shortTerms := splitHybridSearchTerms(filter.Query)
	if len(trigramTerms) > 0 {
		whereParts = append(whereParts, "i.id IN (SELECT item_id FROM items_fts WHERE items_fts MATCH ?)")
		args = append(args, formatFTS5TrigramQuery(trigramTerms))
	}
	if len(shortTerms) > 0 {
		joinSQL.WriteString(" JOIN items_search s ON s.item_id = i.id")
		for _, term := range shortTerms {
			pat := "%" + escapeLike(strings.ToLower(term)) + "%"
			whereParts = append(whereParts, `(
				LOWER(s.title_text) LIKE ? ESCAPE '\' OR
				LOWER(s.url_text) LIKE ? ESCAPE '\' OR
				LOWER(s.note_text) LIKE ? ESCAPE '\' OR
				LOWER(s.tags_text) LIKE ? ESCAPE '\' OR
				LOWER(s.keywords_text) LIKE ? ESCAPE '\' OR
				LOWER(s.meta_text) LIKE ? ESCAPE '\' OR
				LOWER(s.ai_summary_text) LIKE ? ESCAPE '\'
			)`)
			args = append(args, pat, pat, pat, pat, pat, pat, pat)
		}
	}

	whereClause := "WHERE " + strings.Join(whereParts, " AND ")

	countSQL := cteSQL + "SELECT COUNT(*) FROM items i" + joinSQL.String() + " " + whereClause
	var total int64
	if err := s.readDB.QueryRowContext(ctx, countSQL, args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count searched items: %w", err)
	}
	if total == 0 {
		return []domain.Item{}, 0, nil
	}

	orderClause := buildItemOrderClause(filter.SortBy, filter.SortDir)
	var selectBuf strings.Builder
	selectBuf.WriteString(cteSQL)
	selectBuf.WriteString(`SELECT i.id, i.url, i.canonical_key, i.platform, i.kind, i.external_id,
		i.title, i.original_title, i.note, i.folder_id, COALESCE(f.name, ''),
		i.thumbnail_path, i.thumbnail_source_url, i.ai_summary, i.keywords, i.meta_json,
		i.capture_channel, i.source_created_at, i.content_hash,
		i.created_at, i.updated_at, i.deleted_at
		FROM items i`)
	selectBuf.WriteString(joinSQL.String())
	selectBuf.WriteString(" LEFT JOIN folders f ON f.id = i.folder_id ")
	selectBuf.WriteString(whereClause)
	selectBuf.WriteByte(' ')
	selectBuf.WriteString(orderClause)
	selectBuf.WriteString(" LIMIT ? OFFSET ?")

	pageArgs := make([]any, 0, len(args)+2)
	pageArgs = append(pageArgs, args...)
	pageArgs = append(pageArgs, filter.Limit, filter.Offset)

	rows, err := s.readDB.QueryContext(ctx, selectBuf.String(), pageArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("query searched items: %w", err)
	}
	defer func() { _ = rows.Close() }()

	items := make([]domain.Item, 0, min(filter.Limit, int(total)))
	itemIDs := make([]string, 0, min(filter.Limit, int(total)))
	for rows.Next() {
		var (
			r          sqlcgen.Item
			folderName string
		)
		if err := rows.Scan(
			&r.ID, &r.Url, &r.CanonicalKey, &r.Platform, &r.Kind, &r.ExternalID,
			&r.Title, &r.OriginalTitle, &r.Note, &r.FolderID, &folderName,
			&r.ThumbnailPath, &r.ThumbnailSourceUrl, &r.AiSummary, &r.Keywords, &r.MetaJson,
			&r.CaptureChannel, &r.SourceCreatedAt, &r.ContentHash,
			&r.CreatedAt, &r.UpdatedAt, &r.DeletedAt,
		); err != nil {
			return nil, 0, fmt.Errorf("scan searched item: %w", err)
		}
		item, err := mapItem(r)
		if err != nil {
			return nil, 0, err
		}
		item.FolderName = folderName
		items = append(items, item)
		itemIDs = append(itemIDs, item.ID)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, fmt.Errorf("iterate searched items: %w", err)
	}

	tagsByItem, err := s.loadTagsForItems(ctx, itemIDs)
	if err != nil {
		return nil, 0, err
	}
	for i := range items {
		if t := tagsByItem[items[i].ID]; t != nil {
			items[i].Tags = t
		} else {
			items[i].Tags = []domain.Tag{}
		}
	}

	return items, total, nil
}

func (s *Store) ensureSearchIndexPopulated(ctx context.Context) error {
	itemCnt, err := s.readQ.CountAllItems(ctx)
	if err != nil {
		return fmt.Errorf("count items for search check: %w", err)
	}
	if itemCnt == 0 {
		return nil
	}
	searchCnt, err := s.readQ.CountItemSearchRows(ctx)
	if err != nil {
		return fmt.Errorf("count items_search rows: %w", err)
	}
	if searchCnt == itemCnt {
		return nil
	}
	_, err = s.ReindexSearch(ctx)
	return err
}

func syncItemSearchTx(ctx context.Context, tx *sql.Tx, q *sqlcgen.Queries, itemID string) error {
	doc, exists, err := buildItemSearchDocTx(ctx, q, itemID)
	if err != nil {
		return err
	}
	if !exists {
		if err := q.DeleteItemSearch(ctx, itemID); err != nil {
			return fmt.Errorf("delete missing item_search %s: %w", itemID, err)
		}
		return deleteItemSearchFTSTx(ctx, tx, itemID)
	}
	if err := q.UpsertItemSearch(ctx, sqlcgen.UpsertItemSearchParams{
		ItemID:        doc.ItemID,
		TitleText:     doc.TitleText,
		UrlText:       doc.URLText,
		NoteText:      doc.NoteText,
		TagsText:      doc.TagsText,
		KeywordsText:  doc.KeywordsText,
		MetaText:      doc.MetaText,
		AiSummaryText: doc.AISummaryText,
	}); err != nil {
		return fmt.Errorf("upsert items_search %s: %w", itemID, err)
	}
	if err := deleteItemSearchFTSTx(ctx, tx, itemID); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx,
		`INSERT INTO items_fts (item_id, title_text, url_text, note_text, tags_text, keywords_text, meta_text, ai_summary_text)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		doc.ItemID, doc.TitleText, doc.URLText, doc.NoteText,
		doc.TagsText, doc.KeywordsText, doc.MetaText, doc.AISummaryText,
	); err != nil {
		return fmt.Errorf("insert items_fts %s: %w", itemID, err)
	}
	return nil
}

func syncItemsSearchTx(ctx context.Context, tx *sql.Tx, q *sqlcgen.Queries, itemIDs []string) error {
	if len(itemIDs) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(itemIDs))
	for _, id := range itemIDs {
		if _, dup := seen[id]; dup {
			continue
		}
		seen[id] = struct{}{}
		if err := syncItemSearchTx(ctx, tx, q, id); err != nil {
			return err
		}
	}
	return nil
}

func deleteItemSearchFTSTx(ctx context.Context, tx *sql.Tx, itemID string) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM items_fts WHERE item_id = ?", itemID); err != nil {
		return fmt.Errorf("delete items_fts %s: %w", itemID, err)
	}
	return nil
}

func buildItemSearchDocTx(ctx context.Context, q *sqlcgen.Queries, itemID string) (itemSearchDoc, bool, error) {
	row, err := q.GetItemByID(ctx, itemID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return itemSearchDoc{}, false, nil
		}
		return itemSearchDoc{}, false, fmt.Errorf("load item %s for search doc: %w", itemID, err)
	}

	tagRows, err := q.ListTagsByItemID(ctx, itemID)
	if err != nil {
		return itemSearchDoc{}, false, fmt.Errorf("load tags for search doc %s: %w", itemID, err)
	}

	titleText := strings.TrimSpace(row.Title)
	origTitle := strings.TrimSpace(row.OriginalTitle)
	if origTitle != "" && origTitle != titleText {
		if titleText == "" {
			titleText = origTitle
		} else {
			titleText = titleText + "\n" + origTitle
		}
	}

	tagParts := make([]string, 0, len(tagRows))
	for _, tr := range tagRows {
		t, mapErr := mapTag(tr)
		if mapErr != nil {
			return itemSearchDoc{}, false, mapErr
		}
		fields := make([]string, 0, 2+len(t.Aliases))
		if t.NameEN != "" {
			fields = append(fields, t.NameEN)
		}
		if t.NameZH != "" && !strings.EqualFold(t.NameZH, t.NameEN) {
			fields = append(fields, t.NameZH)
		}
		fields = append(fields, t.Aliases...)
		if len(fields) > 0 {
			tagParts = append(tagParts, strings.Join(fields, " "))
		}
	}

	metaText := domain.ExtractSearchableMeta(row.MetaJson).CombinedText()

	return itemSearchDoc{
		ItemID:        row.ID,
		TitleText:     titleText,
		URLText:       row.Url,
		NoteText:      row.Note,
		TagsText:      strings.Join(tagParts, "\n"),
		KeywordsText:  row.Keywords,
		MetaText:      metaText,
		AISummaryText: row.AiSummary,
	}, true, nil
}

func splitHybridSearchTerms(raw string) (trigramTerms []string, shortTerms []string) {
	clean := strings.ReplaceAll(raw, "\x00", " ")
	seen := make(map[string]struct{})
	for _, token := range strings.Fields(clean) {
		norm := strings.ToLower(token)
		if _, dup := seen[norm]; dup {
			continue
		}
		seen[norm] = struct{}{}
		if utf8.RuneCountInString(token) >= 3 {
			trigramTerms = append(trigramTerms, token)
		} else {
			shortTerms = append(shortTerms, token)
		}
	}
	return trigramTerms, shortTerms
}

// formatFTS5TrigramQuery quotes every >=3 rune term as an FTS5 literal phrase so punctuation,
// slashes, colons, hyphens, and boolean keywords ("AND", "OR", "NOT") are matched verbatim.
func formatFTS5TrigramQuery(terms []string) string {
	quoted := make([]string, 0, len(terms))
	for _, t := range terms {
		escaped := strings.ReplaceAll(t, `"`, `""`)
		quoted = append(quoted, `"`+escaped+`"`)
	}
	return strings.Join(quoted, " ")
}
