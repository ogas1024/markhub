import { useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import {
  Check,
  Code2,
  Copy,
  FileJson,
  LayoutGrid,
  Plus,
  SlidersHorizontal,
  Trash2,
  X,
} from "lucide-react";
import { api, extractErrorDetail } from "../../api/client";
import type {
  SmartListDTO,
  StartLinkGroupDTO,
  StartPageConfigDTO,
  StartPagePresetDTO,
  StartQuickLinkDTO,
  StartSmartListSectionDTO,
} from "../../lib/types";

type EditorTab = "visual" | "css" | "json";

function cloneConfig(cfg: StartPageConfigDTO): StartPageConfigDTO {
  return {
    schema_version: cfg.schema_version ?? 1,
    default_preset_id: cfg.default_preset_id ?? cfg.presets?.[0]?.id ?? "work",
    presets: (cfg.presets ?? []).map((p) => ({
      id: p.id,
      name: p.name,
      description: p.description ?? "",
      custom_css: p.custom_css ?? "",
      modules: {
        search: {
          enabled: p.modules.search.enabled,
          placeholder: p.modules.search.placeholder ?? "",
          autofocus: p.modules.search.autofocus,
        },
        quick_links: {
          enabled: p.modules.quick_links.enabled,
          columns: p.modules.quick_links.columns ?? 3,
          groups: (p.modules.quick_links.groups ?? []).map((g) => ({
            id: g.id ?? "",
            title: g.title,
            links: (g.links ?? []).map((l) => ({
              title: l.title,
              url: l.url,
              subtitle: l.subtitle ?? "",
              icon: l.icon ?? "",
            })),
          })),
        },
        smartlists: {
          enabled: p.modules.smartlists.enabled,
          columns: p.modules.smartlists.columns ?? 2,
          sections: (p.modules.smartlists.sections ?? []).map((s) => ({
            smartlist_id: s.smartlist_id,
            title: s.title ?? "",
            limit: s.limit ?? 8,
          })),
        },
      },
    })),
  };
}

function makeUniquePresetID(existing: StartPagePresetDTO[], base: string): string {
  const used = new Set(existing.map((p) => p.id.toLowerCase()));
  if (!used.has(base)) return base;
  for (let i = 2; i <= 99; i++) {
    const candidate = `${base}-${i}`;
    if (!used.has(candidate)) return candidate;
  }
  return `${base}-${Date.now().toString(36).slice(-4)}`;
}

const CSS_SNIPPET = `/* 作用域限定在 /start 容器，支持 CSS 变量与模块类名 */
.mh-start-page {
  --mh-start-max-width: 1080px;
}
.mh-start-search input {
  border-radius: 12px;
}`;

export function StartPageEditorModal({
  config,
  activePresetId,
  smartLists,
  onClose,
  onSaved,
}: {
  config: StartPageConfigDTO;
  activePresetId: string;
  smartLists: SmartListDTO[];
  onClose: () => void;
  onSaved: (updated: StartPageConfigDTO, selectPresetId: string) => void;
}) {
  const qc = useQueryClient();
  const [draft, setDraft] = useState<StartPageConfigDTO>(() => cloneConfig(config));
  const [selectedPresetIdx, setSelectedPresetIdx] = useState<number>(() => {
    const presets = config.presets ?? [];
    const idx = presets.findIndex((p) => p.id === activePresetId);
    return idx >= 0 ? idx : 0;
  });
  const [tab, setTab] = useState<EditorTab>("visual");
  const [rawJSON, setRawJSON] = useState(() => JSON.stringify(cloneConfig(config), null, 2));
  const [errorMsg, setErrorMsg] = useState("");
  const [copiedCLI, setCopiedCLI] = useState(false);

  const presets = draft.presets ?? [];
  const safeIdx = Math.min(selectedPresetIdx, Math.max(0, presets.length - 1));
  const currentPreset = presets[safeIdx];

  const syncJSONFromDraft = (next: StartPageConfigDTO) => {
    setDraft(next);
    setRawJSON(JSON.stringify(next, null, 2));
  };

  const updateCurrentPreset = (updater: (prev: StartPagePresetDTO) => StartPagePresetDTO) => {
    const nextPresets = presets.map((p, idx) => (idx === safeIdx ? updater(p) : p));
    const oldId = presets[safeIdx]?.id;
    const newId = nextPresets[safeIdx]?.id;
    const nextDefault =
      draft.default_preset_id === oldId && newId ? newId : draft.default_preset_id;
    syncJSONFromDraft({
      ...draft,
      default_preset_id: nextDefault,
      presets: nextPresets,
    });
  };

  const handleAddPreset = () => {
    const id = makeUniquePresetID(presets, "preset");
    const newPreset: StartPagePresetDTO = {
      id,
      name: `新预设 ${presets.length + 1}`,
      description: "",
      custom_css: "",
      modules: {
        search: {
          enabled: true,
          placeholder: "检索书签标题、笔记、双语标签或 README…",
          autofocus: true,
        },
        quick_links: {
          enabled: true,
          columns: 3,
          groups: [],
        },
        smartlists: {
          enabled: true,
          columns: 2,
          sections: [],
        },
      },
    };
    const nextPresets = [...presets, newPreset];
    syncJSONFromDraft({ ...draft, presets: nextPresets });
    setSelectedPresetIdx(nextPresets.length - 1);
  };

  const handleDeletePreset = (idx: number) => {
    if (presets.length <= 1) return;
    const removed = presets[idx];
    const nextPresets = presets.filter((_, i) => i !== idx);
    const nextDefault =
      draft.default_preset_id === removed.id ? nextPresets[0].id : draft.default_preset_id;
    syncJSONFromDraft({
      ...draft,
      default_preset_id: nextDefault,
      presets: nextPresets,
    });
    setSelectedPresetIdx(Math.max(0, idx - 1));
  };

  const saveMutation = useMutation({
    mutationFn: async (payload: StartPageConfigDTO) => {
      const { data, error } = await api.PUT("/api/v1/start-page", {
        body: payload,
      });
      if (error || !data) throw error ?? new Error("保存启动页配置失败");
      return data;
    },
    onSuccess: (updated) => {
      setErrorMsg("");
      const updatedPresets = updated.presets ?? [];
      const nextSelected =
        updatedPresets[safeIdx]?.id ?? updated.default_preset_id ?? updatedPresets[0]?.id ?? "";
      void qc.invalidateQueries({ queryKey: ["start-page-view"] });
      void qc.invalidateQueries({ queryKey: ["start-page-config"] });
      onSaved(updated, nextSelected);
      onClose();
    },
    onError: (err) => setErrorMsg(extractErrorDetail(err, "保存失败，请检查配置格式")),
  });

  const handleSave = () => {
    setErrorMsg("");
    if (tab === "json") {
      try {
        const parsed = JSON.parse(rawJSON) as StartPageConfigDTO;
        saveMutation.mutate(parsed);
      } catch (e) {
        setErrorMsg(`JSON 语法错误：${e instanceof Error ? e.message : String(e)}`);
      }
      return;
    }
    saveMutation.mutate(draft);
  };

  const switchTab = (next: EditorTab) => {
    setErrorMsg("");
    if (tab === "json" && next !== "json") {
      try {
        const parsed = JSON.parse(rawJSON) as StartPageConfigDTO;
        if (!parsed || !Array.isArray(parsed.presets) || parsed.presets.length === 0) {
          setErrorMsg("JSON 必须包含至少一个 presets 项后才能切回可视化编辑");
          return;
        }
        setDraft(cloneConfig(parsed));
        setSelectedPresetIdx(0);
      } catch (e) {
        setErrorMsg(`请先修正 JSON 语法错误：${e instanceof Error ? e.message : String(e)}`);
        return;
      }
    } else if (next === "json") {
      setRawJSON(JSON.stringify(draft, null, 2));
    }
    setTab(next);
  };

  const addGroup = () => {
    if (!currentPreset) return;
    const existing = currentPreset.modules.quick_links.groups ?? [];
    const nextGroup: StartLinkGroupDTO = {
      id: `group-${existing.length + 1}`,
      title: `分组 ${existing.length + 1}`,
      links: [{ title: "新链接", url: "https://example.com", subtitle: "" }],
    };
    updateCurrentPreset((p) => ({
      ...p,
      modules: {
        ...p.modules,
        quick_links: {
          ...p.modules.quick_links,
          groups: [...existing, nextGroup],
        },
      },
    }));
  };

  const updateGroup = (groupIdx: number, updater: (g: StartLinkGroupDTO) => StartLinkGroupDTO) => {
    updateCurrentPreset((p) => ({
      ...p,
      modules: {
        ...p.modules,
        quick_links: {
          ...p.modules.quick_links,
          groups: (p.modules.quick_links.groups ?? []).map((g, i) =>
            i === groupIdx ? updater(g) : g,
          ),
        },
      },
    }));
  };

  const removeGroup = (groupIdx: number) => {
    updateCurrentPreset((p) => ({
      ...p,
      modules: {
        ...p.modules,
        quick_links: {
          ...p.modules.quick_links,
          groups: (p.modules.quick_links.groups ?? []).filter((_, i) => i !== groupIdx),
        },
      },
    }));
  };

  const addLinkToGroup = (groupIdx: number) => {
    updateGroup(groupIdx, (g) => ({
      ...g,
      links: [...(g.links ?? []), { title: "", url: "https://", subtitle: "" }],
    }));
  };

  const updateLinkInGroup = (
    groupIdx: number,
    linkIdx: number,
    patch: Partial<StartQuickLinkDTO>,
  ) => {
    updateGroup(groupIdx, (g) => ({
      ...g,
      links: (g.links ?? []).map((l, i) => (i === linkIdx ? { ...l, ...patch } : l)),
    }));
  };

  const removeLinkInGroup = (groupIdx: number, linkIdx: number) => {
    updateGroup(groupIdx, (g) => ({
      ...g,
      links: (g.links ?? []).filter((_, i) => i !== linkIdx),
    }));
  };

  const addSmartListSection = () => {
    if (!currentPreset || smartLists.length === 0) return;
    const existing = currentPreset.modules.smartlists.sections ?? [];
    const existingIds = new Set(existing.map((s) => s.smartlist_id));
    const candidate = smartLists.find((sl) => !existingIds.has(sl.id)) ?? smartLists[0];
    const nextSec: StartSmartListSectionDTO = {
      smartlist_id: candidate.id,
      title: "",
      limit: 8,
    };
    updateCurrentPreset((p) => ({
      ...p,
      modules: {
        ...p.modules,
        smartlists: {
          ...p.modules.smartlists,
          sections: [...existing, nextSec],
        },
      },
    }));
  };

  const updateSmartListSection = (
    secIdx: number,
    patch: Partial<StartSmartListSectionDTO>,
  ) => {
    updateCurrentPreset((p) => ({
      ...p,
      modules: {
        ...p.modules,
        smartlists: {
          ...p.modules.smartlists,
          sections: (p.modules.smartlists.sections ?? []).map((s, i) =>
            i === secIdx ? { ...s, ...patch } : s,
          ),
        },
      },
    }));
  };

  const removeSmartListSection = (secIdx: number) => {
    updateCurrentPreset((p) => ({
      ...p,
      modules: {
        ...p.modules,
        smartlists: {
          ...p.modules.smartlists,
          sections: (p.modules.smartlists.sections ?? []).filter((_, i) => i !== secIdx),
        },
      },
    }));
  };

  const handleCopyCLICommand = () => {
    const cmd = "markhub start-page get -o start.json && markhub start-page set start.json";
    void navigator.clipboard?.writeText(cmd);
    setCopiedCLI(true);
    setTimeout(() => setCopiedCLI(false), 1800);
  };

  return (
    <div
      className="fixed inset-0 z-50 flex items-center justify-center bg-zinc-950/45 p-2 sm:p-4 backdrop-blur-[1px]"
      onClick={onClose}
    >
      <div
        role="dialog"
        aria-modal="true"
        aria-label="自定义启动页配置"
        onClick={(e) => e.stopPropagation()}
        className="flex max-h-[92dvh] w-full max-w-4xl flex-col overflow-hidden rounded-xl border border-zinc-200 bg-white shadow-2xl dark:border-zinc-800 dark:bg-zinc-900"
      >
        <div className="flex shrink-0 items-center justify-between gap-2 border-b border-zinc-200 px-4 py-3 sm:px-5 dark:border-zinc-800">
          <div className="flex items-center gap-2">
            <SlidersHorizontal className="h-4 w-4 text-zinc-500" />
            <div>
              <h2 className="text-sm font-semibold text-zinc-950 dark:text-zinc-50">
                自定义 /start 启动页
              </h2>
              <p className="text-[11px] text-zinc-500 dark:text-zinc-400">
                支持工作 / 学习多套预设、JSON 配置与作用域隔离自定义 CSS，服务端持久化并支持外部 Agent 直接调整。
              </p>
            </div>
          </div>
          <button
            type="button"
            aria-label="关闭配置弹窗"
            onClick={onClose}
            className="rounded-md p-1 text-zinc-400 transition hover:bg-zinc-100 hover:text-zinc-700 dark:hover:bg-zinc-800 dark:hover:text-zinc-200"
          >
            <X className="h-4 w-4" />
          </button>
        </div>

        <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-b border-zinc-200/80 bg-zinc-50/70 px-4 py-2 sm:px-5 dark:border-zinc-800 dark:bg-zinc-950/60">
          <div className="inline-flex rounded-lg border border-zinc-200 bg-white p-0.5 text-xs dark:border-zinc-800 dark:bg-zinc-900">
            {(
              [
                { id: "visual", label: "可视化配置", icon: LayoutGrid },
                { id: "css", label: "自定义 CSS", icon: Code2 },
                { id: "json", label: "原始 JSON", icon: FileJson },
              ] as const
            ).map(({ id, label, icon: Icon }) => (
              <button
                key={id}
                type="button"
                onClick={() => switchTab(id)}
                className={`inline-flex items-center gap-1.5 rounded-md px-2.5 py-1 text-xs transition ${
                  tab === id
                    ? "bg-zinc-900 font-medium text-white dark:bg-zinc-100 dark:text-zinc-900"
                    : "text-zinc-500 hover:text-zinc-900 dark:text-zinc-400 dark:hover:text-zinc-100"
                }`}
              >
                <Icon className="h-3.5 w-3.5" />
                {label}
              </button>
            ))}
          </div>

          <button
            type="button"
            onClick={handleCopyCLICommand}
            className="inline-flex items-center gap-1 rounded-md border border-zinc-200 bg-white px-2 py-1 font-mono text-[10px] text-zinc-500 transition hover:text-zinc-800 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-400 dark:hover:text-zinc-200"
            title="复制供外部 Agent 使用的 CLI 命令"
          >
            {copiedCLI ? <Check className="h-3 w-3 text-emerald-600" /> : <Copy className="h-3 w-3" />}
            <span>{copiedCLI ? "已复制 CLI 命令" : "markhub start-page get|set"}</span>
          </button>
        </div>

        <div className="min-h-0 flex-1 overflow-y-auto p-4 sm:p-5">
          {tab !== "json" && currentPreset && (
            <div className="mb-5 space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex flex-wrap items-center gap-1.5">
                  {presets.map((p, idx) => (
                    <button
                      key={`${p.id}-${idx}`}
                      type="button"
                      onClick={() => setSelectedPresetIdx(idx)}
                      className={`inline-flex items-center gap-1.5 rounded-lg border px-2.5 py-1 text-xs transition ${
                        idx === safeIdx
                          ? "border-zinc-900 bg-zinc-900 font-medium text-white dark:border-zinc-100 dark:bg-zinc-100 dark:text-zinc-900"
                          : "border-zinc-200 bg-white text-zinc-700 hover:bg-zinc-50 dark:border-zinc-800 dark:bg-zinc-950 dark:text-zinc-300 dark:hover:bg-zinc-800"
                      }`}
                    >
                      <span>{p.name || p.id}</span>
                      {draft.default_preset_id === p.id && (
                        <span className="rounded bg-white/20 px-1 text-[10px] dark:bg-zinc-900/20">
                          默认
                        </span>
                      )}
                    </button>
                  ))}
                  <button
                    type="button"
                    onClick={handleAddPreset}
                    className="inline-flex items-center gap-1 rounded-lg border border-dashed border-zinc-300 px-2.5 py-1 text-xs text-zinc-600 transition hover:border-zinc-500 hover:text-zinc-900 dark:border-zinc-700 dark:text-zinc-400 dark:hover:text-zinc-100"
                  >
                    <Plus className="h-3 w-3" />
                    新增预设
                  </button>
                </div>

                <div className="flex items-center gap-2">
                  {draft.default_preset_id !== currentPreset.id && (
                    <button
                      type="button"
                      onClick={() =>
                        syncJSONFromDraft({ ...draft, default_preset_id: currentPreset.id })
                      }
                      className="rounded-md border border-zinc-200 px-2 py-1 text-[11px] text-zinc-600 transition hover:bg-zinc-100 dark:border-zinc-700 dark:text-zinc-300 dark:hover:bg-zinc-800"
                    >
                      设为默认预设
                    </button>
                  )}
                  {presets.length > 1 && (
                    <button
                      type="button"
                      onClick={() => handleDeletePreset(safeIdx)}
                      className="inline-flex items-center gap-1 rounded-md border border-red-200 px-2 py-1 text-[11px] text-red-600 transition hover:bg-red-50 dark:border-red-900 dark:text-red-400 dark:hover:bg-red-950/40"
                    >
                      <Trash2 className="h-3 w-3" />
                      删除此预设
                    </button>
                  )}
                </div>
              </div>

              <div className="grid grid-cols-1 gap-3 rounded-xl border border-zinc-200 bg-zinc-50/50 p-3.5 sm:grid-cols-3 dark:border-zinc-800 dark:bg-zinc-950/50">
                <div>
                  <label htmlFor="sp-preset-id" className="mb-1 block text-[11px] font-medium text-zinc-500">
                    预设 ID（URL 参数）
                  </label>
                  <input
                    id="sp-preset-id"
                    type="text"
                    value={currentPreset.id}
                    onChange={(e) =>
                      updateCurrentPreset((p) => ({
                        ...p,
                        id: e.target.value.toLowerCase().replace(/[^a-z0-9_-]/g, ""),
                      }))
                    }
                    className="w-full rounded-lg border border-zinc-200 bg-white px-2.5 py-1.5 font-mono text-xs outline-none focus:border-zinc-500 dark:border-zinc-800 dark:bg-zinc-900"
                  />
                </div>
                <div>
                  <label htmlFor="sp-preset-name" className="mb-1 block text-[11px] font-medium text-zinc-500">
                    预设名称
                  </label>
                  <input
                    id="sp-preset-name"
                    type="text"
                    value={currentPreset.name}
                    onChange={(e) => updateCurrentPreset((p) => ({ ...p, name: e.target.value }))}
                    className="w-full rounded-lg border border-zinc-200 bg-white px-2.5 py-1.5 text-xs outline-none focus:border-zinc-500 dark:border-zinc-800 dark:bg-zinc-900"
                  />
                </div>
                <div>
                  <label htmlFor="sp-preset-desc" className="mb-1 block text-[11px] font-medium text-zinc-500">
                    简短说明（可选）
                  </label>
                  <input
                    id="sp-preset-desc"
                    type="text"
                    value={currentPreset.description ?? ""}
                    onChange={(e) =>
                      updateCurrentPreset((p) => ({ ...p, description: e.target.value }))
                    }
                    placeholder="如：日常开发与高频视图"
                    className="w-full rounded-lg border border-zinc-200 bg-white px-2.5 py-1.5 text-xs outline-none focus:border-zinc-500 dark:border-zinc-800 dark:bg-zinc-900"
                  />
                </div>
              </div>
            </div>
          )}

          {tab === "visual" && currentPreset && (
            <div className="space-y-5">
              {/* Module 1: Search */}
              <section className="space-y-3 rounded-xl border border-zinc-200 p-4 dark:border-zinc-800">
                <div className="flex items-center justify-between gap-2">
                  <div>
                    <h3 className="text-xs font-semibold text-zinc-900 dark:text-zinc-100">
                      模块 1 · 顶部全局搜索框
                    </h3>
                    <p className="text-[11px] text-zinc-400">
                      在启动页顶部实时检索书签元数据并支持回车直达主工作台。
                    </p>
                  </div>
                  <label className="inline-flex items-center gap-1.5 text-xs text-zinc-600 dark:text-zinc-300">
                    <input
                      type="checkbox"
                      checked={currentPreset.modules.search.enabled}
                      onChange={(e) =>
                        updateCurrentPreset((p) => ({
                          ...p,
                          modules: {
                            ...p.modules,
                            search: { ...p.modules.search, enabled: e.target.checked },
                          },
                        }))
                      }
                    />
                    启用
                  </label>
                </div>

                {currentPreset.modules.search.enabled && (
                  <div className="grid grid-cols-1 gap-3 sm:grid-cols-3">
                    <div className="sm:col-span-2">
                      <label htmlFor="sp-search-ph" className="mb-1 block text-[11px] text-zinc-500">
                        搜索提示占位词
                      </label>
                      <input
                        id="sp-search-ph"
                        type="text"
                        value={currentPreset.modules.search.placeholder ?? ""}
                        onChange={(e) =>
                          updateCurrentPreset((p) => ({
                            ...p,
                            modules: {
                              ...p.modules,
                              search: { ...p.modules.search, placeholder: e.target.value },
                            },
                          }))
                        }
                        className="w-full rounded-lg border border-zinc-200 bg-transparent px-2.5 py-1.5 text-xs outline-none focus:border-zinc-500 dark:border-zinc-800"
                      />
                    </div>
                    <div className="flex items-end pb-1.5">
                      <label className="inline-flex items-center gap-1.5 text-xs text-zinc-600 dark:text-zinc-300">
                        <input
                          type="checkbox"
                          checked={currentPreset.modules.search.autofocus}
                          onChange={(e) =>
                            updateCurrentPreset((p) => ({
                              ...p,
                              modules: {
                                ...p.modules,
                                search: { ...p.modules.search, autofocus: e.target.checked },
                              },
                            }))
                          }
                        />
                        打开页面时自动聚焦
                      </label>
                    </div>
                  </div>
                )}
              </section>

              {/* Module 2: Quick Links */}
              <section className="space-y-3 rounded-xl border border-zinc-200 p-4 dark:border-zinc-800">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div>
                    <h3 className="text-xs font-semibold text-zinc-900 dark:text-zinc-100">
                      模块 2 · 置顶快捷链接分组
                    </h3>
                    <p className="text-[11px] text-zinc-400">
                      支持站内路径（如 /plans）与 https:// 外部链接。
                    </p>
                  </div>
                  <div className="flex items-center gap-3">
                    <label className="inline-flex items-center gap-1.5 text-[11px] text-zinc-500">
                      列数
                      <select
                        aria-label="快捷链接列数"
                        value={currentPreset.modules.quick_links.columns ?? 3}
                        onChange={(e) =>
                          updateCurrentPreset((p) => ({
                            ...p,
                            modules: {
                              ...p.modules,
                              quick_links: {
                                ...p.modules.quick_links,
                                columns: Number(e.target.value),
                              },
                            },
                          }))
                        }
                        className="rounded border border-zinc-200 bg-white px-1.5 py-0.5 text-xs dark:border-zinc-700 dark:bg-zinc-950"
                      >
                        {[1, 2, 3, 4].map((n) => (
                          <option key={n} value={n}>
                            {n} 列
                          </option>
                        ))}
                      </select>
                    </label>
                    <label className="inline-flex items-center gap-1.5 text-xs text-zinc-600 dark:text-zinc-300">
                      <input
                        type="checkbox"
                        checked={currentPreset.modules.quick_links.enabled}
                        onChange={(e) =>
                          updateCurrentPreset((p) => ({
                            ...p,
                            modules: {
                              ...p.modules,
                              quick_links: {
                                ...p.modules.quick_links,
                                enabled: e.target.checked,
                              },
                            },
                          }))
                        }
                      />
                      启用
                    </label>
                  </div>
                </div>

                {currentPreset.modules.quick_links.enabled && (
                  <div className="space-y-3">
                    {(currentPreset.modules.quick_links.groups ?? []).map((group, gi) => (
                      <div
                        key={gi}
                        className="space-y-2.5 rounded-lg border border-zinc-200/80 bg-zinc-50/50 p-3 dark:border-zinc-800 dark:bg-zinc-950/50"
                      >
                        <div className="flex items-center gap-2">
                          <input
                            type="text"
                            aria-label={`分组 ${gi + 1} 标题`}
                            value={group.title}
                            onChange={(e) => updateGroup(gi, (g) => ({ ...g, title: e.target.value }))}
                            placeholder="分组名称"
                            className="flex-1 rounded-md border border-zinc-200 bg-white px-2.5 py-1 text-xs font-medium outline-none focus:border-zinc-500 dark:border-zinc-800 dark:bg-zinc-900"
                          />
                          <button
                            type="button"
                            onClick={() => addLinkToGroup(gi)}
                            className="inline-flex items-center gap-1 rounded-md border border-zinc-200 bg-white px-2 py-1 text-[11px] text-zinc-600 hover:bg-zinc-100 dark:border-zinc-700 dark:bg-zinc-900 dark:text-zinc-300"
                          >
                            <Plus className="h-3 w-3" />
                            加链接
                          </button>
                          <button
                            type="button"
                            aria-label={`删除分组 ${group.title}`}
                            onClick={() => removeGroup(gi)}
                            className="rounded-md p-1 text-zinc-400 hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-950/40"
                          >
                            <Trash2 className="h-3.5 w-3.5" />
                          </button>
                        </div>

                        <div className="space-y-2">
                          {(group.links ?? []).map((link, li) => (
                            <div
                              key={li}
                              className="grid grid-cols-1 gap-1.5 sm:grid-cols-[1fr_1.4fr_1fr_auto]"
                            >
                              <input
                                type="text"
                                aria-label="链接标题"
                                placeholder="标题"
                                value={link.title}
                                onChange={(e) =>
                                  updateLinkInGroup(gi, li, { title: e.target.value })
                                }
                                className="rounded-md border border-zinc-200 bg-white px-2 py-1 text-xs outline-none focus:border-zinc-500 dark:border-zinc-800 dark:bg-zinc-900"
                              />
                              <input
                                type="text"
                                aria-label="链接地址"
                                placeholder="https://... 或 /plans"
                                value={link.url}
                                onChange={(e) => updateLinkInGroup(gi, li, { url: e.target.value })}
                                className="rounded-md border border-zinc-200 bg-white px-2 py-1 font-mono text-xs outline-none focus:border-zinc-500 dark:border-zinc-800 dark:bg-zinc-900"
                              />
                              <input
                                type="text"
                                aria-label="链接副标题"
                                placeholder="副标题（可选）"
                                value={link.subtitle ?? ""}
                                onChange={(e) =>
                                  updateLinkInGroup(gi, li, { subtitle: e.target.value })
                                }
                                className="rounded-md border border-zinc-200 bg-white px-2 py-1 text-xs outline-none focus:border-zinc-500 dark:border-zinc-800 dark:bg-zinc-900"
                              />
                              <button
                                type="button"
                                aria-label="删除链接"
                                onClick={() => removeLinkInGroup(gi, li)}
                                className="justify-self-end rounded-md p-1 text-zinc-400 hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-950/40"
                              >
                                <X className="h-3.5 w-3.5" />
                              </button>
                            </div>
                          ))}
                        </div>
                      </div>
                    ))}
                    <button
                      type="button"
                      onClick={addGroup}
                      className="inline-flex items-center gap-1.5 rounded-lg border border-dashed border-zinc-300 px-3 py-1.5 text-xs text-zinc-600 transition hover:border-zinc-500 hover:text-zinc-900 dark:border-zinc-700 dark:text-zinc-400 dark:hover:text-zinc-100"
                    >
                      <Plus className="h-3.5 w-3.5" />
                      新增链接分组
                    </button>
                  </div>
                )}
              </section>

              {/* Module 3: Pinned SmartLists */}
              <section className="space-y-3 rounded-xl border border-zinc-200 p-4 dark:border-zinc-800">
                <div className="flex flex-wrap items-center justify-between gap-2">
                  <div>
                    <h3 className="text-xs font-semibold text-zinc-900 dark:text-zinc-100">
                      模块 3 · 固定展示的 SmartList 列表
                    </h3>
                    <p className="text-[11px] text-zinc-400">
                      按稳定内部 ID 绑定纯查询视图，目录或标签重构后自动生效。
                    </p>
                  </div>
                  <div className="flex items-center gap-3">
                    <label className="inline-flex items-center gap-1.5 text-[11px] text-zinc-500">
                      列数
                      <select
                        aria-label="SmartList 列数"
                        value={currentPreset.modules.smartlists.columns ?? 2}
                        onChange={(e) =>
                          updateCurrentPreset((p) => ({
                            ...p,
                            modules: {
                              ...p.modules,
                              smartlists: {
                                ...p.modules.smartlists,
                                columns: Number(e.target.value),
                              },
                            },
                          }))
                        }
                        className="rounded border border-zinc-200 bg-white px-1.5 py-0.5 text-xs dark:border-zinc-700 dark:bg-zinc-950"
                      >
                        {[1, 2, 3].map((n) => (
                          <option key={n} value={n}>
                            {n} 列
                          </option>
                        ))}
                      </select>
                    </label>
                    <label className="inline-flex items-center gap-1.5 text-xs text-zinc-600 dark:text-zinc-300">
                      <input
                        type="checkbox"
                        checked={currentPreset.modules.smartlists.enabled}
                        onChange={(e) =>
                          updateCurrentPreset((p) => ({
                            ...p,
                            modules: {
                              ...p.modules,
                              smartlists: {
                                ...p.modules.smartlists,
                                enabled: e.target.checked,
                              },
                            },
                          }))
                        }
                      />
                      启用
                    </label>
                  </div>
                </div>

                {currentPreset.modules.smartlists.enabled && (
                  <div className="space-y-2.5">
                    {(currentPreset.modules.smartlists.sections ?? []).map((sec, si) => (
                      <div
                        key={si}
                        className="grid grid-cols-1 gap-2 rounded-lg border border-zinc-200/80 bg-zinc-50/50 p-2.5 sm:grid-cols-[1.4fr_1fr_84px_auto] dark:border-zinc-800 dark:bg-zinc-950/50"
                      >
                        <select
                          aria-label={`选择第 ${si + 1} 个 SmartList`}
                          value={sec.smartlist_id}
                          onChange={(e) =>
                            updateSmartListSection(si, { smartlist_id: e.target.value })
                          }
                          className="rounded-md border border-zinc-200 bg-white px-2 py-1 text-xs outline-none dark:border-zinc-800 dark:bg-zinc-900"
                        >
                          {!smartLists.some((sl) => sl.id === sec.smartlist_id) && (
                            <option value={sec.smartlist_id}>
                              {sec.smartlist_id}（已删除）
                            </option>
                          )}
                          {smartLists.map((sl) => (
                            <option key={sl.id} value={sl.id}>
                              {sl.name} ({sl.item_count})
                            </option>
                          ))}
                        </select>
                        <input
                          type="text"
                          aria-label="自定义标题"
                          placeholder="留空使用视图原名"
                          value={sec.title ?? ""}
                          onChange={(e) => updateSmartListSection(si, { title: e.target.value })}
                          className="rounded-md border border-zinc-200 bg-white px-2 py-1 text-xs outline-none dark:border-zinc-800 dark:bg-zinc-900"
                        />
                        <input
                          type="number"
                          aria-label="展示条数上限"
                          min={1}
                          max={50}
                          value={sec.limit ?? 8}
                          onChange={(e) =>
                            updateSmartListSection(si, {
                              limit: Math.max(1, Math.min(50, Number(e.target.value) || 8)),
                            })
                          }
                          className="rounded-md border border-zinc-200 bg-white px-2 py-1 font-mono text-xs outline-none dark:border-zinc-800 dark:bg-zinc-900"
                        />
                        <button
                          type="button"
                          aria-label="移除固定视图"
                          onClick={() => removeSmartListSection(si)}
                          className="justify-self-end rounded-md p-1 text-zinc-400 hover:bg-red-50 hover:text-red-600 dark:hover:bg-red-950/40"
                        >
                          <Trash2 className="h-3.5 w-3.5" />
                        </button>
                      </div>
                    ))}

                    {smartLists.length === 0 ? (
                      <p className="text-xs text-zinc-400">
                        暂无 SmartList 视图；请先在主工作台左侧栏新建纯查询视图后再固定到此处。
                      </p>
                    ) : (
                      <button
                        type="button"
                        onClick={addSmartListSection}
                        className="inline-flex items-center gap-1.5 rounded-lg border border-dashed border-zinc-300 px-3 py-1.5 text-xs text-zinc-600 transition hover:border-zinc-500 hover:text-zinc-900 dark:border-zinc-700 dark:text-zinc-400 dark:hover:text-zinc-100"
                      >
                        <Plus className="h-3.5 w-3.5" />
                        固定一个 SmartList
                      </button>
                    )}
                  </div>
                )}
              </section>
            </div>
          )}

          {tab === "css" && currentPreset && (
            <div className="space-y-3">
              <div className="flex flex-wrap items-center justify-between gap-2 text-xs">
                <p className="text-zinc-500 dark:text-zinc-400">
                  仅在访问 <code className="font-mono">/start</code> 且激活预设{" "}
                  <code className="font-mono">{currentPreset.id}</code> 时挂载，离开页面立即卸载；禁止{" "}
                  <code className="font-mono">@import</code> 与危险表达式。
                </p>
                <button
                  type="button"
                  onClick={() =>
                    updateCurrentPreset((p) => ({
                      ...p,
                      custom_css: p.custom_css ? `${p.custom_css}\n\n${CSS_SNIPPET}` : CSS_SNIPPET,
                    }))
                  }
                  className="rounded-md border border-zinc-200 px-2 py-1 text-[11px] text-zinc-600 hover:bg-zinc-100 dark:border-zinc-700 dark:text-zinc-300 dark:hover:bg-zinc-800"
                >
                  插入变量示例
                </button>
              </div>
              <textarea
                aria-label="启动页自定义 CSS"
                rows={12}
                value={currentPreset.custom_css ?? ""}
                onChange={(e) =>
                  updateCurrentPreset((p) => ({ ...p, custom_css: e.target.value }))
                }
                placeholder={CSS_SNIPPET}
                className="w-full rounded-xl border border-zinc-200 bg-zinc-50/60 p-3 font-mono text-xs leading-relaxed outline-none focus:border-zinc-500 dark:border-zinc-800 dark:bg-zinc-950"
              />
              <div className="rounded-lg border border-zinc-200/80 bg-zinc-50/70 px-3 py-2 font-mono text-[11px] text-zinc-500 dark:border-zinc-800 dark:bg-zinc-950/60 dark:text-zinc-400">
                可用挂载点：.mh-start-page · .mh-start-search · .mh-start-links · .mh-start-smartlists ·
                变量：--mh-start-max-width
              </div>
            </div>
          )}

          {tab === "json" && (
            <div className="space-y-3">
              <div className="flex items-center justify-between gap-2 text-xs text-zinc-500">
                <span>与服务端 REST API（GET/PUT /api/v1/start-page）完全一致的 JSON 配置：</span>
                <button
                  type="button"
                  onClick={() => {
                    try {
                      const parsed = JSON.parse(rawJSON);
                      setRawJSON(JSON.stringify(parsed, null, 2));
                      setErrorMsg("");
                    } catch (e) {
                      setErrorMsg(`JSON 语法错误：${e instanceof Error ? e.message : String(e)}`);
                    }
                  }}
                  className="rounded-md border border-zinc-200 px-2 py-1 text-[11px] text-zinc-600 hover:bg-zinc-100 dark:border-zinc-700 dark:text-zinc-300 dark:hover:bg-zinc-800"
                >
                  格式化 JSON
                </button>
              </div>
              <textarea
                aria-label="启动页原始 JSON 配置"
                rows={18}
                value={rawJSON}
                onChange={(e) => setRawJSON(e.target.value)}
                className="w-full rounded-xl border border-zinc-200 bg-zinc-50/60 p-3 font-mono text-xs leading-relaxed outline-none focus:border-zinc-500 dark:border-zinc-800 dark:bg-zinc-950"
              />
            </div>
          )}
        </div>

        <div className="flex shrink-0 flex-wrap items-center justify-between gap-2 border-t border-zinc-200 bg-zinc-50/70 px-4 py-3 sm:px-5 dark:border-zinc-800 dark:bg-zinc-950/70">
          <div className="min-w-0 flex-1">
            {errorMsg && (
              <p role="alert" className="text-xs text-red-600 dark:text-red-400">
                {errorMsg}
              </p>
            )}
          </div>
          <div className="flex items-center gap-2">
            <button
              type="button"
              onClick={onClose}
              className="rounded-lg border border-zinc-200 px-3 py-1.5 text-xs font-medium text-zinc-700 transition hover:bg-zinc-100 dark:border-zinc-700 dark:text-zinc-300 dark:hover:bg-zinc-800"
            >
              取消
            </button>
            <button
              type="button"
              disabled={saveMutation.isPending}
              onClick={handleSave}
              className="rounded-lg bg-zinc-900 px-4 py-1.5 text-xs font-medium text-white transition hover:bg-zinc-800 disabled:opacity-50 dark:bg-zinc-100 dark:text-zinc-900 dark:hover:bg-zinc-200"
            >
              {saveMutation.isPending ? "保存中…" : "保存启动页配置"}
            </button>
          </div>
        </div>
      </div>
    </div>
  );
}
