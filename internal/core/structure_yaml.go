package core

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/ogas1024/markhub/internal/domain"
	"go.yaml.in/yaml/v3"
)

const (
	maxPlanYAMLBytes           = 16 << 20 // 16 MiB
	maxSnapshotDecompressBytes = 64 << 20 // 64 MiB safety cap against gzip bombs
	maxMoveSamplesPerGroup     = 10
	maxRetagSamplesInDiff      = 20
	inboxDisplayPath           = "Inbox"
)

// ---------- YAML Wire Structs (Parsing with KnownFields=true) ----------

type yamlStructureDoc struct {
	SchemaVersion int                      `yaml:"schema_version"`
	BaseVersion   *int64                   `yaml:"base_version"`
	Intent        string                   `yaml:"intent,omitempty"`
	Folders       *[]yamlFolder            `yaml:"folders"`
	Tags          *[]yamlTag               `yaml:"tags"`
	TagMerges     []yamlTagMerge           `yaml:"tag_merges,omitempty"`
	ItemMode      string                   `yaml:"item_mode,omitempty"`
	Items         map[string]yamlItemPatch `yaml:"items,omitempty"`
}

type yamlFolder struct {
	ID        string       `yaml:"id,omitempty"`
	Name      string       `yaml:"name"`
	Icon      string       `yaml:"icon,omitempty"`
	SortOrder int64        `yaml:"sort_order,omitempty"`
	IsPrivate bool         `yaml:"is_private,omitempty"`
	Children  []yamlFolder `yaml:"children,omitempty"`
}

type yamlTag struct {
	ID          string   `yaml:"id,omitempty"`
	ParentID    *string  `yaml:"parent_id,omitempty"`
	Name        string   `yaml:"name"`
	Aliases     []string `yaml:"aliases,omitempty"`
	Status      string   `yaml:"status,omitempty"`
	Description string   `yaml:"description,omitempty"`
}

type yamlTagMerge struct {
	From       string `yaml:"from"`
	Into       string `yaml:"into"`
	AddAsAlias bool   `yaml:"add_as_alias,omitempty"`
}

type yamlItemPatch struct {
	Folder     yamlOptionalNullableString
	Tags       yamlOptionalStringSlice
	AddTags    []string
	RemoveTags []string
}

type yamlOptionalNullableString struct {
	Set   bool
	Value *string
}

type yamlOptionalStringSlice struct {
	Set    bool
	Values []string
}

func (p *yamlItemPatch) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind == yaml.ScalarNode && node.Tag == "!!null" {
		return nil
	}
	if node.Kind != yaml.MappingNode {
		return fmt.Errorf("line %d: item entry must be a YAML mapping", node.Line)
	}
	seen := make(map[string]struct{}, len(node.Content)/2)
	for i := 0; i+1 < len(node.Content); i += 2 {
		keyNode := node.Content[i]
		valNode := node.Content[i+1]
		key := keyNode.Value
		if _, dup := seen[key]; dup {
			return fmt.Errorf("line %d: duplicate key %q in item entry", keyNode.Line, key)
		}
		seen[key] = struct{}{}

		switch key {
		case "folder":
			p.Folder.Set = true
			if valNode.Kind == yaml.ScalarNode && valNode.Tag == "!!null" {
				p.Folder.Value = nil
			} else if valNode.Kind == yaml.ScalarNode {
				var s string
				if err := valNode.Decode(&s); err != nil {
					return fmt.Errorf("line %d: invalid folder value: %w", valNode.Line, err)
				}
				p.Folder.Value = &s
			} else {
				return fmt.Errorf("line %d: folder must be a folder id, new:<alias>, or null", valNode.Line)
			}
		case "tags":
			vals, err := decodeYAMLStringList(valNode, "tags")
			if err != nil {
				return err
			}
			p.Tags.Set = true
			p.Tags.Values = vals
		case "add_tags":
			vals, err := decodeYAMLStringList(valNode, "add_tags")
			if err != nil {
				return err
			}
			p.AddTags = vals
		case "remove_tags":
			vals, err := decodeYAMLStringList(valNode, "remove_tags")
			if err != nil {
				return err
			}
			p.RemoveTags = vals
		default:
			return fmt.Errorf("line %d: field %s not found in type core.yamlItemPatch", keyNode.Line, key)
		}
	}
	return nil
}

func decodeYAMLStringList(node *yaml.Node, fieldName string) ([]string, error) {
	if node.Kind == yaml.ScalarNode && node.Tag == "!!null" {
		return []string{}, nil
	}
	if node.Kind != yaml.SequenceNode {
		return nil, fmt.Errorf("line %d: %s must be a list of tag references", node.Line, fieldName)
	}
	out := make([]string, 0, len(node.Content))
	for _, elem := range node.Content {
		if elem.Kind != yaml.ScalarNode {
			return nil, fmt.Errorf("line %d: each entry in %s must be a string", elem.Line, fieldName)
		}
		var s string
		if err := elem.Decode(&s); err != nil {
			return nil, fmt.Errorf("line %d: invalid %s entry: %w", elem.Line, fieldName, err)
		}
		out = append(out, s)
	}
	return out, nil
}

// ---------- YAML Export Structs ----------

type yamlExportDoc struct {
	SchemaVersion int                       `yaml:"schema_version"`
	BaseVersion   int64                     `yaml:"base_version"`
	Folders       []yamlExportFolder        `yaml:"folders"`
	Tags          []yamlExportTag           `yaml:"tags"`
	ItemMode      string                    `yaml:"item_mode"`
	Items         map[string]yamlExportItem `yaml:"items,omitempty"`
}

type yamlExportFolder struct {
	ID        string             `yaml:"id"`
	Name      string             `yaml:"name"`
	Icon      string             `yaml:"icon,omitempty"`
	SortOrder int64              `yaml:"sort_order,omitempty"`
	IsPrivate bool               `yaml:"is_private,omitempty"`
	Children  []yamlExportFolder `yaml:"children,omitempty"`
}

type yamlExportTag struct {
	ID          string   `yaml:"id"`
	ParentID    *string  `yaml:"parent_id,omitempty"`
	Name        string   `yaml:"name"`
	Aliases     []string `yaml:"aliases,omitempty"`
	Status      string   `yaml:"status"`
	Description string   `yaml:"description,omitempty"`
}

type yamlExportItem struct {
	Folder *string  `yaml:"folder"`
	Tags   []string `yaml:"tags,omitempty"`
}

func renderStructureYAML(state domain.StructureState, includeItems bool) (string, error) {
	childrenByParent := make(map[string][]domain.Folder, len(state.Folders))
	for _, f := range state.Folders {
		parentKey := ""
		if f.ParentID != nil {
			parentKey = *f.ParentID
		}
		childrenByParent[parentKey] = append(childrenByParent[parentKey], f)
	}
	var buildExportFolders func(parentKey string) []yamlExportFolder
	buildExportFolders = func(parentKey string) []yamlExportFolder {
		kids := childrenByParent[parentKey]
		out := make([]yamlExportFolder, 0, len(kids))
		for _, f := range kids {
			out = append(out, yamlExportFolder{
				ID:        f.ID,
				Name:      f.Name,
				Icon:      f.Icon,
				SortOrder: f.SortOrder,
				IsPrivate: f.IsPrivate,
				Children:  buildExportFolders(f.ID),
			})
		}
		return out
	}

	tagNameByID := make(map[string]string, len(state.Tags))
	exportTags := make([]yamlExportTag, 0, len(state.Tags))
	for _, t := range state.Tags {
		tagNameByID[t.ID] = t.Name
		exportTags = append(exportTags, yamlExportTag{
			ID:          t.ID,
			ParentID:    t.ParentID,
			Name:        t.Name,
			Aliases:     t.Aliases,
			Status:      string(t.Status),
			Description: t.Description,
		})
	}

	doc := yamlExportDoc{
		SchemaVersion: domain.StructureSchemaVersion,
		BaseVersion:   state.StructureVersion,
		Folders:       buildExportFolders(""),
		Tags:          exportTags,
		ItemMode:      "partial",
	}

	if includeItems {
		items := make(map[string]yamlExportItem, len(state.ActiveItems))
		for _, it := range state.ActiveItems {
			tagIDs := state.ItemTags[it.ID]
			tagNames := make([]string, 0, len(tagIDs))
			for _, tid := range tagIDs {
				if name, ok := tagNameByID[tid]; ok {
					tagNames = append(tagNames, name)
				}
			}
			slices.SortFunc(tagNames, func(a, b string) int {
				return strings.Compare(strings.ToLower(a), strings.ToLower(b))
			})
			items[it.ID] = yamlExportItem{
				Folder: it.FolderID,
				Tags:   tagNames,
			}
		}
		doc.Items = items
	}

	var buf bytes.Buffer
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(&doc); err != nil {
		return "", fmt.Errorf("encode structure yaml: %w", err)
	}
	if err := enc.Close(); err != nil {
		return "", fmt.Errorf("close yaml encoder: %w", err)
	}
	return buf.String(), nil
}

