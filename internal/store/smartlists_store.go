package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"regexp"
	"strings"
	"time"

	"github.com/ogas1024/markhub/internal/domain"
	"github.com/ogas1024/markhub/internal/store/sqlcgen"
)

var validSmartListMetaKeyRe = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{0,63}$`)

func (s *Store) ListSmartListsFull(ctx context.Context) ([]domain.SmartList, error) {
	rows, err := s.readQ.ListAllSmartListsFull(ctx)
	if err != nil {
		return nil, fmt.Errorf("list smartlists: %w", err)
	}
	out := make([]domain.SmartList, 0, len(rows))
	for _, r := range rows {
		sl, err := mapSmartList(r)
		if err != nil {
			return nil, err
		}
		out = append(out, sl)
	}
	return out, nil
}

func (s *Store) GetSmartListByID(ctx context.Context, id string) (domain.SmartList, error) {
	row, err := s.readQ.GetSmartListByID(ctx, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.SmartList{}, domain.ErrNotFound
		}
		return domain.SmartList{}, fmt.Errorf("get smartlist by id: %w", err)
	}
	return mapSmartList(row)
}

func (s *Store) CreateSmartList(ctx context.Context, sl domain.SmartList) error {
	return s.withWriteTx(ctx, func(q *sqlcgen.Queries) error {
		if err := q.InsertSmartList(ctx, sqlcgen.InsertSmartListParams{
			ID:           sl.ID,
			ParentID:     nullString(sl.ParentID),
			Name:         sl.Name,
			Icon:         sl.Icon,
			QueryAstJson: sl.QueryASTJSON,
			ViewMode:     string(sl.ViewMode),
			SortBy:       sl.SortBy,
			SortDir:      sl.SortDir,
			SortOrder:    sl.SortOrder,
			CreatedAt:    formatTime(sl.CreatedAt),
			UpdatedAt:    formatTime(sl.UpdatedAt),
		}); err != nil {
			if isForeignKeyConstraintErr(err) {
				return fmt.Errorf("%w: parent smartlist not found", domain.ErrNotFound)
			}
			if isUniqueConstraintErr(err) {
				return fmt.Errorf("%w: smartlist %q already exists", domain.ErrConflict, sl.ID)
			}
			return fmt.Errorf("insert smartlist: %w", err)
		}
		return nil
	})
}

func (s *Store) UpdateSmartList(ctx context.Context, sl domain.SmartList) error {
	return s.withWriteTx(ctx, func(q *sqlcgen.Queries) error {
		n, err := q.UpdateSmartList(ctx, sqlcgen.UpdateSmartListParams{
			ParentID:     nullString(sl.ParentID),
			Name:         sl.Name,
			Icon:         sl.Icon,
			QueryAstJson: sl.QueryASTJSON,
			ViewMode:     string(sl.ViewMode),
			SortBy:       sl.SortBy,
			SortDir:      sl.SortDir,
			SortOrder:    sl.SortOrder,
			UpdatedAt:    formatTime(sl.UpdatedAt),
			ID:           sl.ID,
		})
		if err != nil {
			if isForeignKeyConstraintErr(err) {
				return fmt.Errorf("%w: parent smartlist not found", domain.ErrNotFound)
			}
			return fmt.Errorf("update smartlist: %w", err)
		}
		if n == 0 {
			return domain.ErrNotFound
		}
		return nil
	})
}

func (s *Store) DeleteSmartList(ctx context.Context, id string) error {
	return s.withWriteTx(ctx, func(q *sqlcgen.Queries) error {
		n, err := q.DeleteSmartList(ctx, id)
		if err != nil {
			return fmt.Errorf("delete smartlist: %w", err)
		}
		if n == 0 {
			return domain.ErrNotFound
		}
		return nil
	})
}

// CountSmartListItems counts active Items matching a compiled SmartList AST.
func (s *Store) CountSmartListItems(ctx context.Context, ast domain.SmartListNode, now time.Time) (int64, error) {
	whereExpr, args, err := buildSmartListWhere(&ast, "", now)
	if err != nil {
		return 0, err
	}
	var countBuf strings.Builder
	countBuf.WriteString("SELECT COUNT(*) FROM items i WHERE ")
	countBuf.WriteString(whereExpr)
	var total int64
	if err := s.readDB.QueryRowContext(ctx, countBuf.String(), args...).Scan(&total); err != nil {
		return 0, fmt.Errorf("count smartlist items: %w", err)
	}
	return total, nil
}

// QuerySmartListItems executes a stateless SmartList AST query (optionally layered with an extra ad-hoc
// search query) against active Items and returns paginated, hydrated Items plus total count.
func (s *Store) QuerySmartListItems(
	ctx context.Context,
	ast domain.SmartListNode,
	opts domain.SmartListQueryOptions,
	now time.Time,
) ([]domain.Item, int64, error) {
	whereExpr, args, err := buildSmartListWhere(&ast, opts.ExtraQuery, now)
	if err != nil {
		return nil, 0, err
	}

	var countBuf strings.Builder
	countBuf.WriteString("SELECT COUNT(*) FROM items i WHERE ")
	countBuf.WriteString(whereExpr)
	var total int64
	if err := s.readDB.QueryRowContext(ctx, countBuf.String(), args...).Scan(&total); err != nil {
		return nil, 0, fmt.Errorf("count smartlist items: %w", err)
	}
	if total == 0 || opts.Limit == 0 {
		return []domain.Item{}, total, nil
	}

	orderClause := buildSmartListOrderClause(opts.SortBy, opts.SortDir)
	var selectBuf strings.Builder
	selectBuf.WriteString(`SELECT i.id, i.url, i.canonical_key, i.platform, i.kind, i.external_id,
		i.title, i.original_title, i.note, i.folder_id, COALESCE(f.name, ''),
		i.thumbnail_path, i.thumbnail_source_url, i.ai_summary, i.keywords, i.meta_json,
		i.capture_channel, i.source_created_at, i.content_hash,
		i.created_at, i.updated_at, i.deleted_at
		FROM items i
		LEFT JOIN folders f ON f.id = i.folder_id
		WHERE `)
	selectBuf.WriteString(whereExpr)
	selectBuf.WriteByte(' ')
	selectBuf.WriteString(orderClause)
	selectBuf.WriteString(" LIMIT ? OFFSET ?")

	pageArgs := make([]any, 0, len(args)+2)
	pageArgs = append(pageArgs, args...)
	pageArgs = append(pageArgs, opts.Limit, opts.Offset)

	rows, err := s.readDB.QueryContext(ctx, selectBuf.String(), pageArgs...)
	if err != nil {
		return nil, 0, fmt.Errorf("query smartlist items: %w", err)
	}
	defer func() { _ = rows.Close() }()

	capHint := min(opts.Limit, int(total))
	items := make([]domain.Item, 0, capHint)
	itemIDs := make([]string, 0, capHint)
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
			return nil, 0, fmt.Errorf("scan smartlist item: %w", err)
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
		return nil, 0, fmt.Errorf("iterate smartlist items: %w", err)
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

func buildSmartListWhere(ast *domain.SmartListNode, extraQuery string, now time.Time) (string, []any, error) {
	parts := []string{"i.deleted_at IS NULL"}
	var args []any

	if ast != nil && !ast.IsEmpty() {
		expr, nodeArgs, err := compileSmartListNode(ast, now)
		if err != nil {
			return "", nil, err
		}
		if expr != "" {
			parts = append(parts, "("+expr+")")
			args = append(args, nodeArgs...)
		}
	}

	if strings.TrimSpace(extraQuery) != "" {
		kwExpr, kwArgs := compileHybridKeywordSQL(extraQuery)
		if kwExpr != "" {
			parts = append(parts, "("+kwExpr+")")
			args = append(args, kwArgs...)
		}
	}

	return strings.Join(parts, " AND "), args, nil
}

// compileSmartListNode compiles a validated SmartListNode into a strictly 2-valued SQLite boolean
// expression (never evaluating to SQL NULL so arbitrary AND/OR/NOT nesting behaves cleanly).
func compileSmartListNode(node *domain.SmartListNode, now time.Time) (string, []any, error) {
	if node == nil || node.IsEmpty() {
		return "1 = 1", nil, nil
	}

	if len(node.And) > 0 {
		parts := make([]string, 0, len(node.And))
		var args []any
		for _, child := range node.And {
			subExpr, subArgs, err := compileSmartListNode(child, now)
			if err != nil {
				return "", nil, err
			}
			parts = append(parts, "("+subExpr+")")
			args = append(args, subArgs...)
		}
		return strings.Join(parts, " AND "), args, nil
	}

	if len(node.Or) > 0 {
		parts := make([]string, 0, len(node.Or))
		var args []any
		for _, child := range node.Or {
			subExpr, subArgs, err := compileSmartListNode(child, now)
			if err != nil {
				return "", nil, err
			}
			parts = append(parts, "("+subExpr+")")
			args = append(args, subArgs...)
		}
		return strings.Join(parts, " OR "), args, nil
	}

	if node.Not != nil {
		subExpr, subArgs, err := compileSmartListNode(node.Not, now)
		if err != nil {
			return "", nil, err
		}
		return "NOT (" + subExpr + ")", subArgs, nil
	}

	return compileSmartListPredicate(node, now)
}

func compileSmartListPredicate(node *domain.SmartListNode, now time.Time) (string, []any, error) {
	field := strings.ToLower(strings.TrimSpace(node.Field))
	op := strings.ToLower(strings.TrimSpace(node.Op))
	if op == "" {
		if field == "keyword" {
			op = "contains"
		} else {
			op = "eq"
		}
	}

	switch field {
	case "platform":
		return compileStringColumnPredicate("LOWER(i.platform)", op, node.Value, true)
	case "kind":
		return compileStringColumnPredicate("LOWER(i.kind)", op, node.Value, true)
	case "capture_channel":
		return compileStringColumnPredicate("LOWER(i.capture_channel)", op, node.Value, true)
	case "folder_id":
		return compileFolderPredicate(op, node.Value, node.IncludeSubfolders)
	case "inbox":
		b, ok := asBool(node.Value)
		if !ok {
			return "", nil, fmt.Errorf("%w: inbox expects boolean value", domain.ErrInvalidInput)
		}
		if b {
			return "i.folder_id IS NULL", nil, nil
		}
		return "i.folder_id IS NOT NULL", nil, nil
	case "tag_id":
		return compileTagPredicate(op, node.Value, node.IncludeChildTags)
	case "tag_status":
		val, ok := asNonEmptyString(node.Value)
		if !ok {
			return "", nil, fmt.Errorf("%w: tag_status expects string value", domain.ErrInvalidInput)
		}
		val = strings.ToLower(val)
		switch op {
		case "eq":
			return "EXISTS (SELECT 1 FROM item_tags it JOIN tags t ON t.id = it.tag_id WHERE it.item_id = i.id AND t.status = ?)", []any{val}, nil
		case "neq":
			return "NOT EXISTS (SELECT 1 FROM item_tags it JOIN tags t ON t.id = it.tag_id WHERE it.item_id = i.id AND t.status = ?)", []any{val}, nil
		default:
			return "", nil, fmt.Errorf("%w: unsupported operator %q for tag_status", domain.ErrInvalidInput, op)
		}
	case "has_tags":
		b, ok := asBool(node.Value)
		if !ok {
			return "", nil, fmt.Errorf("%w: has_tags expects boolean value", domain.ErrInvalidInput)
		}
		if b {
			return "EXISTS (SELECT 1 FROM item_tags it WHERE it.item_id = i.id)", nil, nil
		}
		return "NOT EXISTS (SELECT 1 FROM item_tags it WHERE it.item_id = i.id)", nil, nil
	case "has_note":
		b, ok := asBool(node.Value)
		if !ok {
			return "", nil, fmt.Errorf("%w: has_note expects boolean value", domain.ErrInvalidInput)
		}
		if b {
			return "TRIM(i.note) != ''", nil, nil
		}
		return "TRIM(i.note) = ''", nil, nil
	case "created_at":
		return compileTimePredicate("i.created_at", op, node.Value, now)
	case "updated_at":
		return compileTimePredicate("i.updated_at", op, node.Value, now)
	case "source_created_at":
		return compileTimePredicate("COALESCE(i.source_created_at, i.created_at)", op, node.Value, now)
	case "keyword":
		val, ok := asNonEmptyString(node.Value)
		if !ok {
			return "", nil, fmt.Errorf("%w: keyword expects non-empty string", domain.ErrInvalidInput)
		}
		if op != "contains" && op != "eq" {
			return "", nil, fmt.Errorf("%w: unsupported operator %q for keyword", domain.ErrInvalidInput, op)
		}
		expr, args := compileHybridKeywordSQL(val)
		if expr == "" {
			return "1 = 1", nil, nil
		}
		return expr, args, nil
	case "meta.uploader":
		uploaderExpr := `COALESCE(
			NULLIF(json_extract(i.meta_json, '$.uploader'), ''),
			NULLIF(json_extract(i.meta_json, '$.nickname'), ''),
			NULLIF(json_extract(i.meta_json, '$.channel'), ''),
			NULLIF(json_extract(i.meta_json, '$.author'), ''),
			NULLIF(json_extract(i.meta_json, '$.owner'), ''),
			''
		)`
		return compileMetaTextPredicate(uploaderExpr, op, node.Value)
	case "meta.lang":
		langExpr := `COALESCE(
			NULLIF(json_extract(i.meta_json, '$.primary_language'), ''),
			NULLIF(json_extract(i.meta_json, '$.language'), ''),
			''
		)`
		return compileMetaTextPredicate(langExpr, op, node.Value)
	case "meta.stars":
		return compileMetaNumberPredicate("$.stars", op, node.Value)
	case "meta.duration":
		return compileMetaNumberPredicate("$.duration", op, node.Value)
	case "meta.archived":
		return compileMetaBoolPredicate("$.archived", op, node.Value)
	case "meta.is_invalid":
		return compileMetaBoolPredicate("$.is_invalid", op, node.Value)
	default:
		if key, ok := strings.CutPrefix(field, "meta."); ok {
			if !validSmartListMetaKeyRe.MatchString(key) {
				return "", nil, fmt.Errorf("%w: invalid meta key %q", domain.ErrInvalidInput, key)
			}
			return compileGenericMetaPredicate("$."+key, op, node.Value)
		}
		return "", nil, fmt.Errorf("%w: unsupported smartlist field %q", domain.ErrInvalidInput, node.Field)
	}
}

func compileStringColumnPredicate(colExpr, op string, raw any, lowercase bool) (string, []any, error) {
	norm := func(s string) string {
		s = strings.TrimSpace(s)
		if lowercase {
			return strings.ToLower(s)
		}
		return s
	}
	switch op {
	case "eq":
		s, ok := asNonEmptyString(raw)
		if !ok {
			return "", nil, fmt.Errorf("%w: expected non-empty string value", domain.ErrInvalidInput)
		}
		return colExpr + " = ?", []any{norm(s)}, nil
	case "neq":
		s, ok := asNonEmptyString(raw)
		if !ok {
			return "", nil, fmt.Errorf("%w: expected non-empty string value", domain.ErrInvalidInput)
		}
		return colExpr + " != ?", []any{norm(s)}, nil
	case "in":
		vals := cleanNonEmptyStrings(domain.ExtractStringSlice(raw), lowercase)
		if len(vals) == 0 {
			return "", nil, fmt.Errorf("%w: in operator requires non-empty string list", domain.ErrInvalidInput)
		}
		ph, args := makePlaceholders(vals)
		return colExpr + " IN (" + ph + ")", args, nil
	default:
		return "", nil, fmt.Errorf("%w: unsupported operator %q", domain.ErrInvalidInput, op)
	}
}

func compileFolderPredicate(op string, raw any, includeSubfolders *bool) (string, []any, error) {
	includeSub := true
	if includeSubfolders != nil {
		includeSub = *includeSubfolders
	}

	var ids []string
	switch op {
	case "eq", "neq":
		s, ok := asNonEmptyString(raw)
		if !ok {
			return "", nil, fmt.Errorf("%w: folder_id requires non-empty folder id", domain.ErrInvalidInput)
		}
		ids = []string{s}
	case "in":
		ids = cleanNonEmptyStrings(domain.ExtractStringSlice(raw), false)
		if len(ids) == 0 {
			return "", nil, fmt.Errorf("%w: folder_id in requires non-empty folder id list", domain.ErrInvalidInput)
		}
	default:
		return "", nil, fmt.Errorf("%w: unsupported operator %q for folder_id", domain.ErrInvalidInput, op)
	}

	var targetSetSQL string
	var args []any
	if includeSub {
		if len(ids) == 1 {
			targetSetSQL = "WITH RECURSIVE ft(id) AS (SELECT ? UNION ALL SELECT f.id FROM folders f JOIN ft ON f.parent_id = ft.id) SELECT id FROM ft"
			args = []any{ids[0]}
		} else {
			vals := make([]string, len(ids))
			args = make([]any, len(ids))
			for i, id := range ids {
				vals[i] = "(?)"
				args[i] = id
			}
			targetSetSQL = "WITH RECURSIVE ft(id) AS (VALUES " + strings.Join(vals, ",") + " UNION ALL SELECT f.id FROM folders f JOIN ft ON f.parent_id = ft.id) SELECT id FROM ft"
		}
	} else {
		ph, phArgs := makePlaceholders(ids)
		targetSetSQL = ph
		args = phArgs
	}

	switch op {
	case "eq", "in":
		return "(i.folder_id IS NOT NULL AND i.folder_id IN (" + targetSetSQL + "))", args, nil
	case "neq":
		return "(i.folder_id IS NULL OR i.folder_id NOT IN (" + targetSetSQL + "))", args, nil
	default:
		return "", nil, fmt.Errorf("%w: unsupported operator %q for folder_id", domain.ErrInvalidInput, op)
	}
}

func compileTagPredicate(op string, raw any, includeChildTags *bool) (string, []any, error) {
	rollup := true
	if includeChildTags != nil {
		rollup = *includeChildTags
	}

	var ids []string
	switch op {
	case "eq", "neq":
		s, ok := asNonEmptyString(raw)
		if !ok {
			return "", nil, fmt.Errorf("%w: tag_id requires non-empty tag id", domain.ErrInvalidInput)
		}
		ids = []string{s}
	case "in":
		ids = cleanNonEmptyStrings(domain.ExtractStringSlice(raw), false)
		if len(ids) == 0 {
			return "", nil, fmt.Errorf("%w: tag_id in requires non-empty tag id list", domain.ErrInvalidInput)
		}
	default:
		return "", nil, fmt.Errorf("%w: unsupported operator %q for tag_id", domain.ErrInvalidInput, op)
	}

	var existsSQL string
	var args []any
	if rollup {
		if len(ids) == 1 {
			existsSQL = "EXISTS (SELECT 1 FROM item_tags it JOIN tags t ON t.id = it.tag_id WHERE it.item_id = i.id AND (t.id = ? OR t.parent_id = ?))"
			args = []any{ids[0], ids[0]}
		} else {
			ph, phArgs := makePlaceholders(ids)
			existsSQL = "EXISTS (SELECT 1 FROM item_tags it JOIN tags t ON t.id = it.tag_id WHERE it.item_id = i.id AND (t.id IN (" + ph + ") OR t.parent_id IN (" + ph + ")))"
			args = append(args, phArgs...)
			args = append(args, phArgs...)
		}
	} else {
		ph, phArgs := makePlaceholders(ids)
		existsSQL = "EXISTS (SELECT 1 FROM item_tags it WHERE it.item_id = i.id AND it.tag_id IN (" + ph + "))"
		args = phArgs
	}

	if op == "neq" {
		return "NOT " + existsSQL, args, nil
	}
	return existsSQL, args, nil
}

func compileTimePredicate(colExpr, op string, raw any, now time.Time) (string, []any, error) {
	if op == "within_days" {
		days, ok := asNumber(raw)
		if !ok || days <= 0 || days > 36500 {
			return "", nil, fmt.Errorf("%w: within_days expects positive number of days", domain.ErrInvalidInput)
		}
		cutoff := now.UTC().Add(-time.Duration(days * float64(24*time.Hour)))
		return "COALESCE(julianday(" + colExpr + "), 0) >= julianday(?)", []any{formatTime(cutoff)}, nil
	}

	rawStr, ok := asNonEmptyString(raw)
	if !ok {
		return "", nil, fmt.Errorf("%w: time predicate requires RFC3339 or YYYY-MM-DD value", domain.ErrInvalidInput)
	}
	ts, err := parseSmartListTimestamp(rawStr, op == "gt" || op == "lte")
	if err != nil {
		return "", nil, err
	}

	var cmp string
	switch op {
	case "gt":
		cmp = ">"
	case "gte":
		cmp = ">="
	case "lt":
		cmp = "<"
	case "lte":
		cmp = "<="
	default:
		return "", nil, fmt.Errorf("%w: unsupported time operator %q", domain.ErrInvalidInput, op)
	}
	return "COALESCE(julianday(" + colExpr + "), 0) " + cmp + " julianday(?)", []any{formatTime(ts)}, nil
}

func parseSmartListTimestamp(raw string, endOfDay bool) (time.Time, error) {
	s := strings.TrimSpace(raw)
	if t, err := time.Parse(time.RFC3339Nano, s); err == nil {
		return t.UTC(), nil
	}
	if t, err := time.Parse(time.RFC3339, s); err == nil {
		return t.UTC(), nil
	}
	if d, err := time.Parse("2006-01-02", s); err == nil {
		if endOfDay {
			return time.Date(d.Year(), d.Month(), d.Day(), 23, 59, 59, 999999000, time.UTC), nil
		}
		return time.Date(d.Year(), d.Month(), d.Day(), 0, 0, 0, 0, time.UTC), nil
	}
	return time.Time{}, fmt.Errorf("%w: invalid timestamp %q (expected RFC3339 or YYYY-MM-DD)", domain.ErrInvalidInput, raw)
}

func compileMetaTextPredicate(colExpr, op string, raw any) (string, []any, error) {
	switch op {
	case "eq":
		s, ok := asNonEmptyString(raw)
		if !ok {
			return "", nil, fmt.Errorf("%w: expected non-empty string", domain.ErrInvalidInput)
		}
		return "LOWER(" + colExpr + ") = LOWER(?)", []any{s}, nil
	case "neq":
		s, ok := asNonEmptyString(raw)
		if !ok {
			return "", nil, fmt.Errorf("%w: expected non-empty string", domain.ErrInvalidInput)
		}
		return "LOWER(" + colExpr + ") != LOWER(?)", []any{s}, nil
	case "in":
		vals := cleanNonEmptyStrings(domain.ExtractStringSlice(raw), true)
		if len(vals) == 0 {
			return "", nil, fmt.Errorf("%w: expected non-empty string list", domain.ErrInvalidInput)
		}
		ph, args := makePlaceholders(vals)
		return "LOWER(" + colExpr + ") IN (" + ph + ")", args, nil
	case "contains":
		s, ok := asNonEmptyString(raw)
		if !ok {
			return "", nil, fmt.Errorf("%w: expected non-empty string", domain.ErrInvalidInput)
		}
		pat := "%" + escapeLike(strings.ToLower(s)) + "%"
		return "LOWER(" + colExpr + `) LIKE ? ESCAPE '\'`, []any{pat}, nil
	default:
		return "", nil, fmt.Errorf("%w: unsupported operator %q", domain.ErrInvalidInput, op)
	}
}

