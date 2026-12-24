import { useEffect, useMemo, useState, type FormEvent } from "react";
import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  AlertTriangle,
  Code2,
  FolderTree,
  LayoutGrid,
  List,
  Plus,
  SlidersHorizontal,
  Sparkles,
  Table2,
  Trash2,
  X,
} from "lucide-react";
import { api, extractErrorDetail } from "../api/client";
import {
  kindLabel,
  platformLabel,
  tagPrimaryName,
  type FlatFolderOption,
  type FlatSmartListOption,
} from "../lib/format";
import type {
  SmartListDTO,
  SmartListNodeDTO,
  SmartListSortBy,
  TagDTO,
  TagDisplayMode,
  ViewMode,
} from "../lib/types";

export type SmartListDialogState =
  | {
      mode: "create";
      parentId?: string;
      initialName?: string;
      initialAst?: SmartListNodeDTO;
      initialQueryText?: string;
      initialViewMode?: ViewMode;
    }
  | { mode: "edit"; smartList: SmartListDTO };

type EditorTab = "visual" | "expression";

interface ConditionRule {
  kind: "rule";
  id: string;
  negated: boolean;
  field: string;
  op: string;
  value: string;
  includeSubfolders: boolean;
  includeChildTags: boolean;
}

interface ConditionGroup {
  kind: "group";
  id: string;
  combinator: "and" | "or";
  negated: boolean;
  children: Array<ConditionRule | ConditionGroup>;
}

let uidSeq = 1;
function nextUid(prefix: string): string {
  uidSeq += 1;
  return `${prefix}_${uidSeq}`;
}

interface FieldSpec {
  value: string;
  label: string;
  group: "基础" | "时间" | "元数据";
  ops: Array<{ value: string; label: string }>;
  defaultOp: string;
  defaultValue: string;
}

const FIELD_SPECS: FieldSpec[] = [
  {
    value: "platform",
    label: "平台 (platform)",
    group: "基础",
    ops: [
      { value: "eq", label: "等于" },
      { value: "neq", label: "不等于" },
    ],
    defaultOp: "eq",
    defaultValue: "bilibili",
  },
  {
    value: "kind",
    label: "类型 (kind)",
    group: "基础",
    ops: [
      { value: "eq", label: "等于" },
      { value: "neq", label: "不等于" },
    ],
    defaultOp: "eq",
    defaultValue: "video",
  },
  {
    value: "folder_id",
    label: "文件夹 (folder)",
    group: "基础",
    ops: [
      { value: "eq", label: "位于" },
      { value: "neq", label: "不位于" },
    ],
    defaultOp: "eq",
    defaultValue: "",
  },
  {
    value: "tag_id",
    label: "标签 (tag)",
    group: "基础",
    ops: [
      { value: "eq", label: "包含" },
      { value: "neq", label: "不含" },
    ],
    defaultOp: "eq",
    defaultValue: "",
  },
  {
    value: "tag_status",
    label: "标签状态 (tag_status)",
    group: "基础",
    ops: [
      { value: "eq", label: "包含状态" },
      { value: "neq", label: "不含状态" },
    ],
    defaultOp: "eq",
    defaultValue: "formal",
  },
  {
    value: "has_note",
    label: "包含个人笔记 (has:note)",
    group: "基础",
    ops: [{ value: "eq", label: "为" }],
    defaultOp: "eq",
    defaultValue: "true",
  },
  {
    value: "has_tags",
    label: "已有标签 (has:tags)",
    group: "基础",
    ops: [{ value: "eq", label: "为" }],
    defaultOp: "eq",
    defaultValue: "true",
  },
  {
    value: "inbox",
    label: "在收件箱 (is:inbox)",
    group: "基础",
    ops: [{ value: "eq", label: "为" }],
    defaultOp: "eq",
    defaultValue: "true",
  },
  {
    value: "keyword",
    label: "关键词检索 (q)",
    group: "基础",
    ops: [{ value: "contains", label: "匹配" }],
    defaultOp: "contains",
    defaultValue: "",
  },
  {
    value: "capture_channel",
    label: "收录渠道 (channel)",
    group: "基础",
    ops: [
      { value: "eq", label: "等于" },
      { value: "neq", label: "不等于" },
    ],
    defaultOp: "eq",
    defaultValue: "web",
  },
  {
    value: "created_at",
    label: "收录时间 (created_at)",
    group: "时间",
    ops: [
      { value: "within_days", label: "最近 N 天" },
      { value: "gte", label: "晚于等于" },
      { value: "lte", label: "早于等于" },
    ],
    defaultOp: "within_days",
    defaultValue: "30",
  },
  {
    value: "source_created_at",
    label: "原平台时间 (source_created_at)",
    group: "时间",
    ops: [
      { value: "within_days", label: "最近 N 天" },
      { value: "gte", label: "晚于等于" },
      { value: "lte", label: "早于等于" },
    ],
    defaultOp: "within_days",
    defaultValue: "30",
  },
  {
    value: "updated_at",
    label: "最近编辑时间 (updated_at)",
    group: "时间",
    ops: [
      { value: "within_days", label: "最近 N 天" },
      { value: "gte", label: "晚于等于" },
      { value: "lte", label: "早于等于" },
    ],
    defaultOp: "within_days",
    defaultValue: "14",
  },
  {
    value: "meta.uploader",
    label: "UP主 / 作者 (uploader)",
    group: "元数据",
    ops: [
      { value: "contains", label: "包含" },
      { value: "eq", label: "等于" },
      { value: "neq", label: "不等于" },
    ],
    defaultOp: "contains",
    defaultValue: "",
  },
  {
    value: "meta.lang",
    label: "仓库语言 (lang)",
    group: "元数据",
    ops: [
      { value: "eq", label: "等于" },
      { value: "neq", label: "不等于" },
      { value: "contains", label: "包含" },
    ],
    defaultOp: "eq",
    defaultValue: "Go",
  },
  {
    value: "meta.stars",
    label: "GitHub Stars (stars)",
    group: "元数据",
    ops: [
      { value: "gte", label: "≥" },
      { value: "gt", label: ">" },
      { value: "lte", label: "≤" },
      { value: "lt", label: "<" },
      { value: "eq", label: "=" },
    ],
    defaultOp: "gte",
    defaultValue: "500",
  },
  {
    value: "meta.duration",
    label: "视频时长/秒 (duration)",
    group: "元数据",
    ops: [
      { value: "lt", label: "<" },
      { value: "lte", label: "≤" },
      { value: "gt", label: ">" },
      { value: "gte", label: "≥" },
    ],
    defaultOp: "lt",
    defaultValue: "600",
  },
  {
    value: "meta.archived",
    label: "仓库已归档 (archived)",
    group: "元数据",
    ops: [{ value: "eq", label: "为" }],
    defaultOp: "eq",
    defaultValue: "false",
  },
  {
    value: "meta.is_invalid",
    label: "视频已失效 (is_invalid)",
    group: "元数据",
    ops: [{ value: "eq", label: "为" }],
    defaultOp: "eq",
    defaultValue: "true",
  },
];