func parseStructureYAML(raw string) (yamlStructureDoc, error) {
	if strings.TrimSpace(raw) == "" {
		return yamlStructureDoc{}, fmt.Errorf("%w: structure yaml is required", domain.ErrInvalidInput)
	}
	if len(raw) > maxPlanYAMLBytes {
		return yamlStructureDoc{}, fmt.Errorf("%w: structure yaml exceeds %d bytes", domain.ErrInvalidInput, maxPlanYAMLBytes)
	}

	dec := yaml.NewDecoder(strings.NewReader(raw))
	dec.KnownFields(true)

	var doc yamlStructureDoc
	if err := dec.Decode(&doc); err != nil {
		return yamlStructureDoc{}, wrapYAMLDecodeError(err)
	}

	var extra any
	if err := dec.Decode(&extra); err != nil && !errors.Is(err, io.EOF) {
		return yamlStructureDoc{}, fmt.Errorf("%w: invalid trailing YAML content: %w", domain.ErrInvalidInput, err)
	} else if err == nil {
		return yamlStructureDoc{}, fmt.Errorf("%w: structure yaml must contain a single YAML document", domain.ErrInvalidInput)
	}

	return doc, nil
}

func wrapYAMLDecodeError(err error) error {
	msg := err.Error()
	lower := strings.ToLower(msg)
	for _, forbidden := range []string{"field note not found", "field delete not found", "field deleted not found", "field deleted_at not found", "field purge not found"} {
		if strings.Contains(lower, forbidden) {
			return fmt.Errorf("%w: structure.yaml forbids modifying item notes or deleting items (%w)", domain.ErrInvalidInput, err)
		}
	}
	return fmt.Errorf("%w: invalid structure yaml: %w", domain.ErrInvalidInput, err)
}

// ---------- Compiler & Validator ----------

type compiledTagMerge struct {
	FromTag    domain.Tag
	IntoID     string
	IntoName   string
	AddAsAlias bool
}

type compiledStructurePlan struct {
	Intent        string
	ItemMode      string
	BaseVersion   int64
	TargetFolders []domain.Folder
	TargetTags    []domain.Tag
	TagMerges     []compiledTagMerge
	FolderUpdates []domain.ItemFolderUpdate
	TagUpdates    []domain.ItemTagsUpdate
	SearchSyncIDs []string
	Diff          domain.PlanDiff
}

type compilePlanOptions struct {
	GenerateRealIDs    bool
	ReconcileMidFlight bool
	BaselineItemIDs    *[]string
	PlanCreatedAt      time.Time
	Now                time.Time
}