func compileMetaNumberPredicate(jsonPath, op string, raw any) (string, []any, error) {
	num, ok := asNumber(raw)
	if !ok {
		return "", nil, fmt.Errorf("%w: numeric value required for %s", domain.ErrInvalidInput, jsonPath)
	}
	var expr string
	switch op {
	case "eq":
		expr = "(COALESCE(json_type(i.meta_json, ?), '') IN ('integer', 'real') AND CAST(json_extract(i.meta_json, ?) AS REAL) = ?)"
	case "neq":
		expr = "(COALESCE(json_type(i.meta_json, ?), '') IN ('integer', 'real') AND CAST(json_extract(i.meta_json, ?) AS REAL) != ?)"
	case "gt":
		expr = "(COALESCE(json_type(i.meta_json, ?), '') IN ('integer', 'real') AND CAST(json_extract(i.meta_json, ?) AS REAL) > ?)"
	case "gte":
		expr = "(COALESCE(json_type(i.meta_json, ?), '') IN ('integer', 'real') AND CAST(json_extract(i.meta_json, ?) AS REAL) >= ?)"
	case "lt":
		expr = "(COALESCE(json_type(i.meta_json, ?), '') IN ('integer', 'real') AND CAST(json_extract(i.meta_json, ?) AS REAL) < ?)"
	case "lte":
		expr = "(COALESCE(json_type(i.meta_json, ?), '') IN ('integer', 'real') AND CAST(json_extract(i.meta_json, ?) AS REAL) <= ?)"
	default:
		return "", nil, fmt.Errorf("%w: unsupported numeric operator %q", domain.ErrInvalidInput, op)
	}
	return expr, []any{jsonPath, jsonPath, num}, nil
}