const FIELD_MAP = new Map(FIELD_SPECS.map((s) => [s.value, s]));

function makeRule(field = "platform", partial?: Partial<ConditionRule>): ConditionRule {
  const spec = FIELD_MAP.get(field) ?? FIELD_SPECS[0];
  return {
    kind: "rule",
    id: nextUid("r"),
    negated: false,
    field: spec.value,
    op: spec.defaultOp,
    value: spec.defaultValue,
    includeSubfolders: true,
    includeChildTags: true,
    ...partial,
  };
}

function makeEmptyGroup(combinator: "and" | "or" = "and"): ConditionGroup {
  return {
    kind: "group",
    id: nextUid("g"),
    combinator,
    negated: false,
    children: [],
  };
}

function isAstEmpty(node: SmartListNodeDTO | undefined | null): boolean {
  if (!node) return true;
  return (
    (!node.and || node.and.length === 0) &&
    (!node.or || node.or.length === 0) &&
    !node.not &&
    !node.field
  );
}

function astToVisualGroup(ast: SmartListNodeDTO | undefined | null): ConditionGroup {
  if (!ast || isAstEmpty(ast)) {
    return makeEmptyGroup("and");
  }
  if (ast.and && ast.and.length > 0) {
    return {
      kind: "group",
      id: nextUid("g"),
      combinator: "and",
      negated: false,
      children: ast.and.map(astChildToItem),
    };
  }
  if (ast.or && ast.or.length > 0) {
    return {
      kind: "group",
      id: nextUid("g"),
      combinator: "or",
      negated: false,
      children: ast.or.map(astChildToItem),
    };
  }
  return {
    kind: "group",
    id: nextUid("g"),
    combinator: "and",
    negated: false,
    children: [astChildToItem(ast)],
  };
}

function astChildToItem(node: SmartListNodeDTO): ConditionRule | ConditionGroup {
  if (node.not) {
    const inner = astChildToItem(node.not);
    return { ...inner, negated: !inner.negated };
  }
  if (node.and && node.and.length > 0) {
    return {
      kind: "group",
      id: nextUid("g"),
      combinator: "and",
      negated: false,
      children: node.and.map(astChildToItem),
    };
  }
  if (node.or && node.or.length > 0) {
    return {
      kind: "group",
      id: nextUid("g"),
      combinator: "or",
      negated: false,
      children: node.or.map(astChildToItem),
    };
  }
  const field = node.field || "keyword";
  const spec = FIELD_MAP.get(field);
  const op = node.op || spec?.defaultOp || "eq";
  let strVal = "";
  if (typeof node.value === "boolean") {
    strVal = node.value ? "true" : "false";
  } else if (typeof node.value === "number") {
    strVal = String(node.value);
  } else if (typeof node.value === "string") {
    strVal = node.value;
  } else if (Array.isArray(node.value) && node.value.length > 0) {
    strVal = String(node.value[0]);
  }
  return {
    kind: "rule",
    id: nextUid("r"),
    negated: false,
    field,
    op: op === "in" ? "eq" : op,
    value: strVal,
    includeSubfolders: node.include_subfolders !== false,
    includeChildTags: node.include_child_tags !== false,
  };
}

function visualRuleToAst(rule: ConditionRule): SmartListNodeDTO | null {
  const trimmed = rule.value.trim();
  if (!trimmed) return null;

  let value: unknown = trimmed;
  if (
    rule.field === "has_note" ||
    rule.field === "has_tags" ||
    rule.field === "inbox" ||
    rule.field === "meta.archived" ||
    rule.field === "meta.is_invalid"
  ) {
    value = trimmed === "true";
  } else if (
    rule.field === "meta.stars" ||
    rule.field === "meta.duration" ||
    rule.op === "within_days"
  ) {
    const num = Number(trimmed);
    if (!Number.isFinite(num)) return null;
    value = num;
  }

  const pred: SmartListNodeDTO = {
    field: rule.field,
    op: rule.op,
    value,
    ...(rule.field === "folder_id" && !rule.includeSubfolders ? { include_subfolders: false } : {}),
    ...(rule.field === "tag_id" && !rule.includeChildTags ? { include_child_tags: false } : {}),
  };

  if (rule.negated) {
    return { not: pred };
  }
  return pred;
}

function visualGroupToAst(group: ConditionGroup): SmartListNodeDTO {
  const compiled: SmartListNodeDTO[] = [];
  for (const child of group.children) {
    if (child.kind === "rule") {
      const node = visualRuleToAst(child);
      if (node) compiled.push(node);
    } else {
      const sub = visualGroupToAst(child);
      if (!isAstEmpty(sub)) compiled.push(sub);
    }
  }
  let base: SmartListNodeDTO;
  if (compiled.length === 0) {
    return {};
  } else if (compiled.length === 1) {
    base = compiled[0];
  } else if (group.combinator === "or") {
    base = { or: compiled };
  } else {
    base = { and: compiled };
  }
  if (group.negated) {
    return { not: base };
  }
  return base;
}

function inferClientViewMode(ast: SmartListNodeDTO, parentAst?: SmartListNodeDTO): ViewMode {
  const combined: SmartListNodeDTO =
    parentAst && !isAstEmpty(parentAst)
      ? isAstEmpty(ast)
        ? parentAst
        : { and: [parentAst, ast] }
      : ast;

  const findPositiveKind = (n: SmartListNodeDTO): string | null => {
    if (n.field === "kind" && (n.op === "eq" || !n.op) && typeof n.value === "string") {
      return n.value;
    }
    if (n.and) {
      for (const c of n.and) {
        const k = findPositiveKind(c);
        if (k) return k;
      }
    }
    return null;
  };

  const k = findPositiveKind(combined);
  if (k === "video") return "card";
  if (k === "repo") return "table";
  return "list";
}

function collectDescendantSmartListIds(all: SmartListDTO[], rootId: string): Set<string> {
  const out = new Set<string>([rootId]);
  let grew = true;
  while (grew) {
    grew = false;
    for (const sl of all) {
      if (sl.parent_id && out.has(sl.parent_id) && !out.has(sl.id)) {
        out.add(sl.id);
        grew = true;
      }
    }
  }
  return out;
}