func compileStructurePlan(
	live domain.StructureState,
	doc yamlStructureDoc,
	opts compilePlanOptions,
) (compiledStructurePlan, error) {
	generateRealIDs := opts.GenerateRealIDs
	now := opts.Now
	if doc.SchemaVersion != domain.StructureSchemaVersion {
		return compiledStructurePlan{}, fmt.Errorf(
			"%w: unsupported schema_version %d (expected %d)",
			domain.ErrInvalidInput, doc.SchemaVersion, domain.StructureSchemaVersion,
		)
	}
	if doc.BaseVersion == nil || *doc.BaseVersion < 1 {
		return compiledStructurePlan{}, fmt.Errorf("%w: base_version is required", domain.ErrInvalidInput)
	}
	if *doc.BaseVersion != live.StructureVersion {
		return compiledStructurePlan{}, fmt.Errorf(
			"%w: base_version %d does not match current structure_version %d; re-export structure.yaml first",
			domain.ErrConflict, *doc.BaseVersion, live.StructureVersion,
		)
	}

	itemMode := strings.ToLower(strings.TrimSpace(doc.ItemMode))
	if itemMode == "" {
		itemMode = "partial"
	}
	if itemMode != "partial" && itemMode != "full" {
		return compiledStructurePlan{}, fmt.Errorf("%w: item_mode must be 'partial' or 'full', got %q", domain.ErrInvalidInput, doc.ItemMode)
	}

	// 1. Validate and compile Folders tree.
	liveFoldersByID := make(map[string]domain.Folder, len(live.Folders))
	for _, f := range live.Folders {
		liveFoldersByID[f.ID] = f
	}
	if doc.Folders == nil && len(live.Folders) > 0 {
		return compiledStructurePlan{}, fmt.Errorf(
			"%w: folders section is required when existing folders are present (use folders: [] to remove all folders)",
			domain.ErrInvalidInput,
		)
	}
	var rawFolders []yamlFolder
	if doc.Folders != nil {
		rawFolders = *doc.Folders
	}

	targetFolders := make([]domain.Folder, 0, len(rawFolders))
	targetFolderByID := make(map[string]domain.Folder)
	folderSymbolToID := make(map[string]string)
	seenFolderSymbols := make(map[string]struct{})
	anonFolderCounter := 0

	var walkFolders func(nodes []yamlFolder, parentConcreteID *string) error
	walkFolders = func(nodes []yamlFolder, parentConcreteID *string) error {
		siblingNames := make(map[string]struct{}, len(nodes))
		for _, yf := range nodes {
			name := strings.TrimSpace(yf.Name)
			if name == "" || len(name) > 128 {
				return fmt.Errorf("%w: folder name must be 1..128 characters", domain.ErrInvalidInput)
			}
			if _, dup := siblingNames[name]; dup {
				return fmt.Errorf("%w: duplicate sibling folder name %q", domain.ErrInvalidInput, name)
			}
			siblingNames[name] = struct{}{}

			rawID := strings.TrimSpace(yf.ID)
			var (
				symbolID   string
				concreteID string
				createdAt  = now
			)
			switch {
			case rawID == "":
				anonFolderCounter++
				symbolID = fmt.Sprintf("new:__folder_%d", anonFolderCounter)
				if generateRealIDs {
					concreteID = domain.NewID("fld")
				} else {
					concreteID = symbolID
				}
			case strings.HasPrefix(rawID, "new:"):
				alias := strings.TrimSpace(strings.TrimPrefix(rawID, "new:"))
				if alias == "" {
					return fmt.Errorf("%w: folder temporary reference %q must include a non-empty alias after 'new:'", domain.ErrInvalidInput, rawID)
				}
				symbolID = rawID
				if generateRealIDs {
					concreteID = domain.NewID("fld")
				} else {
					concreteID = symbolID
				}
			default:
				existing, ok := liveFoldersByID[rawID]
				if !ok {
					return fmt.Errorf("%w: unknown folder id %q (prefix new folders with 'new:')", domain.ErrInvalidInput, rawID)
				}
				symbolID = rawID
				concreteID = rawID
				createdAt = existing.CreatedAt
			}

			if _, dup := seenFolderSymbols[symbolID]; dup {
				return fmt.Errorf("%w: duplicate folder reference %q in structure.yaml", domain.ErrInvalidInput, symbolID)
			}
			seenFolderSymbols[symbolID] = struct{}{}
			folderSymbolToID[symbolID] = concreteID

			folder := domain.Folder{
				ID:        concreteID,
				ParentID:  cloneStringPtr(parentConcreteID),
				Name:      name,
				Icon:      strings.TrimSpace(yf.Icon),
				SortOrder: yf.SortOrder,
				IsPrivate: yf.IsPrivate,
				CreatedAt: createdAt,
				UpdatedAt: now,
			}
			targetFolders = append(targetFolders, folder)
			targetFolderByID[concreteID] = folder

			childParent := concreteID
			if err := walkFolders(yf.Children, &childParent); err != nil {
				return err
			}
		}
		return nil
	}
	if err := walkFolders(rawFolders, nil); err != nil {
		return compiledStructurePlan{}, err
	}

	// 2. Validate and compile Tags & Tag Merges.
	liveTagsByID := make(map[string]domain.Tag, len(live.Tags))
	liveTagsByLowerName := make(map[string]domain.Tag, len(live.Tags))
	for _, t := range live.Tags {
		liveTagsByID[t.ID] = t
		liveTagsByLowerName[strings.ToLower(t.Name)] = t
	}
	if doc.Tags == nil && len(live.Tags) > 0 {
		return compiledStructurePlan{}, fmt.Errorf(
			"%w: tags section is required when existing tags are present (use tags: [] to remove all tags)",
			domain.ErrInvalidInput,
		)
	}
	var rawTags []yamlTag
	if doc.Tags != nil {
		rawTags = *doc.Tags
	}

	type pendingTag struct {
		symbolID   string
		concreteID string
		parentRef  string
		tag        domain.Tag
	}
	pendingTags := make([]pendingTag, 0, len(rawTags))
	tagSymbolToIdx := make(map[string]int, len(rawTags))
	targetNameOwner := make(map[string]string, len(rawTags)) // lower(name) -> concreteID
	anonTagCounter := 0

	for _, yt := range rawTags {
		name := strings.TrimSpace(yt.Name)
		if name == "" || utf8.RuneCountInString(name) > 128 {
			return compiledStructurePlan{}, fmt.Errorf("%w: tag name must be 1..128 characters", domain.ErrInvalidInput)
		}

		rawID := strings.TrimSpace(yt.ID)
		var (
			symbolID      string
			concreteID    string
			createdAt     = now
			defaultStatus = domain.TagStatusDraft
		)
		switch {
		case rawID == "":
			anonTagCounter++
			symbolID = fmt.Sprintf("new:__tag_%d", anonTagCounter)
			if generateRealIDs {
				concreteID = domain.NewID("tag")
			} else {
				concreteID = symbolID
			}
		case strings.HasPrefix(rawID, "new:"):
			alias := strings.TrimSpace(strings.TrimPrefix(rawID, "new:"))
			if alias == "" {
				return compiledStructurePlan{}, fmt.Errorf("%w: tag temporary reference %q must include a non-empty alias after 'new:'", domain.ErrInvalidInput, rawID)
			}
			symbolID = rawID
			if generateRealIDs {
				concreteID = domain.NewID("tag")
			} else {
				concreteID = symbolID
			}
		default:
			existing, ok := liveTagsByID[rawID]
			if !ok {
				return compiledStructurePlan{}, fmt.Errorf("%w: unknown tag id %q (prefix new tags with 'new:')", domain.ErrInvalidInput, rawID)
			}
			symbolID = rawID
			concreteID = rawID
			createdAt = existing.CreatedAt
			defaultStatus = existing.Status
		}

		if _, dup := tagSymbolToIdx[symbolID]; dup {
			return compiledStructurePlan{}, fmt.Errorf("%w: duplicate tag reference %q in structure.yaml", domain.ErrInvalidInput, symbolID)
		}

		lowerName := strings.ToLower(name)
		if _, dup := targetNameOwner[lowerName]; dup {
			return compiledStructurePlan{}, fmt.Errorf("%w: duplicate tag name %q (case-insensitive)", domain.ErrInvalidInput, name)
		}
		targetNameOwner[lowerName] = concreteID

		status := domain.TagStatus(strings.TrimSpace(yt.Status))
		if status == "" {
			status = defaultStatus
		}
		if !status.Valid() {
			return compiledStructurePlan{}, fmt.Errorf("%w: tag %q has invalid status %q (must be 'formal' or 'draft')", domain.ErrInvalidInput, name, yt.Status)
		}

		aliases, err := validateAndNormalizeAliases(yt.Aliases, name)
		if err != nil {
			return compiledStructurePlan{}, fmt.Errorf("%w (tag %q)", err, name)
		}

		parentRef := ""
		if yt.ParentID != nil {
			parentRef = strings.TrimSpace(*yt.ParentID)
		}

		tagSymbolToIdx[symbolID] = len(pendingTags)
		pendingTags = append(pendingTags, pendingTag{
			symbolID:   symbolID,
			concreteID: concreteID,
			parentRef:  parentRef,
			tag: domain.Tag{
				ID:          concreteID,
				Name:        name,
				Aliases:     aliases,
				Status:      status,
				Description: strings.TrimSpace(yt.Description),
				CreatedAt:   createdAt,
				UpdatedAt:   now,
			},
		})
	}

	// Resolve tag parent_id links and enforce shallow 2-level hierarchy (depth <= 2).
	for i := range pendingTags {
		ref := pendingTags[i].parentRef
		if ref == "" {
			continue
		}
		parentIdx, ok := tagSymbolToIdx[ref]
		if !ok {
			return compiledStructurePlan{}, fmt.Errorf("%w: tag %q references unknown parent_id %q", domain.ErrInvalidInput, pendingTags[i].tag.Name, ref)
		}
		if parentIdx == i {
			return compiledStructurePlan{}, fmt.Errorf("%w: tag %q cannot be its own parent", domain.ErrInvalidInput, pendingTags[i].tag.Name)
		}
		if pendingTags[parentIdx].parentRef != "" {
			return compiledStructurePlan{}, fmt.Errorf("%w: tag %q exceeds max 2-level tag depth (parent %q already has a parent)", domain.ErrInvalidInput, pendingTags[i].tag.Name, pendingTags[parentIdx].tag.Name)
		}
		pid := pendingTags[parentIdx].concreteID
		pendingTags[i].tag.ParentID = &pid
	}

	// Enforce no explicit alias collisions across target tags (same-tag name <-> alias swaps are naturally allowed).
	claimedAliasOwner := make(map[string]string) // lower(alias) -> concreteID
	for i := range pendingTags {
		t := pendingTags[i].tag
		for _, a := range t.Aliases {
			norm := strings.ToLower(a)
			if owner, collides := targetNameOwner[norm]; collides && owner != t.ID {
				return compiledStructurePlan{}, fmt.Errorf("%w: alias %q on tag %q collides with another tag's name", domain.ErrInvalidInput, a, t.Name)
			}
			if owner, collides := claimedAliasOwner[norm]; collides && owner != t.ID {
				return compiledStructurePlan{}, fmt.Errorf("%w: alias %q is assigned to multiple tags", domain.ErrInvalidInput, a)
			}
			claimedAliasOwner[norm] = t.ID
		}
	}

	// Validate tag_merges and propagate aliases onto targets.
	targetTagByRef := make(map[string]int, len(pendingTags))
	for i, pt := range pendingTags {
		targetTagByRef[strings.ToLower(pt.symbolID)] = i
		targetTagByRef[strings.ToLower(pt.tag.Name)] = i
	}

	compiledMerges := make([]compiledTagMerge, 0, len(doc.TagMerges))
	mergeByFromID := make(map[string]string, len(doc.TagMerges)) // liveFromID -> targetConcreteID
	for _, ym := range doc.TagMerges {
		fromRef := strings.TrimSpace(ym.From)
		intoRef := strings.TrimSpace(ym.Into)
		if fromRef == "" || intoRef == "" {
			return compiledStructurePlan{}, fmt.Errorf("%w: tag_merges entries require both 'from' and 'into'", domain.ErrInvalidInput)
		}
		fromTag, ok := liveTagsByID[fromRef]
		if !ok {
			fromTag, ok = liveTagsByLowerName[strings.ToLower(fromRef)]
		}
		if !ok {
			return compiledStructurePlan{}, fmt.Errorf("%w: tag_merges.from %q does not match an existing tag", domain.ErrInvalidInput, ym.From)
		}
		if _, dup := mergeByFromID[fromTag.ID]; dup {
			return compiledStructurePlan{}, fmt.Errorf("%w: tag %q appears multiple times in tag_merges", domain.ErrInvalidInput, fromTag.Name)
		}
		if _, kept := tagSymbolToIdx[fromTag.ID]; kept {
			return compiledStructurePlan{}, fmt.Errorf("%w: tag %q (%s) cannot be both kept in tags and merged away in tag_merges", domain.ErrInvalidInput, fromTag.Name, fromTag.ID)
		}

		intoIdx, ok := targetTagByRef[strings.ToLower(intoRef)]
		if !ok {
			return compiledStructurePlan{}, fmt.Errorf("%w: tag_merges.into %q does not match any surviving or new tag in tags", domain.ErrInvalidInput, ym.Into)
		}
		intoTag := &pendingTags[intoIdx].tag
		if fromTag.ID == intoTag.ID {
			return compiledStructurePlan{}, fmt.Errorf("%w: cannot merge tag %q into itself", domain.ErrInvalidInput, fromTag.Name)
		}

		mergeByFromID[fromTag.ID] = intoTag.ID
		compiledMerges = append(compiledMerges, compiledTagMerge{
			FromTag:    fromTag,
			IntoID:     intoTag.ID,
			IntoName:   intoTag.Name,
			AddAsAlias: ym.AddAsAlias,
		})

		// Merge aliases onto target tag without colliding with any other surviving tag.
		var candidates []string
		candidates = append(candidates, fromTag.Aliases...)
		if ym.AddAsAlias {
			candidates = append(candidates, fromTag.Name)
		}
		for _, raw := range candidates {
			a := strings.TrimSpace(raw)
			if a == "" || utf8.RuneCountInString(a) > 128 {
				continue
			}
			norm := strings.ToLower(a)
			if norm == strings.ToLower(intoTag.Name) {
				continue
			}
			if owner, taken := targetNameOwner[norm]; taken && owner != intoTag.ID {
				continue
			}
			if owner, taken := claimedAliasOwner[norm]; taken && owner != intoTag.ID {
				continue
			}
			if _, already := claimedAliasOwner[norm]; !already {
				claimedAliasOwner[norm] = intoTag.ID
				intoTag.Aliases = append(intoTag.Aliases, a)
			}
		}
	}

	// Order target tags topologically: roots before children.
	targetTags := make([]domain.Tag, 0, len(pendingTags))
	targetTagByID := make(map[string]domain.Tag, len(pendingTags))
	for _, pt := range pendingTags {
		if pt.tag.ParentID == nil {
			targetTags = append(targetTags, pt.tag)
			targetTagByID[pt.tag.ID] = pt.tag
		}
	}
	for _, pt := range pendingTags {
		if pt.tag.ParentID != nil {
			targetTags = append(targetTags, pt.tag)
			targetTagByID[pt.tag.ID] = pt.tag
		}
	}

	// 3. Validate Items and compute final assignments.
	activeByID := make(map[string]domain.StructureItemSummary, len(live.ActiveItems))
	for _, it := range live.ActiveItems {
		activeByID[it.ID] = it
	}
	allByID := make(map[string]domain.ItemAssignmentRow, len(live.AllItems))
	for _, row := range live.AllItems {
		allByID[row.ID] = row
	}

	warnings := make([]domain.PlanWarning, 0)
	docItemIDs := make([]string, 0, len(doc.Items))
	for itemID := range doc.Items {
		docItemIDs = append(docItemIDs, itemID)
	}
	slices.Sort(docItemIDs)
	for _, itemID := range docItemIDs {
		patch := doc.Items[itemID]
		if patch.Tags.Set && (len(patch.AddTags) > 0 || len(patch.RemoveTags) > 0) {
			return compiledStructurePlan{}, fmt.Errorf("%w: item %s cannot combine 'tags' with 'add_tags' or 'remove_tags'", domain.ErrInvalidInput, itemID)
		}
		if _, ok := activeByID[itemID]; !ok {
			if !opts.ReconcileMidFlight {
				return compiledStructurePlan{}, fmt.Errorf("%w: item %q does not exist or is in trash", domain.ErrInvalidInput, itemID)
			}
			if row, existed := allByID[itemID]; existed && row.IsTrashed {
				warnings = append(warnings, domain.PlanWarning{
					Code:      domain.PlanWarningItemTrashedSkipped,
					Message:   fmt.Sprintf("Item %q (%s) was moved to Trash after plan creation and was skipped", row.Title, itemID),
					ItemID:    itemID,
					ItemTitle: row.Title,
				})
			} else {
				warnings = append(warnings, domain.PlanWarning{
					Code:    domain.PlanWarningItemMissingSkipped,
					Message: fmt.Sprintf("Item %s was deleted after plan creation and was skipped", itemID),
					ItemID:  itemID,
				})
			}
		}
	}

	var baselineSet map[string]struct{}
	if opts.BaselineItemIDs != nil {
		baselineSet = make(map[string]struct{}, len(*opts.BaselineItemIDs))
		for _, id := range *opts.BaselineItemIDs {
			baselineSet[id] = struct{}{}
		}
	}
	isPostPlanItem := func(it domain.StructureItemSummary) bool {
		if baselineSet != nil {
			_, existedAtPropose := baselineSet[it.ID]
			return !existedAtPropose
		}
		if !opts.PlanCreatedAt.IsZero() {
			return it.CreatedAt.After(opts.PlanCreatedAt)
		}
		return false
	}

	liveFolderDisplayName := func(fid string) string {
		if f, ok := liveFoldersByID[fid]; ok && strings.TrimSpace(f.Name) != "" {
			return f.Name
		}
		return fid
	}

	resolveTargetTag := func(ref string) (string, bool) {
		trimmed := strings.TrimSpace(ref)
		if trimmed == "" {
			return "", false
		}
		if idx, ok := targetTagByRef[strings.ToLower(trimmed)]; ok {
			return pendingTags[idx].concreteID, true
		}
		return "", false
	}

	beforeItemFolder := make(map[string]*string, len(live.ActiveItems))
	afterItemFolder := make(map[string]*string, len(live.ActiveItems))
	beforeItemTags := make(map[string][]string, len(live.ActiveItems))
	afterItemTags := make(map[string][]string, len(live.ActiveItems))

	folderUpdates := make([]domain.ItemFolderUpdate, 0)
	tagUpdates := make([]domain.ItemTagsUpdate, 0)
	orphanedByDeletedFolder := make(map[string]int)

	for _, it := range live.ActiveItems {
		beforeItemFolder[it.ID] = it.FolderID
		curTags := sortedUniqueStrings(live.ItemTags[it.ID])
		beforeItemTags[it.ID] = curTags

		patch, listed := doc.Items[it.ID]
		postPlan := opts.ReconcileMidFlight && isPostPlanItem(it)

		// Target folder resolution.
		var targetFolder *string
		if listed && patch.Folder.Set {
			if patch.Folder.Value != nil && strings.TrimSpace(*patch.Folder.Value) != "" {
				ref := strings.TrimSpace(*patch.Folder.Value)
				cid, ok := folderSymbolToID[ref]
				if !ok {
					return compiledStructurePlan{}, fmt.Errorf("%w: item %s references unknown or deleted folder %q", domain.ErrInvalidInput, it.ID, ref)
				}
				targetFolder = &cid
			}
		} else if itemMode == "full" {
			if postPlan && it.FolderID != nil {
				if _, survives := targetFolderByID[*it.FolderID]; survives {
					// Preserve newly added/restored post-plan items in their surviving folder under item_mode: full.
					targetFolder = cloneStringPtr(it.FolderID)
					folderName := liveFolderDisplayName(*it.FolderID)
					warnings = append(warnings, domain.PlanWarning{
						Code:       domain.PlanWarningPostPlanItemPreserved,
						Message:    fmt.Sprintf("Post-plan item %q (%s) in surviving folder %q was preserved (not reset to Inbox under item_mode: full)", it.Title, it.ID, folderName),
						ItemID:     it.ID,
						ItemTitle:  it.Title,
						FolderID:   *it.FolderID,
						FolderName: folderName,
					})
				} else {
					targetFolder = nil
					folderName := liveFolderDisplayName(*it.FolderID)
					warnings = append(warnings, domain.PlanWarning{
						Code:       domain.PlanWarningItemMovedToInboxDeletedDir,
						Message:    fmt.Sprintf("Item %q (%s) was in deleted folder %q; moved to Inbox", it.Title, it.ID, folderName),
						ItemID:     it.ID,
						ItemTitle:  it.Title,
						FolderID:   *it.FolderID,
						FolderName: folderName,
					})
				}
			} else {
				targetFolder = nil
			}
		} else {
			targetFolder = cloneStringPtr(it.FolderID)
		}

		// Intercept deletion of non-empty folders if active items would be left orphaned.
		if targetFolder != nil {
			if _, survives := targetFolderByID[*targetFolder]; !survives {
				if opts.ReconcileMidFlight {
					deletedFID := *targetFolder
					targetFolder = nil
					folderName := liveFolderDisplayName(deletedFID)
					warnings = append(warnings, domain.PlanWarning{
						Code:       domain.PlanWarningItemMovedToInboxDeletedDir,
						Message:    fmt.Sprintf("Item %q (%s) was in deleted folder %q; moved to Inbox", it.Title, it.ID, folderName),
						ItemID:     it.ID,
						ItemTitle:  it.Title,
						FolderID:   deletedFID,
						FolderName: folderName,
					})
				} else {
					orphanedByDeletedFolder[*targetFolder]++
				}
			}
		}
		afterItemFolder[it.ID] = targetFolder

		if !equalStringPtr(it.FolderID, targetFolder) {
			folderUpdates = append(folderUpdates, domain.ItemFolderUpdate{
				ItemID:   it.ID,
				FolderID: targetFolder,
			})
		}

		// Compute post-merge/post-delete tag baseline for this item.
		postMergeSet := make(map[string]struct{}, len(curTags))
		for _, oldTagID := range curTags {
			if intoID, merged := mergeByFromID[oldTagID]; merged {
				postMergeSet[intoID] = struct{}{}
			} else if _, survives := targetTagByID[oldTagID]; survives {
				postMergeSet[oldTagID] = struct{}{}
			}
		}
		postMergeList := mapKeysSorted(postMergeSet)

		// Apply item-level tag patch.
		finalSet := make(map[string]struct{}, len(postMergeSet))
		for id := range postMergeSet {
			finalSet[id] = struct{}{}
		}
		if listed {
			if patch.Tags.Set {
				clear(finalSet)
				for _, ref := range patch.Tags.Values {
					tid, ok := resolveTargetTag(ref)
					if !ok {
						return compiledStructurePlan{}, fmt.Errorf("%w: item %s references unknown or deleted tag %q", domain.ErrInvalidInput, it.ID, ref)
					}
					finalSet[tid] = struct{}{}
				}
			} else {
				for _, ref := range patch.AddTags {
					tid, ok := resolveTargetTag(ref)
					if !ok {
						return compiledStructurePlan{}, fmt.Errorf("%w: item %s add_tags references unknown or deleted tag %q", domain.ErrInvalidInput, it.ID, ref)
					}
					finalSet[tid] = struct{}{}
				}
				for _, ref := range patch.RemoveTags {
					if tid, ok := resolveTargetTag(ref); ok {
						delete(finalSet, tid)
						continue
					}
					// Allow removing a tag by its pre-plan ID or name even if it was renamed/merged/deleted.
					trimmed := strings.TrimSpace(ref)
					if oldTag, ok := liveTagsByID[trimmed]; ok {
						if intoID, merged := mergeByFromID[oldTag.ID]; merged {
							delete(finalSet, intoID)
						} else {
							delete(finalSet, oldTag.ID)
						}
						continue
					}
					if oldTag, ok := liveTagsByLowerName[strings.ToLower(trimmed)]; ok {
						if intoID, merged := mergeByFromID[oldTag.ID]; merged {
							delete(finalSet, intoID)
						} else {
							delete(finalSet, oldTag.ID)
						}
						continue
					}
					return compiledStructurePlan{}, fmt.Errorf("%w: item %s remove_tags references unknown tag %q", domain.ErrInvalidInput, it.ID, ref)
				}
			}
		}

		finalList := mapKeysSorted(finalSet)
		afterItemTags[it.ID] = finalList

		if !slices.Equal(postMergeList, finalList) {
			tagUpdates = append(tagUpdates, domain.ItemTagsUpdate{
				ItemID: it.ID,
				TagIDs: finalList,
			})
		}
	}

	if len(orphanedByDeletedFolder) > 0 {
		parts := make([]string, 0, len(orphanedByDeletedFolder))
		deletedIDs := make([]string, 0, len(orphanedByDeletedFolder))
		for fid := range orphanedByDeletedFolder {
			deletedIDs = append(deletedIDs, fid)
		}
		slices.Sort(deletedIDs)
		for _, fid := range deletedIDs {
			name := fid
			if f, ok := liveFoldersByID[fid]; ok {
				name = fmt.Sprintf("%q (%s)", f.Name, fid)
			}
			parts = append(parts, fmt.Sprintf("%s has %d active item(s)", name, orphanedByDeletedFolder[fid]))
		}
		return compiledStructurePlan{}, fmt.Errorf(
			"%w: cannot delete non-empty folder(s) without reassigning their items in 'items' (move to another folder or set folder: null for Inbox): %s",
			domain.ErrInvalidInput, strings.Join(parts, "; "),
		)
	}

	// Determine all items requiring search index re-sync (any item whose tags changed OR whose surviving tag text changed).
	textChangedTagIDs := make(map[string]struct{})
	for _, nt := range targetTags {
		old, existed := liveTagsByID[nt.ID]
		if !existed || old.Name != nt.Name || !slices.Equal(old.Aliases, nt.Aliases) {
			textChangedTagIDs[nt.ID] = struct{}{}
		}
	}
	searchSyncSet := make(map[string]struct{})
	for _, it := range live.ActiveItems {
		if !slices.Equal(beforeItemTags[it.ID], afterItemTags[it.ID]) {
			searchSyncSet[it.ID] = struct{}{}
			continue
		}
		for _, tid := range afterItemTags[it.ID] {
			if _, changed := textChangedTagIDs[tid]; changed {
				searchSyncSet[it.ID] = struct{}{}
				break
			}
		}
	}
	// Also sync any trashed item whose tags were affected by tag merges/deletions/renames.
	for _, row := range live.AllItems {
		if !row.IsTrashed {
			continue
		}
		for _, tid := range live.ItemTags[row.ID] {
			if _, merged := mergeByFromID[tid]; merged {
				searchSyncSet[row.ID] = struct{}{}
				break
			}
			if _, survives := targetTagByID[tid]; !survives {
				searchSyncSet[row.ID] = struct{}{}
				break
			}
			if _, changed := textChangedTagIDs[tid]; changed {
				searchSyncSet[row.ID] = struct{}{}
				break
			}
		}
	}

	diff := computeStructureDiff(
		strings.TrimSpace(doc.Intent),
		itemMode,
		live.Folders,
		targetFolders,
		live.Tags,
		targetTags,
		compiledMerges,
		live.ActiveItems,
		beforeItemFolder,
		afterItemFolder,
		beforeItemTags,
		afterItemTags,
	)
	if len(warnings) > 0 {
		diff.Warnings = warnings
	}

	return compiledStructurePlan{
		Intent:        strings.TrimSpace(doc.Intent),
		ItemMode:      itemMode,
		BaseVersion:   *doc.BaseVersion,
		TargetFolders: targetFolders,
		TargetTags:    targetTags,
		TagMerges:     compiledMerges,
		FolderUpdates: folderUpdates,
		TagUpdates:    tagUpdates,
		SearchSyncIDs: mapKeysSorted(searchSyncSet),
		Diff:          diff,
	}, nil
}