func compileMetaBoolPredicate(jsonPath, op string, raw any) (string, []any, error) {
	if op != "eq" {
		return "", nil, fmt.Errorf("%w: boolean meta predicate only supports eq", domain.ErrInvalidInput)
	}
	b, ok := asBool(raw)
	if !ok {
		return "", nil, fmt.Errorf("%w: boolean value required for %s", domain.ErrInvalidInput, jsonPath)
	}
	if b {
		return "(COALESCE(json_extract(i.meta_json, ?), 0) = 1)", []any{jsonPath}, nil
	}
	return "(COALESCE(json_extract(i.meta_json, ?), 0) = 0)", []any{jsonPath}, nil
}

func compileGenericMetaPredicate(jsonPath, op string, raw any) (string, []any, error) {
	switch op {
	case "exists":
		b, ok := asBool(raw)
		if !ok {
			return "", nil, fmt.Errorf("%w: exists expects boolean", domain.ErrInvalidInput)
		}
		if b {
			return "(json_type(i.meta_json, ?) IS NOT NULL AND json_type(i.meta_json, ?) != 'null')", []any{jsonPath, jsonPath}, nil
		}
		return "(json_type(i.meta_json, ?) IS NULL OR json_type(i.meta_json, ?) = 'null')", []any{jsonPath, jsonPath}, nil
	case "gt", "gte", "lt", "lte":
		return compileMetaNumberPredicate(jsonPath, op, raw)
	case "contains":
		s, ok := asNonEmptyString(raw)
		if !ok {
			return "", nil, fmt.Errorf("%w: expected non-empty string", domain.ErrInvalidInput)
		}
		pat := "%" + escapeLike(strings.ToLower(s)) + "%"
		return `LOWER(COALESCE(CAST(json_extract(i.meta_json, ?) AS TEXT), '')) LIKE ? ESCAPE '\'`, []any{jsonPath, pat}, nil
	case "eq", "neq":
		if b, ok := asBool(raw); ok {
			if op == "neq" {
				b = !b
			}
			return compileMetaBoolPredicate(jsonPath, "eq", b)
		}
		if _, ok := asNumber(raw); ok {
			return compileMetaNumberPredicate(jsonPath, op, raw)
		}
		s, ok := asNonEmptyString(raw)
		if !ok {
			return "", nil, fmt.Errorf("%w: expected non-empty string", domain.ErrInvalidInput)
		}
		if op == "neq" {
			return "LOWER(COALESCE(CAST(json_extract(i.meta_json, ?) AS TEXT), '')) != LOWER(?)", []any{jsonPath, s}, nil
		}
		return "LOWER(COALESCE(CAST(json_extract(i.meta_json, ?) AS TEXT), '')) = LOWER(?)", []any{jsonPath, s}, nil
	default:
		return "", nil, fmt.Errorf("%w: unsupported operator %q for meta field", domain.ErrInvalidInput, op)
	}
}