export function SmartListDialog({
  dialog,
  allSmartLists,
  smartListOptions,
  folderOptions,
  allTags,
  tagDisplay,
  onClose,
  onSaved,
}: {
  dialog: SmartListDialogState;
  allSmartLists: SmartListDTO[];
  smartListOptions: FlatSmartListOption[];
  folderOptions: FlatFolderOption[];
  allTags: TagDTO[];
  tagDisplay: TagDisplayMode;
  onClose: () => void;
  onSaved?: (saved: SmartListDTO) => void;
}) {
  const qc = useQueryClient();
  const isEdit = dialog.mode === "edit";

  const [name, setName] = useState(
    isEdit ? dialog.smartList.name : (dialog.initialName ?? ""),
  );
  const [parentId, setParentId] = useState(
    isEdit ? (dialog.smartList.parent_id ?? "") : (dialog.parentId ?? ""),
  );
  const [editorTab, setEditorTab] = useState<EditorTab>(
    !isEdit && dialog.initialQueryText && !dialog.initialAst ? "expression" : "visual",
  );
  const [rootGroup, setRootGroup] = useState<ConditionGroup>(() => {
    const initialAst = isEdit ? dialog.smartList.query_ast : dialog.initialAst;
    return astToVisualGroup(initialAst);
  });
  const [exprText, setExprText] = useState(
    isEdit ? dialog.smartList.query_text : (dialog.initialQueryText ?? ""),
  );
  const [viewModeManual, setViewModeManual] = useState<boolean>(
    isEdit || Boolean(!isEdit && dialog.initialViewMode),
  );
  const [viewMode, setViewMode] = useState<ViewMode>(
    isEdit ? dialog.smartList.view_mode : (dialog.initialViewMode ?? "list"),
  );
  const [sortBy, setSortBy] = useState<SmartListSortBy>(
    isEdit ? dialog.smartList.sort_by : "created_at",
  );
  const [sortDir, setSortDir] = useState<"asc" | "desc">(
    isEdit ? dialog.smartList.sort_dir : "desc",
  );
  const [errorMsg, setErrorMsg] = useState("");
  const [parseNotice, setParseNotice] = useState("");

  const visualAst = useMemo(() => visualGroupToAst(rootGroup), [rootGroup]);

  const selectedParent = useMemo(
    () => (parentId ? allSmartLists.find((s) => s.id === parentId) : undefined),
    [allSmartLists, parentId],
  );

  const inferredMode = useMemo(
    () => inferClientViewMode(visualAst, selectedParent?.effective_query_ast),
    [visualAst, selectedParent],
  );

  const effectiveViewMode = viewModeManual ? viewMode : inferredMode;

  const excludedParentIds = useMemo(() => {
    if (!isEdit) return new Set<string>();
    return collectDescendantSmartListIds(allSmartLists, dialog.smartList.id);
  }, [isEdit, allSmartLists, dialog]);

  const availableParents = useMemo(
    () => smartListOptions.filter((opt) => !excludedParentIds.has(opt.id)),
    [smartListOptions, excludedParentIds],
  );

  // Debounced live preview payload.
  const previewPayload = useMemo(() => {
    if (editorTab === "expression") {
      return {
        parent_id: parentId || undefined,
        query_text: exprText.trim(),
        sort_by: sortBy,
        sort_dir: sortDir,
        limit: 4,
      };
    }
    return {
      parent_id: parentId || undefined,
      query_ast: visualAst,
      sort_by: sortBy,
      sort_dir: sortDir,
      limit: 4,
    };
  }, [editorTab, parentId, exprText, visualAst, sortBy, sortDir]);

  const [debouncedPayload, setDebouncedPayload] = useState(previewPayload);
  useEffect(() => {
    const timer = window.setTimeout(() => setDebouncedPayload(previewPayload), 220);
    return () => window.clearTimeout(timer);
  }, [previewPayload]);

  const previewQuery = useQuery({
    queryKey: ["smartlist-preview", debouncedPayload],
    queryFn: async () => {
      const { data, error } = await api.POST("/api/v1/smartlists/preview", {
        body: debouncedPayload,
      });
      if (error || !data) throw error ?? new Error("预览失败");
      return data;
    },
  });

  const syncExprToVisualMutation = useMutation({
    mutationFn: async () => {
      const { data, error } = await api.POST("/api/v1/smartlists/preview", {
        body: {
          parent_id: parentId || undefined,
          query_text: exprText.trim(),
          limit: 4,
        },
      });
      if (error || !data) throw error ?? new Error("表达式解析失败");
      return data;
    },
    onSuccess: (data) => {
      setRootGroup(astToVisualGroup(data.query_ast));
      setExprText(data.query_text);
      setParseNotice("");
      setErrorMsg("");
      setEditorTab("visual");
    },
    onError: (err) => {
      setParseNotice(extractErrorDetail(err, "表达式语法有误"));
    },
  });

  const saveMutation = useMutation({
    mutationFn: async () => {
      const bodyBase = {
        name: name.trim(),
        ...(editorTab === "expression"
          ? { query_text: exprText.trim() }
          : { query_ast: visualAst }),
        ...(viewModeManual ? { view_mode: viewMode } : {}),
        sort_by: sortBy,
        sort_dir: sortDir,
      };

      if (isEdit) {
        const { data, error } = await api.PATCH("/api/v1/smartlists/{id}", {
          params: { path: { id: dialog.smartList.id } },
          body: {
            ...bodyBase,
            parent_id: parentId ? parentId : null,
            view_mode: effectiveViewMode,
          },
        });
        if (error || !data) throw error ?? new Error("更新视图失败");
        return data;
      }

      const { data, error } = await api.POST("/api/v1/smartlists", {
        body: {
          ...bodyBase,
          ...(parentId ? { parent_id: parentId } : {}),
        },
      });
      if (error || !data) throw error ?? new Error("创建视图失败");
      return data;
    },
    onSuccess: (saved) => {
      void qc.invalidateQueries({ queryKey: ["smartlists"] });
      void qc.invalidateQueries({ queryKey: ["smartlist-items"] });
      onSaved?.(saved);
      onClose();
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err, "保存视图失败")),
  });

  const handleSubmit = (e: FormEvent) => {
    e.preventDefault();
    setErrorMsg("");
    if (!name.trim()) {
      setErrorMsg("请填写视图名称");
      return;
    }
    saveMutation.mutate();
  };

  const handleSwitchTab = (next: EditorTab) => {
    setParseNotice("");
    if (next === "expression" && editorTab === "visual") {
      if (previewQuery.data?.query_text !== undefined) {
        setExprText(previewQuery.data.query_text);
      }
      setEditorTab("expression");
    } else if (next === "visual" && editorTab === "expression") {
      if (!exprText.trim()) {
        setRootGroup(makeEmptyGroup("and"));
        setEditorTab("visual");
      } else {
        syncExprToVisualMutation.mutate();
      }
    }
  };

  const applyPreset = (preset: { name: string; rules: ConditionRule[]; sortBy?: SmartListSortBy }) => {
    if (!name.trim()) setName(preset.name);
    setRootGroup({
      kind: "group",
      id: nextUid("g"),
      combinator: "and",
      negated: false,
      children: preset.rules,
    });
    if (preset.sortBy) setSortBy(preset.sortBy);
    setViewModeManual(false);
    setEditorTab("visual");
  };

  const folderIdSet = useMemo(() => new Set(folderOptions.map((f) => f.id)), [folderOptions]);
  const tagIdSet = useMemo(() => new Set(allTags.map((t) => t.id)), [allTags]);

  const updateGroupRecursive = (
    group: ConditionGroup,
    targetId: string,
    updater: (g: ConditionGroup) => ConditionGroup,
  ): ConditionGroup => {
    if (group.id === targetId) return updater(group);
    return {
      ...group,
      children: group.children.map((c) =>
        c.kind === "group" ? updateGroupRecursive(c, targetId, updater) : c,
      ),
    };
  };

  const renderGroup = (group: ConditionGroup, depth: number, onDeleteGroup?: () => void) => {
    return (
      <div
        key={group.id}
        className={`rounded-lg border p-3 ${
          depth === 0
            ? "border-zinc-200 bg-zinc-50/50 dark:border-zinc-800 dark:bg-zinc-950/40"
            : "border-zinc-200/90 bg-white dark:border-zinc-700/80 dark:bg-zinc-900/70"
        }`}
      >
        <div className="mb-2.5 flex flex-wrap items-center justify-between gap-2">
          <div className="flex items-center gap-1.5">
            {depth > 0 && (
              <button
                type="button"
                onClick={() =>
                  setRootGroup((prev) =>
                    updateGroupRecursive(prev, group.id, (g) => ({ ...g, negated: !g.negated })),
                  )
                }
                className={`rounded px-1.5 py-0.5 font-mono text-[10px] transition ${
                  group.negated
                    ? "bg-amber-100 font-semibold text-amber-800 dark:bg-amber-950 dark:text-amber-300"
                    : "border border-zinc-200 text-zinc-500 hover:text-zinc-800 dark:border-zinc-700 dark:text-zinc-400"
                }`}
              >
                {group.negated ? "NOT" : "正向"}
              </button>
            )}
            <div className="inline-flex rounded-md border border-zinc-200 bg-white p-0.5 text-[11px] dark:border-zinc-700 dark:bg-zinc-900">
              <button
                type="button"
                onClick={() =>
                  setRootGroup((prev) =>
                    updateGroupRecursive(prev, group.id, (g) => ({ ...g, combinator: "and" })),
                  )
                }
                className={`rounded px-2 py-0.5 transition ${
                  group.combinator === "and"
                    ? "bg-zinc-900 font-medium text-white dark:bg-zinc-100 dark:text-zinc-900"
                    : "text-zinc-500 hover:text-zinc-800 dark:text-zinc-400"
                }`}
              >
                满足全部 (AND)
              </button>
              <button
                type="button"
                onClick={() =>
                  setRootGroup((prev) =>
                    updateGroupRecursive(prev, group.id, (g) => ({ ...g, combinator: "or" })),
                  )
                }
                className={`rounded px-2 py-0.5 transition ${
                  group.combinator === "or"
                    ? "bg-zinc-900 font-medium text-white dark:bg-zinc-100 dark:text-zinc-900"
                    : "text-zinc-500 hover:text-zinc-800 dark:text-zinc-400"
                }`}
              >
                满足任一 (OR)
              </button>
            </div>
          </div>

          <div className="flex items-center gap-1.5">
            <button
              type="button"
              onClick={() =>
                setRootGroup((prev) =>
                  updateGroupRecursive(prev, group.id, (g) => ({
                    ...g,
                    children: [...g.children, makeRule("platform")],
                  })),
                )
              }
              className="inline-flex items-center gap-1 rounded-md border border-zinc-200 bg-white px-2 py-1 text-[11px] text-zinc-700 transition hover:bg-zinc-100 dark:border-zinc-700 dark:bg-zinc-900 dark:text-zinc-200 dark:hover:bg-zinc-800"
            >
              <Plus className="h-3 w-3" />
              添加条件
            </button>
            {depth < 2 && (
              <button
                type="button"
                onClick={() =>
                  setRootGroup((prev) =>
                    updateGroupRecursive(prev, group.id, (g) => ({
                      ...g,
                      children: [
                        ...g.children,
                        {
                          ...makeEmptyGroup(g.combinator === "and" ? "or" : "and"),
                          children: [makeRule("platform")],
                        },
                      ],
                    })),
                  )
                }
                className="inline-flex items-center gap-1 rounded-md border border-zinc-200 bg-white px-2 py-1 text-[11px] text-zinc-600 transition hover:bg-zinc-100 dark:border-zinc-700 dark:bg-zinc-900 dark:text-zinc-300 dark:hover:bg-zinc-800"
              >
                <FolderTree className="h-3 w-3" />
                子条件组
              </button>
            )}
            {onDeleteGroup && (
              <button
                type="button"
                onClick={onDeleteGroup}
                aria-label="删除条件组"
                className="rounded p-1 text-zinc-400 hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-950/40 dark:hover:text-red-400"
              >
                <Trash2 className="h-3.5 w-3.5" />
              </button>
            )}
          </div>
        </div>

        {group.children.length === 0 ? (
          <p className="py-2 text-center text-[11px] text-zinc-400">
            未添加条件 — 将匹配{selectedParent ? "父视图下的全部" : "库中全部活跃"}条目
          </p>
        ) : (
          <div className="space-y-2">
            {group.children.map((child, idx) => {
              if (child.kind === "group") {
                return renderGroup(child, depth + 1, () => {
                  setRootGroup((prev) =>
                    updateGroupRecursive(prev, group.id, (g) => ({
                      ...g,
                      children: g.children.filter((_, i) => i !== idx),
                    })),
                  );
                });
              }

              const spec = FIELD_MAP.get(child.field) ?? FIELD_SPECS[0];
              const updateRule = (patch: Partial<ConditionRule>) => {
                setRootGroup((prev) =>
                  updateGroupRecursive(prev, group.id, (g) => ({
                    ...g,
                    children: g.children.map((c, i) =>
                      i === idx && c.kind === "rule" ? { ...c, ...patch } : c,
                    ),
                  })),
                );
              };

              const isMissingFolder =
                child.field === "folder_id" && child.value !== "" && !folderIdSet.has(child.value);
              const isMissingTag =
                child.field === "tag_id" && child.value !== "" && !tagIdSet.has(child.value);

              return (
                <div
                  key={child.id}
                  className="flex flex-wrap items-center gap-1.5 rounded-lg border border-zinc-200/80 bg-white p-2 text-xs dark:border-zinc-800 dark:bg-zinc-900"
                >
                  <button
                    type="button"
                    title="切换排除 (NOT)"
                    onClick={() => updateRule({ negated: !child.negated })}
                    className={`rounded px-1.5 py-1 font-mono text-[10px] transition ${
                      child.negated
                        ? "bg-amber-100 font-semibold text-amber-800 dark:bg-amber-950 dark:text-amber-300"
                        : "border border-zinc-200 text-zinc-400 hover:text-zinc-700 dark:border-zinc-700 dark:hover:text-zinc-200"
                    }`}
                  >
                    NOT
                  </button>

                  <select
                    aria-label="条件字段"
                    value={child.field}
                    onChange={(e) => {
                      const nextSpec = FIELD_MAP.get(e.target.value) ?? FIELD_SPECS[0];
                      let defVal = nextSpec.defaultValue;
                      if (nextSpec.value === "folder_id" && folderOptions.length > 0) {
                        defVal = folderOptions[0].id;
                      } else if (nextSpec.value === "tag_id" && allTags.length > 0) {
                        defVal = allTags[0].id;
                      }
                      updateRule({
                        field: nextSpec.value,
                        op: nextSpec.defaultOp,
                        value: defVal,
                      });
                    }}
                    className="rounded-md border border-zinc-200 bg-zinc-50 px-2 py-1 text-xs outline-none dark:border-zinc-700 dark:bg-zinc-950"
                  >
                    {(["基础", "时间", "元数据"] as const).map((grp) => (
                      <optgroup key={grp} label={grp}>
                        {FIELD_SPECS.filter((s) => s.group === grp).map((s) => (
                          <option key={s.value} value={s.value}>
                            {s.label}
                          </option>
                        ))}
                      </optgroup>
                    ))}
                  </select>

                  <select
                    aria-label="操作符"
                    value={child.op}
                    onChange={(e) => updateRule({ op: e.target.value })}
                    className="rounded-md border border-zinc-200 bg-zinc-50 px-2 py-1 text-xs outline-none dark:border-zinc-700 dark:bg-zinc-950"
                  >
                    {spec.ops.map((o) => (
                      <option key={o.value} value={o.value}>
                        {o.label}
                      </option>
                    ))}
                  </select>

                  {/* Context-aware value input */}
                  <div className="flex min-w-36 flex-1 items-center gap-1.5">
                    {child.field === "platform" && (
                      <select
                        aria-label="选择平台"
                        value={child.value}
                        onChange={(e) => updateRule({ value: e.target.value })}
                        className="w-full rounded-md border border-zinc-200 bg-transparent px-2 py-1 text-xs outline-none dark:border-zinc-700 dark:bg-zinc-950"
                      >
                        <option value="bilibili">B 站 (bilibili)</option>
                        <option value="github">GitHub</option>
                        <option value="youtube">YouTube</option>
                        <option value="x">X / Twitter</option>
                        <option value="linuxdo">Linux.DO</option>
                        <option value="nodeseek">NodeSeek</option>
                        <option value="nga">NGA</option>
                        <option value="reddit">Reddit</option>
                        <option value="web">普通网页 (web)</option>
                      </select>
                    )}

                    {child.field === "kind" && (
                      <select
                        aria-label="选择类型"
                        value={child.value}
                        onChange={(e) => updateRule({ value: e.target.value })}
                        className="w-full rounded-md border border-zinc-200 bg-transparent px-2 py-1 text-xs outline-none dark:border-zinc-700 dark:bg-zinc-950"
                      >
                        <option value="video">视频 (video)</option>
                        <option value="repo">仓库 (repo)</option>
                        <option value="account">账号 / UP主 (account)</option>
                        <option value="link">网页 / 帖子 (link)</option>
                      </select>
                    )}

                    {child.field === "folder_id" && (
                      <>
                        <select
                          aria-label="选择文件夹"
                          value={child.value}
                          onChange={(e) => updateRule({ value: e.target.value })}
                          className={`min-w-0 flex-1 rounded-md border bg-transparent px-2 py-1 text-xs outline-none dark:bg-zinc-950 ${
                            isMissingFolder
                              ? "border-amber-400 text-amber-700 dark:border-amber-700 dark:text-amber-300"
                              : "border-zinc-200 dark:border-zinc-700"
                          }`}
                        >
                          <option value="">请选择文件夹…</option>
                          {isMissingFolder && (
                            <option value={child.value}>(已删除文件夹: {child.value})</option>
                          )}
                          {folderOptions.map((f) => (
                            <option key={f.id} value={f.id}>
                              {f.path}
                            </option>
                          ))}
                        </select>
                        <label className="flex shrink-0 items-center gap-1 text-[11px] text-zinc-500">
                          <input
                            type="checkbox"
                            checked={child.includeSubfolders}
                            onChange={(e) => updateRule({ includeSubfolders: e.target.checked })}
                            className="rounded border-zinc-300"
                          />
                          含子树
                        </label>
                      </>
                    )}

                    {child.field === "tag_id" && (
                      <>
                        <select
                          aria-label="选择标签"
                          value={child.value}
                          onChange={(e) => updateRule({ value: e.target.value })}
                          className={`min-w-0 flex-1 rounded-md border bg-transparent px-2 py-1 text-xs outline-none dark:bg-zinc-950 ${
                            isMissingTag
                              ? "border-amber-400 text-amber-700 dark:border-amber-700 dark:text-amber-300"
                              : "border-zinc-200 dark:border-zinc-700"
                          }`}
                        >
                          <option value="">请选择标签…</option>
                          {isMissingTag && (
                            <option value={child.value}>(已删除标签: {child.value})</option>
                          )}
                          {allTags.map((t) => (
                            <option key={t.id} value={t.id}>
                              #{tagPrimaryName(t, tagDisplay)}
                              {t.name_zh && tagDisplay === "en" ? ` (${t.name_zh})` : ""}
                              {t.status === "draft" ? " [草稿]" : ""}
                            </option>
                          ))}
                        </select>
                        <label className="flex shrink-0 items-center gap-1 text-[11px] text-zinc-500">
                          <input
                            type="checkbox"
                            checked={child.includeChildTags}
                            onChange={(e) => updateRule({ includeChildTags: e.target.checked })}
                            className="rounded border-zinc-300"
                          />
                          含子标签
                        </label>
                      </>
                    )}

                    {child.field === "tag_status" && (
                      <select
                        aria-label="选择标签状态"
                        value={child.value}
                        onChange={(e) => updateRule({ value: e.target.value })}
                        className="w-full rounded-md border border-zinc-200 bg-transparent px-2 py-1 text-xs outline-none dark:border-zinc-700 dark:bg-zinc-950"
                      >
                        <option value="formal">正式标签 (formal)</option>
                        <option value="draft">草稿标签 (draft)</option>
                      </select>
                    )}

                    {child.field === "capture_channel" && (
                      <select
                        aria-label="选择收录渠道"
                        value={child.value}
                        onChange={(e) => updateRule({ value: e.target.value })}
                        className="w-full rounded-md border border-zinc-200 bg-transparent px-2 py-1 text-xs outline-none dark:border-zinc-700 dark:bg-zinc-950"
                      >
                        <option value="web">Web</option>
                        <option value="extension">浏览器扩展</option>
                        <option value="import">平台导入</option>
                        <option value="tg_bot">Telegram Bot</option>
                        <option value="api">API / Agent</option>
                      </select>
                    )}

                    {(child.field === "has_note" ||
                      child.field === "has_tags" ||
                      child.field === "inbox" ||
                      child.field === "meta.archived" ||
                      child.field === "meta.is_invalid") && (
                      <select
                        aria-label="布尔值"
                        value={child.value}
                        onChange={(e) => updateRule({ value: e.target.value })}
                        className="w-full rounded-md border border-zinc-200 bg-transparent px-2 py-1 text-xs outline-none dark:border-zinc-700 dark:bg-zinc-950"
                      >
                        <option value="true">是 (true)</option>
                        <option value="false">否 (false)</option>
                      </select>
                    )}

                    {(child.field === "created_at" ||
                      child.field === "source_created_at" ||
                      child.field === "updated_at") &&
                      (child.op === "within_days" ? (
                        <div className="flex w-full items-center gap-1">
                          <input
                            type="number"
                            min={1}
                            max={36500}
                            value={child.value}
                            onChange={(e) => updateRule({ value: e.target.value })}
                            className="w-24 rounded-md border border-zinc-200 bg-transparent px-2 py-1 font-mono text-xs outline-none dark:border-zinc-700"
                          />
                          <span className="text-[11px] text-zinc-400">天内</span>
                        </div>
                      ) : (
                        <input
                          type="date"
                          value={child.value.slice(0, 10)}
                          onChange={(e) => updateRule({ value: e.target.value })}
                          className="w-full rounded-md border border-zinc-200 bg-transparent px-2 py-1 font-mono text-xs outline-none dark:border-zinc-700"
                        />
                      ))}

                    {(child.field === "meta.stars" || child.field === "meta.duration") && (
                      <input
                        type="number"
                        min={0}
                        value={child.value}
                        onChange={(e) => updateRule({ value: e.target.value })}
                        placeholder={child.field === "meta.duration" ? "秒数，如 600" : "如 500"}
                        className="w-full rounded-md border border-zinc-200 bg-transparent px-2 py-1 font-mono text-xs outline-none dark:border-zinc-700"
                      />
                    )}

                    {(child.field === "keyword" ||
                      child.field === "meta.uploader" ||
                      child.field === "meta.lang" ||
                      !FIELD_MAP.has(child.field)) && (
                      <input
                        type="text"
                        value={child.value}
                        onChange={(e) => updateRule({ value: e.target.value })}
                        placeholder={
                          child.field === "keyword"
                            ? "输入关键词（支持中文短词与 README）"
                            : child.field === "meta.uploader"
                              ? "UP主 / 作者名称"
                              : "输入值"
                        }
                        className="w-full rounded-md border border-zinc-200 bg-transparent px-2 py-1 text-xs outline-none dark:border-zinc-700"
                      />
                    )}
                  </div>

                  <button
                    type="button"
                    aria-label="删除该条件"
                    onClick={() =>
                      setRootGroup((prev) =>
                        updateGroupRecursive(prev, group.id, (g) => ({
                          ...g,
                          children: g.children.filter((_, i) => i !== idx),
                        })),
                      )
                    }
                    className="rounded p-1 text-zinc-400 hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-950/40 dark:hover:text-red-400"
                  >
                    <X className="h-3.5 w-3.5" />
                  </button>
                </div>
              );
            })}
          </div>
        )}
      </div>
    );
  };

  const previewItems = previewQuery.data?.items ?? [];
  const previewTotal = previewQuery.data?.total ?? 0;

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-zinc-950/45 p-4 backdrop-blur-[1px]"
      onClick={onClose}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label={isEdit ? "编辑 SmartList 视图" : "新建 SmartList 视图"}
        className="flex max-h-[90vh] w-full max-w-2xl flex-col overflow-hidden rounded-xl border border-zinc-200 bg-white shadow-2xl dark:border-zinc-800 dark:bg-zinc-900"
        onClick={(e) => e.stopPropagation()}
      >
        <div className="flex shrink-0 items-center justify-between border-b border-zinc-200 px-5 py-3.5 dark:border-zinc-800">
          <div className="flex items-center gap-2">
            <Sparkles className="h-4 w-4 text-zinc-500" />
            <h2 className="text-sm font-semibold text-zinc-950 dark:text-zinc-50">
              {isEdit ? `编辑视图 · ${dialog.smartList.name}` : "新建 SmartList 纯查询视图"}
            </h2>
          </div>
          <button
            type="button"
            aria-label="关闭视图编辑器"
            onClick={onClose}
            className="rounded-md p-1 text-zinc-400 transition hover:bg-zinc-100 hover:text-zinc-700 dark:hover:bg-zinc-800 dark:hover:text-zinc-200"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <form onSubmit={handleSubmit} className="flex min-h-0 flex-1 flex-col overflow-hidden">
          <div className="flex-1 space-y-4 overflow-y-auto px-5 py-4">
            {/* Name + Parent */}
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-2">
              <div>
                <label className="mb-1 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
                  视图名称
                </label>
                <input
                  type="text"
                  autoFocus
                  required
                  maxLength={128}
                  value={name}
                  onChange={(e) => setName(e.target.value)}
                  placeholder="例如：B站软路由视频、当前项目"
                  className="w-full rounded-lg border border-zinc-200 bg-transparent px-3 py-1.5 text-sm outline-none focus:border-zinc-500 dark:border-zinc-800"
                />
              </div>
              <div>
                <label className="mb-1 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
                  父视图（可选，子视图自动继承父条件）
                </label>
                <select
                  aria-label="选择父视图"
                  value={parentId}
                  onChange={(e) => setParentId(e.target.value)}
                  className="w-full rounded-lg border border-zinc-200 bg-transparent px-2.5 py-1.5 text-sm outline-none focus:border-zinc-500 dark:border-zinc-800 dark:bg-zinc-900"
                >
                  <option value="">无（顶级视图）</option>
                  {availableParents.map((opt) => (
                    <option key={opt.id} value={opt.id}>
                      {opt.path}
                    </option>
                  ))}
                </select>
              </div>
            </div>

            {selectedParent && (
              <div className="flex items-center gap-2 rounded-lg border border-zinc-200 bg-zinc-50 px-3 py-1.5 text-[11px] text-zinc-600 dark:border-zinc-800 dark:bg-zinc-950/60 dark:text-zinc-400">
                <span className="shrink-0 font-medium text-zinc-700 dark:text-zinc-300">
                  继承父条件：
                </span>
                <code className="truncate font-mono">
                  {selectedParent.effective_text || "（全部活跃条目）"}
                </code>
              </div>
            )}

            {/* Query Editor Mode Tabs + Quick Presets */}
            <div>
              <div className="mb-2 flex flex-wrap items-center justify-between gap-2">
                <div className="inline-flex rounded-lg border border-zinc-200 bg-zinc-50 p-0.5 text-xs dark:border-zinc-800 dark:bg-zinc-950">
                  <button
                    type="button"
                    onClick={() => handleSwitchTab("visual")}
                    className={`inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 transition ${
                      editorTab === "visual"
                        ? "bg-white font-medium text-zinc-950 shadow-xs dark:bg-zinc-800 dark:text-zinc-50"
                        : "text-zinc-500 hover:text-zinc-800 dark:text-zinc-400"
                    }`}
                  >
                    <SlidersHorizontal className="h-3.5 w-3.5" />
                    可视化条件
                  </button>
                  <button
                    type="button"
                    onClick={() => handleSwitchTab("expression")}
                    className={`inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 transition ${
                      editorTab === "expression"
                        ? "bg-white font-medium text-zinc-950 shadow-xs dark:bg-zinc-800 dark:text-zinc-50"
                        : "text-zinc-500 hover:text-zinc-800 dark:text-zinc-400"
                    }`}
                  >
                    <Code2 className="h-3.5 w-3.5" />
                    查询表达式
                  </button>
                </div>

                {!isEdit && (
                  <div className="flex flex-wrap items-center gap-1 text-[11px]">
                    <span className="text-zinc-400">快速模板：</span>
                    <button
                      type="button"
                      onClick={() =>
                        applyPreset({
                          name: "B站视频",
                          rules: [
                            makeRule("platform", { value: "bilibili" }),
                            makeRule("kind", { value: "video" }),
                          ],
                        })
                      }
                      className="rounded border border-zinc-200 px-1.5 py-0.5 text-zinc-600 hover:bg-zinc-100 dark:border-zinc-700 dark:text-zinc-300 dark:hover:bg-zinc-800"
                    >
                      B站视频
                    </button>
                    <button
                      type="button"
                      onClick={() =>
                        applyPreset({
                          name: "B站关注 UP 主",
                          rules: [
                            makeRule("platform", { value: "bilibili" }),
                            makeRule("kind", { value: "account" }),
                          ],
                        })
                      }
                      className="rounded border border-zinc-200 px-1.5 py-0.5 text-zinc-600 hover:bg-zinc-100 dark:border-zinc-700 dark:text-zinc-300 dark:hover:bg-zinc-800"
                    >
                      B站 UP 主
                    </button>
                    <button
                      type="button"
                      onClick={() =>
                        applyPreset({
                          name: "高星活跃仓库",
                          rules: [
                            makeRule("kind", { value: "repo" }),
                            makeRule("meta.stars", { op: "gte", value: "500" }),
                            makeRule("meta.archived", { op: "eq", value: "false" }),
                          ],
                          sortBy: "stars",
                        })
                      }
                      className="rounded border border-zinc-200 px-1.5 py-0.5 text-zinc-600 hover:bg-zinc-100 dark:border-zinc-700 dark:text-zinc-300 dark:hover:bg-zinc-800"
                    >
                      高星仓库
                    </button>
                    <button
                      type="button"
                      onClick={() =>
                        applyPreset({
                          name: "含笔记收藏",
                          rules: [makeRule("has_note", { value: "true" })],
                        })
                      }
                      className="rounded border border-zinc-200 px-1.5 py-0.5 text-zinc-600 hover:bg-zinc-100 dark:border-zinc-700 dark:text-zinc-300 dark:hover:bg-zinc-800"
                    >
                      含笔记
                    </button>
                  </div>
                )}
              </div>

              {editorTab === "visual" ? (
                renderGroup(rootGroup, 0)
              ) : (
                <div className="space-y-2 rounded-lg border border-zinc-200 bg-zinc-50/50 p-3 dark:border-zinc-800 dark:bg-zinc-950/40">
                  <textarea
                    rows={3}
                    aria-label="SmartList 查询表达式"
                    value={exprText}
                    onChange={(e) => setExprText(e.target.value)}
                    placeholder="例如：platform=bilibili AND kind=video AND tag=tech/soft-router AND duration<600"
                    className="w-full rounded-lg border border-zinc-200 bg-white px-3 py-2 font-mono text-xs outline-none focus:border-zinc-500 dark:border-zinc-800 dark:bg-zinc-900"
                  />
                  <div className="flex flex-wrap items-center justify-between gap-2 text-[11px] text-zinc-500">
                    <span>
                      支持 <code className="font-mono">AND / OR / NOT / ()</code>、
                      <code className="font-mono">folder=路径</code>、
                      <code className="font-mono">tag=标签/中文/别名</code>、
                      <code className="font-mono">has:note</code>、
                      <code className="font-mono">stars&gt;=500</code>（保存时自动绑定内部稳定 ID）
                    </span>
                    <button
                      type="button"
                      disabled={syncExprToVisualMutation.isPending}
                      onClick={() => syncExprToVisualMutation.mutate()}
                      className="shrink-0 rounded-md border border-zinc-200 bg-white px-2 py-1 text-zinc-700 hover:bg-zinc-100 dark:border-zinc-700 dark:bg-zinc-900 dark:text-zinc-200 dark:hover:bg-zinc-800"
                    >
                      {syncExprToVisualMutation.isPending ? "解析中…" : "解析到可视化"}
                    </button>
                  </div>
                  {parseNotice && (
                    <p role="alert" className="text-xs text-red-600 dark:text-red-400">
                      {parseNotice}
                    </p>
                  )}
                </div>
              )}
            </div>

            {/* Layout & Sort preferences */}
            <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
              <div>
                <div className="mb-1 flex items-center justify-between text-xs font-medium text-zinc-600 dark:text-zinc-400">
                  <span>默认布局</span>
                  {!viewModeManual && (
                    <span className="font-mono text-[10px] text-zinc-400">自动推导</span>
                  )}
                </div>
                <div className="inline-flex w-full rounded-lg border border-zinc-200 bg-zinc-50 p-0.5 dark:border-zinc-800 dark:bg-zinc-950">
                  {(
                    [
                      { id: "list", label: "列表", icon: List },
                      { id: "card", label: "卡片", icon: LayoutGrid },
                      { id: "table", label: "表格", icon: Table2 },
                    ] as const
                  ).map(({ id, label, icon: Icon }) => (
                    <button
                      key={id}
                      type="button"
                      onClick={() => {
                        setViewMode(id);
                        setViewModeManual(true);
                      }}
                      className={`flex flex-1 items-center justify-center gap-1 rounded-md py-1 text-[11px] transition ${
                        effectiveViewMode === id
                          ? "bg-zinc-900 font-medium text-white dark:bg-zinc-100 dark:text-zinc-900"
                          : "text-zinc-500 hover:text-zinc-900 dark:text-zinc-400"
                      }`}
                    >
                      <Icon className="h-3 w-3" />
                      {label}
                    </button>
                  ))}
                </div>
              </div>

              <div>
                <label className="mb-1 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
                  默认排序字段
                </label>
                <select
                  aria-label="默认排序字段"
                  value={sortBy}
                  onChange={(e) => setSortBy(e.target.value as SmartListSortBy)}
                  className="w-full rounded-lg border border-zinc-200 bg-transparent px-2.5 py-1.5 text-xs outline-none dark:border-zinc-800 dark:bg-zinc-900"
                >
                  <option value="created_at">收录时间</option>
                  <option value="source_created_at">原平台时间</option>
                  <option value="updated_at">最近编辑</option>
                  <option value="title">标题</option>
                  <option value="stars">GitHub Stars</option>
                  <option value="duration">视频时长</option>
                </select>
              </div>

              <div>
                <label className="mb-1 block text-xs font-medium text-zinc-600 dark:text-zinc-400">
                  排序方向
                </label>
                <select
                  aria-label="排序方向"
                  value={sortDir}
                  onChange={(e) => setSortDir(e.target.value as "asc" | "desc")}
                  className="w-full rounded-lg border border-zinc-200 bg-transparent px-2.5 py-1.5 text-xs outline-none dark:border-zinc-800 dark:bg-zinc-900"
                >
                  <option value="desc">降序 (最新 / 最高)</option>
                  <option value="asc">升序 (最早 / 最低)</option>
                </select>
              </div>
            </div>

            {/* Live Preview Box */}
            <div className="rounded-lg border border-zinc-200 bg-zinc-50/70 p-3 dark:border-zinc-800 dark:bg-zinc-950/60">
              <div className="mb-1.5 flex items-center justify-between text-xs">
                <span className="font-medium text-zinc-700 dark:text-zinc-300">
                  实时查询预览
                </span>
                {previewQuery.isFetching ? (
                  <span className="text-[11px] text-zinc-400">计算中…</span>
                ) : previewQuery.isError ? (
                  <span className="inline-flex items-center gap-1 text-[11px] text-amber-600 dark:text-amber-400">
                    <AlertTriangle className="h-3 w-3" />
                    {extractErrorDetail(previewQuery.error, "条件未完成或有误")}
                  </span>
                ) : (
                  <span className="font-mono text-[11px] tabular-nums text-zinc-600 dark:text-zinc-300">
                    命中 <strong>{previewTotal}</strong> 条
                  </span>
                )}
              </div>

              {previewQuery.data && !previewQuery.isError && (
                <>
                  {previewQuery.data.effective_text && (
                    <p className="mb-2 truncate font-mono text-[10px] text-zinc-500">
                      {previewQuery.data.effective_text}
                    </p>
                  )}
                  {previewItems.length === 0 ? (
                    <p className="text-[11px] text-zinc-400">当前条件下暂无匹配条目</p>
                  ) : (
                    <ul className="space-y-1">
                      {previewItems.map((it) => (
                        <li
                          key={it.id}
                          className="flex items-center justify-between gap-2 rounded bg-white px-2.5 py-1 text-[11px] dark:bg-zinc-900"
                        >
                          <span className="truncate text-zinc-800 dark:text-zinc-200">
                            {it.title}
                          </span>
                          <span className="shrink-0 font-mono text-[10px] text-zinc-400">
                            {platformLabel(it.platform)} · {kindLabel(it.kind)}
                          </span>
                        </li>
                      ))}
                    </ul>
                  )}
                </>
              )}
            </div>

            {errorMsg && (
              <p
                role="alert"
                className="rounded-lg border border-red-200 bg-red-50 px-3 py-2 text-xs text-red-700 dark:border-red-900 dark:bg-red-950/40 dark:text-red-300"
              >
                {errorMsg}
              </p>
            )}
          </div>

          <div className="flex shrink-0 items-center justify-between border-t border-zinc-200 bg-zinc-50/70 px-5 py-3 dark:border-zinc-800 dark:bg-zinc-950/60">
            <span className="text-[11px] text-zinc-400">
              100% 纯查询无状态视图 · 底层按内部 ID 绑定抗重构
            </span>
            <div className="flex items-center gap-2">
              <button
                type="button"
                onClick={onClose}
                className="rounded-lg border border-zinc-200 bg-white px-3 py-1.5 text-xs text-zinc-600 transition hover:bg-zinc-100 dark:border-zinc-700 dark:bg-zinc-900 dark:text-zinc-300 dark:hover:bg-zinc-800"
              >
                取消
              </button>
              <button
                type="submit"
                disabled={saveMutation.isPending || !name.trim()}
                className="rounded-lg bg-zinc-900 px-3.5 py-1.5 text-xs font-medium text-white transition hover:bg-zinc-800 disabled:opacity-40 dark:bg-zinc-100 dark:text-zinc-900 dark:hover:bg-zinc-200"
              >
                {saveMutation.isPending ? "保存中…" : isEdit ? "保存修改" : "创建视图"}
              </button>
            </div>
          </div>
        </form>
      </div>
    </div>
  );
}