// ---------- Unified Diff Engine (shared by PendingPlan & SnapshotDiff) ----------

func computeStructureDiff(
	intent string,
	itemMode string,
	beforeFolders []domain.Folder,
	afterFolders []domain.Folder,
	beforeTags []domain.Tag,
	afterTags []domain.Tag,
	merges []compiledTagMerge,
	activeItems []domain.StructureItemSummary,
	beforeItemFolder map[string]*string,
	afterItemFolder map[string]*string,
	beforeItemTags map[string][]string,
	afterItemTags map[string][]string,
) domain.PlanDiff {
	beforeFolderByID := make(map[string]domain.Folder, len(beforeFolders))
	for _, f := range beforeFolders {
		beforeFolderByID[f.ID] = f
	}
	afterFolderByID := make(map[string]domain.Folder, len(afterFolders))
	for _, f := range afterFolders {
		afterFolderByID[f.ID] = f
	}

	beforePaths := buildFolderPaths(beforeFolders)
	afterPaths := buildFolderPaths(afterFolders)

	beforeChangeByFolder := make(map[string]string)
	afterChangeByFolder := make(map[string]string)
	folderChanges := make([]domain.FolderChange, 0)
	var summary domain.PlanDiffSummary

	for _, nf := range afterFolders {
		of, existed := beforeFolderByID[nf.ID]
		if !existed {
			summary.FoldersCreated++
			afterChangeByFolder[nf.ID] = "added"
			folderChanges = append(folderChanges, domain.FolderChange{
				Action:  "created",
				ID:      nf.ID,
				NewPath: afterPaths[nf.ID],
				NewName: nf.Name,
			})
			continue
		}
		nameChanged := of.Name != nf.Name
		parentChanged := !equalStringPtr(of.ParentID, nf.ParentID)
		metaChanged := of.Icon != nf.Icon || of.SortOrder != nf.SortOrder || of.IsPrivate != nf.IsPrivate
		if nameChanged || parentChanged || metaChanged {
			summary.FoldersUpdated++
			action := "updated"
			switch {
			case parentChanged:
				action = "moved"
			case nameChanged:
				action = "renamed"
			}
			beforeChangeByFolder[nf.ID] = action
			afterChangeByFolder[nf.ID] = action
			folderChanges = append(folderChanges, domain.FolderChange{
				Action:  action,
				ID:      nf.ID,
				OldPath: beforePaths[nf.ID],
				NewPath: afterPaths[nf.ID],
				OldName: of.Name,
				NewName: nf.Name,
			})
		}
	}
	for _, of := range beforeFolders {
		if _, exists := afterFolderByID[of.ID]; !exists {
			summary.FoldersDeleted++
			beforeChangeByFolder[of.ID] = "removed"
			folderChanges = append(folderChanges, domain.FolderChange{
				Action:  "deleted",
				ID:      of.ID,
				OldPath: beforePaths[of.ID],
				OldName: of.Name,
			})
		}
	}

	// Count active items per folder before & after.
	beforeFolderCounts := make(map[string]int)
	afterFolderCounts := make(map[string]int)
	beforeTagItemCounts := make(map[string]int)
	for _, it := range activeItems {
		if fid := beforeItemFolder[it.ID]; fid != nil {
			beforeFolderCounts[*fid]++
		}
		if fid := afterItemFolder[it.ID]; fid != nil {
			afterFolderCounts[*fid]++
		}
		for _, tid := range beforeItemTags[it.ID] {
			beforeTagItemCounts[tid]++
		}
	}

	beforeTree := buildDiffFolderTree(beforeFolders, beforeFolderCounts, beforeChangeByFolder)
	afterTree := buildDiffFolderTree(afterFolders, afterFolderCounts, afterChangeByFolder)

	// Tag diff.
	beforeTagByID := make(map[string]domain.Tag, len(beforeTags))
	for _, t := range beforeTags {
		beforeTagByID[t.ID] = t
	}
	afterTagByID := make(map[string]domain.Tag, len(afterTags))
	for _, t := range afterTags {
		afterTagByID[t.ID] = t
	}
	mergedFromSet := make(map[string]struct{}, len(merges))
	tagChanges := make([]domain.TagChange, 0)

	for _, m := range merges {
		mergedFromSet[m.FromTag.ID] = struct{}{}
		summary.TagsMerged++
		tagChanges = append(tagChanges, domain.TagChange{
			Action:        "merged",
			ID:            m.FromTag.ID,
			Name:          m.FromTag.Name,
			IntoID:        m.IntoID,
			IntoName:      m.IntoName,
			AddAsAlias:    m.AddAsAlias,
			AffectedItems: beforeTagItemCounts[m.FromTag.ID],
		})
	}

	for _, nt := range afterTags {
		ot, existed := beforeTagByID[nt.ID]
		if !existed {
			summary.TagsCreated++
			tagChanges = append(tagChanges, domain.TagChange{
				Action:    "created",
				ID:        nt.ID,
				Name:      nt.Name,
				NewStatus: string(nt.Status),
			})
			continue
		}
		details := diffTagFields(ot, nt)
		if len(details) == 0 {
			continue
		}
		action := "updated"
		if ot.Status == domain.TagStatusDraft && nt.Status == domain.TagStatusFormal {
			action = "promoted"
			summary.TagsPromoted++
		} else {
			summary.TagsUpdated++
		}
		tagChanges = append(tagChanges, domain.TagChange{
			Action:        action,
			ID:            nt.ID,
			Name:          nt.Name,
			OldName:       ot.Name,
			OldStatus:     string(ot.Status),
			NewStatus:     string(nt.Status),
			AffectedItems: beforeTagItemCounts[nt.ID],
			Details:       details,
		})
	}
	for _, ot := range beforeTags {
		if _, kept := afterTagByID[ot.ID]; kept {
			continue
		}
		if _, merged := mergedFromSet[ot.ID]; merged {
			continue
		}
		summary.TagsDeleted++
		tagChanges = append(tagChanges, domain.TagChange{
			Action:        "deleted",
			ID:            ot.ID,
			Name:          ot.Name,
			OldStatus:     string(ot.Status),
			AffectedItems: beforeTagItemCounts[ot.ID],
		})
	}

	// Item moves (grouped by fromFolder -> toFolder) and item retag samples.
	type moveKey struct {
		from string
		to   string
	}
	moveGroupsMap := make(map[moveKey]*domain.ItemMoveGroup)
	retagSamples := make([]domain.ItemRetagSample, 0)

	for _, it := range activeItems {
		bf := beforeItemFolder[it.ID]
		af := afterItemFolder[it.ID]
		moved := !equalStringPtr(bf, af)
		if moved {
			summary.ItemsMoved++
			k := moveKey{from: derefString(bf), to: derefString(af)}
			grp, ok := moveGroupsMap[k]
			if !ok {
				grp = &domain.ItemMoveGroup{
					FromFolderID:   cloneStringPtr(bf),
					FromFolderPath: folderPathOrInbox(bf, beforePaths),
					ToFolderID:     cloneStringPtr(af),
					ToFolderPath:   folderPathOrInbox(af, afterPaths),
					Samples:        make([]domain.ItemMoveSample, 0, maxMoveSamplesPerGroup),
				}
				moveGroupsMap[k] = grp
			}
			grp.Count++
			if len(grp.Samples) < maxMoveSamplesPerGroup {
				grp.Samples = append(grp.Samples, domain.ItemMoveSample{
					ItemID:   it.ID,
					Title:    it.Title,
					Platform: it.Platform,
					Kind:     it.Kind,
				})
			}
		}

		bt := beforeItemTags[it.ID]
		at := afterItemTags[it.ID]
		retagged := !slices.Equal(bt, at)
		if retagged {
			summary.ItemsRetagged++
			if len(retagSamples) < maxRetagSamplesInDiff {
				added, removed := diffTagSetsToNames(bt, at, beforeTagByID, afterTagByID)
				retagSamples = append(retagSamples, domain.ItemRetagSample{
					ItemID:      it.ID,
					Title:       it.Title,
					AddedTags:   added,
					RemovedTags: removed,
				})
			}
		}
		if moved || retagged {
			summary.TotalItemOps++
		}
	}

	itemMoves := make([]domain.ItemMoveGroup, 0, len(moveGroupsMap))
	for _, grp := range moveGroupsMap {
		itemMoves = append(itemMoves, *grp)
	}
	slices.SortFunc(itemMoves, func(a, b domain.ItemMoveGroup) int {
		if a.Count != b.Count {
			if a.Count > b.Count {
				return -1
			}
			return 1
		}
		if c := strings.Compare(a.FromFolderPath, b.FromFolderPath); c != 0 {
			return c
		}
		return strings.Compare(a.ToFolderPath, b.ToFolderPath)
	})

	return domain.PlanDiff{
		Intent:           intent,
		ItemMode:         itemMode,
		Summary:          summary,
		BeforeTree:       beforeTree,
		AfterTree:        afterTree,
		FolderChanges:    folderChanges,
		TagChanges:       tagChanges,
		ItemMoves:        itemMoves,
		ItemRetagSamples: retagSamples,
	}
}