func compileHybridKeywordSQL(rawQuery string) (string, []any) {
	trigramTerms, shortTerms := splitHybridSearchTerms(rawQuery)
	if len(trigramTerms) == 0 && len(shortTerms) == 0 {
		return "", nil
	}
	var parts []string
	var args []any
	if len(trigramTerms) > 0 {
		parts = append(parts, "i.id IN (SELECT item_id FROM items_fts WHERE items_fts MATCH ?)")
		args = append(args, formatFTS5TrigramQuery(trigramTerms))
	}
	if len(shortTerms) > 0 {
		shortClauses := make([]string, 0, len(shortTerms))
		for _, term := range shortTerms {
			pat := "%" + escapeLike(strings.ToLower(term)) + "%"
			shortClauses = append(shortClauses, `(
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
		parts = append(parts, "EXISTS (SELECT 1 FROM items_search s WHERE s.item_id = i.id AND "+strings.Join(shortClauses, " AND ")+")")
	}
	return strings.Join(parts, " AND "), args
}

func buildSmartListOrderClause(sortBy, sortDir string) string {
	dir := "DESC"
	if strings.EqualFold(sortDir, "asc") {
		dir = "ASC"
	}
	switch sortBy {
	case "stars":
		return "ORDER BY CASE WHEN COALESCE(json_type(i.meta_json, '$.stars'), '') IN ('integer', 'real') THEN 0 ELSE 1 END ASC, CAST(json_extract(i.meta_json, '$.stars') AS REAL) " + dir + ", i.created_at DESC, i.id DESC"
	case "duration":
		return "ORDER BY CASE WHEN COALESCE(json_type(i.meta_json, '$.duration'), '') IN ('integer', 'real') THEN 0 ELSE 1 END ASC, CAST(json_extract(i.meta_json, '$.duration') AS REAL) " + dir + ", i.created_at DESC, i.id DESC"
	default:
		return buildItemOrderClause(sortBy, sortDir)
	}
}

func mapSmartList(row sqlcgen.Smartlist) (domain.SmartList, error) {
	createdAt, err := parseTime(row.CreatedAt)
	if err != nil {
		return domain.SmartList{}, err
	}
	updatedAt, err := parseTime(row.UpdatedAt)
	if err != nil {
		return domain.SmartList{}, err
	}
	var ast domain.SmartListNode
	if strings.TrimSpace(row.QueryAstJson) != "" {
		// Best-effort decode so legacy/non-canonical test fixtures don't crash list queries.
		_ = json.Unmarshal([]byte(row.QueryAstJson), &ast)
	}
	return domain.SmartList{
		ID:           row.ID,
		ParentID:     nullStringPtr(row.ParentID),
		Name:         row.Name,
		Icon:         row.Icon,
		QueryAST:     ast,
		QueryASTJSON: row.QueryAstJson,
		ViewMode:     domain.SmartListViewMode(row.ViewMode),
		SortBy:       row.SortBy,
		SortDir:      row.SortDir,
		SortOrder:    row.SortOrder,
		CreatedAt:    createdAt,
		UpdatedAt:    updatedAt,
	}, nil
}

func makePlaceholders(vals []string) (string, []any) {
	ph := make([]string, len(vals))
	args := make([]any, len(vals))
	for i, v := range vals {
		ph[i] = "?"
		args[i] = v
	}
	return strings.Join(ph, ","), args
}

func cleanNonEmptyStrings(in []string, lowercase bool) []string {
	out := make([]string, 0, len(in))
	seen := make(map[string]struct{}, len(in))
	for _, raw := range in {
		s := strings.TrimSpace(raw)
		if s == "" {
			continue
		}
		if lowercase {
			s = strings.ToLower(s)
		}
		if _, dup := seen[s]; dup {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
}

func asNonEmptyString(v any) (string, bool) {
	s, ok := v.(string)
	if !ok {
		return "", false
	}
	s = strings.TrimSpace(s)
	return s, s != ""
}

func asBool(v any) (bool, bool) {
	b, ok := v.(bool)
	return b, ok
}

func asNumber(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		if math.IsNaN(n) || math.IsInf(n, 0) {
			return 0, false
		}
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	case json.Number:
		f, err := n.Float64()
		if err != nil || math.IsNaN(f) || math.IsInf(f, 0) {
			return 0, false
		}
		return f, true
	default:
		return 0, false
	}
}