func diffTagFields(oldTag, newTag domain.Tag) []string {
	details := make([]string, 0, 5)
	if oldTag.Name != newTag.Name {
		details = append(details, fmt.Sprintf("name: %s -> %s", oldTag.Name, newTag.Name))
	}
	if oldTag.Status != newTag.Status {
		details = append(details, fmt.Sprintf("status: %s -> %s", oldTag.Status, newTag.Status))
	}
	if !equalStringPtr(oldTag.ParentID, newTag.ParentID) {
		details = append(details, "parent_id changed")
	}
	if !slices.Equal(oldTag.Aliases, newTag.Aliases) {
		details = append(details, "aliases updated")
	}
	if oldTag.Description != newTag.Description {
		details = append(details, "description updated")
	}
	return details
}

func diffTagSetsToNames(beforeIDs, afterIDs []string, beforeTags, afterTags map[string]domain.Tag) (added, removed []string) {
	beforeSet := make(map[string]struct{}, len(beforeIDs))
	for _, id := range beforeIDs {
		beforeSet[id] = struct{}{}
	}
	afterSet := make(map[string]struct{}, len(afterIDs))
	for _, id := range afterIDs {
		afterSet[id] = struct{}{}
	}
	for _, id := range afterIDs {
		if _, existed := beforeSet[id]; !existed {
			if t, ok := afterTags[id]; ok {
				added = append(added, t.Name)
			} else {
				added = append(added, id)
			}
		}
	}
	for _, id := range beforeIDs {
		if _, kept := afterSet[id]; !kept {
			if t, ok := beforeTags[id]; ok {
				removed = append(removed, t.Name)
			} else {
				removed = append(removed, id)
			}
		}
	}
	slices.Sort(added)
	slices.Sort(removed)
	return added, removed
}

func buildFolderPaths(folders []domain.Folder) map[string]string {
	byID := make(map[string]domain.Folder, len(folders))
	for _, f := range folders {
		byID[f.ID] = f
	}
	paths := make(map[string]string, len(folders))
	var resolve func(id string, depth int) string
	resolve = func(id string, depth int) string {
		if p, ok := paths[id]; ok {
			return p
		}
		if depth > 64 {
			return id
		}
		f, ok := byID[id]
		if !ok {
			return id
		}
		if f.ParentID == nil || *f.ParentID == "" {
			paths[id] = f.Name
			return f.Name
		}
		parentPath := resolve(*f.ParentID, depth+1)
		full := parentPath + "/" + f.Name
		paths[id] = full
		return full
	}
	for _, f := range folders {
		resolve(f.ID, 0)
	}
	return paths
}

func buildDiffFolderTree(folders []domain.Folder, itemCounts map[string]int, changes map[string]string) []domain.DiffFolderNode {
	childrenByParent := make(map[string][]domain.Folder, len(folders))
	for _, f := range folders {
		parentKey := ""
		if f.ParentID != nil {
			parentKey = *f.ParentID
		}
		childrenByParent[parentKey] = append(childrenByParent[parentKey], f)
	}
	var walk func(parentKey string) []domain.DiffFolderNode
	walk = func(parentKey string) []domain.DiffFolderNode {
		kids := childrenByParent[parentKey]
		nodes := make([]domain.DiffFolderNode, 0, len(kids))
		for _, f := range kids {
			nodes = append(nodes, domain.DiffFolderNode{
				ID:        f.ID,
				Name:      f.Name,
				Icon:      f.Icon,
				IsPrivate: f.IsPrivate,
				ItemCount: itemCounts[f.ID],
				Change:    changes[f.ID],
				Children:  walk(f.ID),
			})
		}
		return nodes
	}
	return walk("")
}

func folderPathOrInbox(folderID *string, paths map[string]string) string {
	if folderID == nil || *folderID == "" {
		return inboxDisplayPath
	}
	if p, ok := paths[*folderID]; ok {
		return p
	}
	return *folderID
}

// ---------- Snapshot Serialization ----------

func buildSnapshotFromState(
	live domain.StructureState,
	trigger domain.SnapshotTrigger,
	label string,
	planID *string,
	now time.Time,
) (domain.StructureSnapshot, error) {
	folders := make([]domain.SnapshotFolder, 0, len(live.Folders))
	for _, f := range live.Folders {
		folders = append(folders, domain.SnapshotFolder{
			ID:        f.ID,
			ParentID:  cloneStringPtr(f.ParentID),
			Name:      f.Name,
			Icon:      f.Icon,
			SortOrder: f.SortOrder,
			IsPrivate: f.IsPrivate,
			CreatedAt: f.CreatedAt,
			UpdatedAt: f.UpdatedAt,
		})
	}

	var formalCount, draftCount int
	tags := make([]domain.SnapshotTag, 0, len(live.Tags))
	for _, t := range live.Tags {
		if t.Status == domain.TagStatusFormal {
			formalCount++
		} else {
			draftCount++
		}
		tags = append(tags, domain.SnapshotTag{
			ID:          t.ID,
			ParentID:    cloneStringPtr(t.ParentID),
			Name:        t.Name,
			Aliases:     slices.Clone(t.Aliases),
			Status:      t.Status,
			Description: t.Description,
			CreatedAt:   t.CreatedAt,
			UpdatedAt:   t.UpdatedAt,
		})
	}

	items := make([]domain.SnapshotItemAssignment, 0, len(live.AllItems))
	var activeCount, inboxCount int
	for _, row := range live.AllItems {
		if !row.IsTrashed {
			activeCount++
			if row.FolderID == nil {
				inboxCount++
			}
		}
		items = append(items, domain.SnapshotItemAssignment{
			ItemID:   row.ID,
			FolderID: cloneStringPtr(row.FolderID),
			TagIDs:   sortedUniqueStrings(live.ItemTags[row.ID]),
		})
	}

	payload := domain.SnapshotPayload{
		SchemaVersion: domain.StructureSchemaVersion,
		Folders:       folders,
		Tags:          tags,
		Items:         items,
		SmartLists:    slices.Clone(live.SmartLists),
	}
	gz, err := encodeSnapshotPayload(payload)
	if err != nil {
		return domain.StructureSnapshot{}, err
	}

	return domain.StructureSnapshot{
		ID:               domain.NewID("snp"),
		Label:            label,
		Trigger:          trigger,
		PlanID:           cloneStringPtr(planID),
		StructureVersion: live.StructureVersion,
		GuideMarkdown:    live.GuideMarkdown,
		PayloadGzip:      gz,
		Stats: domain.SnapshotStats{
			FolderCount:    len(folders),
			TagCount:       len(tags),
			FormalTagCount: formalCount,
			DraftTagCount:  draftCount,
			ItemCount:      activeCount,
			InboxItemCount: inboxCount,
			SmartListCount: len(live.SmartLists),
		},
		CreatedAt: now,
	}, nil
}

func encodeSnapshotPayload(payload domain.SnapshotPayload) ([]byte, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("marshal snapshot payload: %w", err)
	}
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	if _, err := gw.Write(raw); err != nil {
		_ = gw.Close()
		return nil, fmt.Errorf("gzip snapshot payload: %w", err)
	}
	if err := gw.Close(); err != nil {
		return nil, fmt.Errorf("close gzip snapshot payload: %w", err)
	}
	return buf.Bytes(), nil
}

func decodeSnapshotPayload(gz []byte) (domain.SnapshotPayload, error) {
	gr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return domain.SnapshotPayload{}, fmt.Errorf("open gzip snapshot payload: %w", err)
	}
	defer func() { _ = gr.Close() }()

	limited := io.LimitReader(gr, maxSnapshotDecompressBytes+1)
	raw, err := io.ReadAll(limited)
	if err != nil {
		return domain.SnapshotPayload{}, fmt.Errorf("decompress snapshot payload: %w", err)
	}
	if len(raw) > maxSnapshotDecompressBytes {
		return domain.SnapshotPayload{}, fmt.Errorf("%w: snapshot payload exceeds maximum size", domain.ErrInvalidInput)
	}
	var payload domain.SnapshotPayload
	if err := json.Unmarshal(raw, &payload); err != nil {
		return domain.SnapshotPayload{}, fmt.Errorf("unmarshal snapshot payload: %w", err)
	}
	return payload, nil
}

func snapshotFoldersToDomain(src []domain.SnapshotFolder) []domain.Folder {
	// Order topologically (parents before children) for safe SQLite insertion under FK constraints.
	byID := make(map[string]domain.SnapshotFolder, len(src))
	children := make(map[string][]domain.SnapshotFolder, len(src))
	for _, f := range src {
		byID[f.ID] = f
	}
	for _, f := range src {
		pk := ""
		if f.ParentID != nil {
			if _, ok := byID[*f.ParentID]; ok {
				pk = *f.ParentID
			}
		}
		children[pk] = append(children[pk], f)
	}

	out := make([]domain.Folder, 0, len(src))
	visited := make(map[string]struct{}, len(src))
	var walk func(pk string)
	walk = func(pk string) {
		for _, f := range children[pk] {
			if _, seen := visited[f.ID]; seen {
				continue
			}
			visited[f.ID] = struct{}{}
			out = append(out, domain.Folder{
				ID:        f.ID,
				ParentID:  cloneStringPtr(f.ParentID),
				Name:      f.Name,
				Icon:      f.Icon,
				SortOrder: f.SortOrder,
				IsPrivate: f.IsPrivate,
				CreatedAt: f.CreatedAt,
				UpdatedAt: f.UpdatedAt,
			})
			walk(f.ID)
		}
	}
	walk("")
	return out
}

func snapshotTagsToDomain(src []domain.SnapshotTag) []domain.Tag {
	// Track all claimed names and explicit aliases so legacy name_zh values fold safely without collisions.
	claimed := make(map[string]struct{}, len(src)*2)
	normalized := make([]domain.Tag, 0, len(src))
	legacyZHByIdx := make([]string, len(src))

	for i, st := range src {
		name := strings.TrimSpace(st.Name)
		aliases := normalizeAliases(st.Aliases, name)
		normalized = append(normalized, domain.Tag{
			ID:          st.ID,
			ParentID:    cloneStringPtr(st.ParentID),
			Name:        name,
			Aliases:     aliases,
			Status:      st.Status,
			Description: st.Description,
			CreatedAt:   st.CreatedAt,
			UpdatedAt:   st.UpdatedAt,
		})
		if name != "" {
			claimed[strings.ToLower(name)] = struct{}{}
		}
		for _, a := range aliases {
			claimed[strings.ToLower(a)] = struct{}{}
		}
		legacyZHByIdx[i] = strings.TrimSpace(st.LegacyNameZH)
	}

	// Fold distinct, non-colliding legacy name_zh values (formal tags first, then oldest first).
	order := make([]int, len(normalized))
	for i := range order {
		order[i] = i
	}
	slices.SortFunc(order, func(a, b int) int {
		ta, tb := normalized[a], normalized[b]
		if ta.Status != tb.Status {
			if ta.Status == domain.TagStatusFormal {
				return -1
			}
			return 1
		}
		if !ta.CreatedAt.Equal(tb.CreatedAt) {
			if ta.CreatedAt.Before(tb.CreatedAt) {
				return -1
			}
			return 1
		}
		return strings.Compare(ta.ID, tb.ID)
	})
	for _, idx := range order {
		zh := legacyZHByIdx[idx]
		if zh == "" || utf8.RuneCountInString(zh) > 128 {
			continue
		}
		zhNorm := strings.ToLower(zh)
		if _, taken := claimed[zhNorm]; taken {
			continue
		}
		claimed[zhNorm] = struct{}{}
		normalized[idx].Aliases = append(normalized[idx].Aliases, zh)
	}

	// Order roots before children for safe FK restoration.
	out := make([]domain.Tag, 0, len(normalized))
	for _, t := range normalized {
		if t.ParentID == nil {
			out = append(out, t)
		}
	}
	for _, t := range normalized {
		if t.ParentID != nil {
			out = append(out, t)
		}
	}
	return out
}

// ---------- Small pure helpers ----------

func cloneStringPtr(p *string) *string {
	if p == nil {
		return nil
	}
	v := *p
	return &v
}

func equalStringPtr(a, b *string) bool {
	if a == nil && b == nil {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	return *a == *b
}

func derefString(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}

func sortedUniqueStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	out := slices.Clone(in)
	slices.Sort(out)
	return slices.Compact(out)
}

func mapKeysSorted(m map[string]struct{}) []string {
	if len(m) == 0 {
		return nil
	}
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
