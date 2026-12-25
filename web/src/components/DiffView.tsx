import { ArrowRight, Folder, FolderOpen, Lock } from "lucide-react";
import { computeDiffSubtreeCount, kindLabel, platformLabel } from "../lib/format";
import type {
  DiffFolderNodeDTO,
  ItemMoveGroupDTO,
  PlanDiffDTO,
  PlanDiffSummaryDTO,
  TagChangeDTO,
} from "../lib/types";

const CHANGE_BADGE: Record<string, { label: string; cls: string }> = {
  added: {
    label: "新增",
    cls: "border-emerald-300 bg-emerald-50 text-emerald-700 dark:border-emerald-800 dark:bg-emerald-950/50 dark:text-emerald-300",
  },
  created: {
    label: "新建",
    cls: "border-emerald-300 bg-emerald-50 text-emerald-700 dark:border-emerald-800 dark:bg-emerald-950/50 dark:text-emerald-300",
  },
  removed: {
    label: "删除",
    cls: "border-red-300 bg-red-50 text-red-700 dark:border-red-800 dark:bg-red-950/50 dark:text-red-300",
  },
  deleted: {
    label: "删除",
    cls: "border-red-300 bg-red-50 text-red-700 dark:border-red-800 dark:bg-red-950/50 dark:text-red-300",
  },
  promoted: {
    label: "升格",
    cls: "border-emerald-300 bg-emerald-50 text-emerald-700 dark:border-emerald-800 dark:bg-emerald-950/50 dark:text-emerald-300",
  },
  merged: {
    label: "合并",
    cls: "border-sky-300 bg-sky-50 text-sky-700 dark:border-sky-800 dark:bg-sky-950/50 dark:text-sky-300",
  },
  renamed: {
    label: "改名",
    cls: "border-amber-300 bg-amber-50 text-amber-800 dark:border-amber-800 dark:bg-amber-950/50 dark:text-amber-300",
  },
  moved: {
    label: "移动",
    cls: "border-amber-300 bg-amber-50 text-amber-800 dark:border-amber-800 dark:bg-amber-950/50 dark:text-amber-300",
  },
  updated: {
    label: "更新",
    cls: "border-amber-300 bg-amber-50 text-amber-800 dark:border-amber-800 dark:bg-amber-950/50 dark:text-amber-300",
  },
};

export function DiffSummaryCards({ summary }: { summary: PlanDiffSummaryDTO }) {
  const stats = [
    {
      label: "文件夹变更",
      value: `+${summary.folders_created} / ~${summary.folders_updated} / -${summary.folders_deleted}`,
    },
    {
      label: "标签升格 / 合并",
      value: `↑${summary.tags_promoted} / ⇄${summary.tags_merged}`,
    },
    {
      label: "标签新建 / 删除",
      value: `+${summary.tags_created} / ~${summary.tags_updated} / -${summary.tags_deleted}`,
    },
    {
      label: "条目搬迁 / 改标",
      value: `${summary.items_moved} / ${summary.items_retagged}`,
    },
  ];

  return (
    <div className="grid grid-cols-2 gap-3 lg:grid-cols-4">
      {stats.map((s) => (
        <div
          key={s.label}
          className="rounded-lg border border-zinc-200 bg-white px-3.5 py-2.5 dark:border-zinc-800 dark:bg-zinc-900"
        >
          <div className="text-[11px] text-zinc-500 dark:text-zinc-400">{s.label}</div>
          <div className="mt-1 font-mono text-sm font-semibold tabular-nums text-zinc-900 dark:text-zinc-100">
            {s.value}
          </div>
        </div>
      ))}
    </div>
  );
}

function FolderDiffTreeList({ nodes, depth = 0 }: { nodes?: DiffFolderNodeDTO[] | null; depth?: number }) {
  if (!nodes || nodes.length === 0) {
    if (depth === 0) {
      return <p className="py-4 text-center text-xs text-zinc-400">暂无文件夹</p>;
    }
    return null;
  }

  return (
    <ul
      className={
        depth === 0
          ? "space-y-0.5"
          : "mt-0.5 ml-3.5 space-y-0.5 border-l border-zinc-200/90 pl-3 dark:border-zinc-800"
      }
    >
      {nodes.map((node) => {
        const badge = node.change ? CHANGE_BADGE[node.change] : undefined;
        const hasChildren = Boolean(node.children && node.children.length > 0);
        const directCount = node.item_count ?? 0;
        const displayCount = hasChildren ? computeDiffSubtreeCount(node) : directCount;
        const countTitle = hasChildren
          ? directCount > 0
            ? `子树共 ${displayCount} 条（本目录直属 ${directCount} 条）`
            : `子树共 ${displayCount} 条`
          : `本目录 ${directCount} 条`;

        const rowTone =
          node.change === "added"
            ? "border-l-2 border-emerald-500 bg-emerald-50/40 dark:border-emerald-500/80 dark:bg-emerald-950/20"
            : node.change === "removed"
              ? "border-l-2 border-red-400 bg-red-50/35 line-through opacity-75 dark:border-red-500/70 dark:bg-red-950/20"
              : node.change === "moved" || node.change === "renamed"
                ? "border-l-2 border-amber-400 bg-amber-50/25 dark:border-amber-500/70 dark:bg-amber-950/15"
                : node.change
                  ? "border-l-2 border-amber-300/70 dark:border-amber-600/50"
                  : "border-l-2 border-transparent";

        return (
          <li key={`${node.id}-${node.name}`}>
            <div
              className={`flex items-center justify-between gap-2 rounded-r-md py-1 pr-2 pl-2 text-xs ${rowTone}`}
            >
              <div className="flex min-w-0 items-center gap-1.5">
                {hasChildren ? (
                  <FolderOpen className="h-3.5 w-3.5 shrink-0 text-zinc-500 dark:text-zinc-400" />
                ) : (
                  <Folder className="h-3.5 w-3.5 shrink-0 text-zinc-400 dark:text-zinc-500" />
                )}
                <span
                  className={`truncate ${
                    hasChildren
                      ? "font-medium text-zinc-900 dark:text-zinc-100"
                      : "text-zinc-700 dark:text-zinc-300"
                  }`}
                >
                  {node.name}
                </span>
                {node.is_private && <Lock className="h-3 w-3 shrink-0 text-zinc-400" />}
                {badge && (
                  <span
                    className={`inline-flex shrink-0 items-center whitespace-nowrap rounded border px-1.5 py-0 text-[10px] leading-4 ${badge.cls}`}
                  >
                    {badge.label}
                  </span>
                )}
              </div>
              <span
                title={countTitle}
                className={`shrink-0 whitespace-nowrap font-mono text-[11px] tabular-nums ${
                  hasChildren
                    ? "font-medium text-zinc-500 dark:text-zinc-400"
                    : "text-zinc-400 dark:text-zinc-500"
                }`}
              >
                {displayCount}
                {hasChildren && directCount > 0 && directCount !== displayCount && (
                  <span className="ml-1 text-[10px] font-normal text-zinc-400 dark:text-zinc-500">
                    (直属 {directCount})
                  </span>
                )}
              </span>
            </div>
            {hasChildren && (
              <FolderDiffTreeList nodes={node.children} depth={depth + 1} />
            )}
          </li>
        );
      })}
    </ul>
  );
}

export function SideBySideTreeDiff({
  beforeTree,
  afterTree,
  beforeLabel = "变更前文件夹树",
  afterLabel = "变更后文件夹树",
}: {
  beforeTree?: DiffFolderNodeDTO[] | null;
  afterTree?: DiffFolderNodeDTO[] | null;
  beforeLabel?: string;
  afterLabel?: string;
}) {
  return (
    <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
      <div className="rounded-xl border border-zinc-200 bg-white p-4 dark:border-zinc-800 dark:bg-zinc-900">
        <h3 className="mb-3 text-xs font-medium text-zinc-500 dark:text-zinc-400">{beforeLabel}</h3>
        <FolderDiffTreeList nodes={beforeTree} />
      </div>
      <div className="rounded-xl border border-zinc-200 bg-white p-4 dark:border-zinc-800 dark:bg-zinc-900">
        <h3 className="mb-3 text-xs font-medium text-zinc-500 dark:text-zinc-400">{afterLabel}</h3>
        <FolderDiffTreeList nodes={afterTree} />
      </div>
    </div>
  );
}

export function TagChangesTable({ changes }: { changes?: TagChangeDTO[] | null }) {
  const list = changes ?? [];
  return (
    <div className="rounded-xl border border-zinc-200 bg-white dark:border-zinc-800 dark:bg-zinc-900">
      <div className="border-b border-zinc-100 px-4 py-3 dark:border-zinc-800">
        <h3 className="text-xs font-medium text-zinc-700 dark:text-zinc-300">
          标签变化明细（<span className="font-mono tabular-nums">{list.length}</span>）
        </h3>
      </div>
      {list.length === 0 ? (
        <p className="px-4 py-6 text-center text-xs text-zinc-400">本次变更无标签调整</p>
      ) : (
        <div className="overflow-x-auto">
          <table className="w-full text-left text-xs">
            <thead>
              <tr className="border-b border-zinc-100 text-[11px] text-zinc-500 dark:border-zinc-800 dark:text-zinc-400">
                <th className="w-px whitespace-nowrap px-4 py-2 font-medium">操作</th>
                <th className="whitespace-nowrap px-4 py-2 font-medium">标签</th>
                <th className="whitespace-nowrap px-4 py-2 font-medium">说明 / 目标</th>
                <th className="w-px whitespace-nowrap px-4 py-2 text-right font-medium">影响条目</th>
              </tr>
            </thead>
            <tbody className="divide-y divide-zinc-100 dark:divide-zinc-800/80">
              {list.map((tc, idx) => {
                const badge = CHANGE_BADGE[tc.action] ?? {
                  label: tc.action,
                  cls: "border-zinc-200 bg-zinc-100 text-zinc-600",
                };
                return (
                  <tr key={`${tc.id}-${idx}`}>
                    <td className="w-px whitespace-nowrap px-4 py-2.5 align-top">
                      <span
                        className={`inline-flex shrink-0 items-center whitespace-nowrap rounded border px-1.5 py-0.5 text-[10px] font-medium ${badge.cls}`}
                      >
                        {badge.label}
                      </span>
                    </td>
                    <td className="px-4 py-2.5 align-top">
                      <span className="font-mono text-zinc-900 dark:text-zinc-100">{tc.name}</span>
                    </td>
                    <td className="px-4 py-2.5 align-top text-zinc-600 dark:text-zinc-400">
                      {tc.action === "merged" && tc.into_name && (
                        <span className="inline-flex flex-wrap items-center gap-1">
                          合并至 <code className="font-mono text-zinc-900 dark:text-zinc-100">{tc.into_name}</code>
                          {tc.add_as_alias && <span className="text-[11px] text-zinc-400">（保留原名为别名）</span>}
                        </span>
                      )}
                      {tc.action === "promoted" && (
                        <span>
                          {tc.old_status || "draft"} → {tc.new_status || "formal"}
                        </span>
                      )}
                      {tc.details && tc.details.length > 0 && (
                        <span className="ml-1 text-[11px] text-zinc-500">{tc.details.join("；")}</span>
                      )}
                      {tc.action !== "merged" && tc.action !== "promoted" && (!tc.details || tc.details.length === 0) && "—"}
                    </td>
                    <td className="w-px whitespace-nowrap px-4 py-2.5 text-right align-top font-mono tabular-nums text-zinc-600 dark:text-zinc-400">
                      {tc.affected_items ?? "—"}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      )}
    </div>
  );
}

export function ItemMoveGroups({ groups }: { groups?: ItemMoveGroupDTO[] | null }) {
  const list = groups ?? [];
  return (
    <div className="rounded-xl border border-zinc-200 bg-white dark:border-zinc-800 dark:bg-zinc-900">
      <div className="border-b border-zinc-100 px-4 py-3 dark:border-zinc-800">
        <h3 className="text-xs font-medium text-zinc-700 dark:text-zinc-300">
          条目搬迁分组与样本抽查（<span className="font-mono tabular-nums">{list.length}</span> 组）
        </h3>
      </div>
      {list.length === 0 ? (
        <p className="px-4 py-6 text-center text-xs text-zinc-400">本次变更无条目文件夹搬迁</p>
      ) : (
        <div className="divide-y divide-zinc-100 dark:divide-zinc-800/80">
          {list.map((g, idx) => (
            <div key={`${g.from_folder_path}-${g.to_folder_path}-${idx}`} className="p-4">
              <div className="flex flex-wrap items-center justify-between gap-2">
                <div className="flex items-center gap-2 text-xs font-medium text-zinc-900 dark:text-zinc-100">
                  <span className="rounded bg-zinc-100 px-2 py-0.5 dark:bg-zinc-800">
                    {g.from_folder_path || "Inbox"}
                  </span>
                  <ArrowRight className="h-3.5 w-3.5 text-zinc-400" />
                  <span className="rounded bg-zinc-900 px-2 py-0.5 text-white dark:bg-zinc-100 dark:text-zinc-900">
                    {g.to_folder_path || "Inbox"}
                  </span>
                </div>
                <span className="shrink-0 whitespace-nowrap font-mono text-xs font-semibold tabular-nums text-zinc-600 dark:text-zinc-300">
                  {g.count} 条
                </span>
              </div>
              {g.samples && g.samples.length > 0 && (
                <ul className="mt-2.5 space-y-1">
                  {g.samples.map((smp) => (
                    <li
                      key={smp.item_id}
                      className="flex items-center justify-between gap-2 text-xs text-zinc-600 dark:text-zinc-400"
                    >
                      <span className="truncate">{smp.title}</span>
                      <span className="shrink-0 whitespace-nowrap font-mono text-[10px] text-zinc-400">
                        {platformLabel(smp.platform)} · {kindLabel(smp.kind)}
                      </span>
                    </li>
                  ))}
                </ul>
              )}
            </div>
          ))}
        </div>
      )}
    </div>
  );
}

export function PlanDiffBody({
  diff,
  beforeLabel,
  afterLabel,
}: {
  diff: PlanDiffDTO;
  beforeLabel?: string;
  afterLabel?: string;
}) {
  return (
    <div className="space-y-5">
      <DiffSummaryCards summary={diff.summary} />
      <SideBySideTreeDiff
        beforeTree={diff.before_tree}
        afterTree={diff.after_tree}
        beforeLabel={beforeLabel}
        afterLabel={afterLabel}
      />
      <TagChangesTable changes={diff.tag_changes} />
      <ItemMoveGroups groups={diff.item_moves} />
      {diff.item_retag_samples && diff.item_retag_samples.length > 0 && (
        <div className="rounded-xl border border-zinc-200 bg-white dark:border-zinc-800 dark:bg-zinc-900">
          <div className="border-b border-zinc-100 px-4 py-3 dark:border-zinc-800">
            <h3 className="text-xs font-medium text-zinc-700 dark:text-zinc-300">
              条目改标抽样（<span className="font-mono tabular-nums">{diff.item_retag_samples.length}</span>）
            </h3>
          </div>
          <ul className="divide-y divide-zinc-100 dark:divide-zinc-800/80">
            {diff.item_retag_samples.map((rs) => (
              <li key={rs.item_id} className="flex flex-wrap items-center justify-between gap-2 px-4 py-2.5 text-xs">
                <span className="truncate text-zinc-800 dark:text-zinc-200">{rs.title}</span>
                <div className="flex flex-wrap items-center gap-1 font-mono text-[11px]">
                  {(rs.added_tags ?? []).map((t) => (
                    <span
                      key={`+${t}`}
                      className="inline-flex shrink-0 items-center whitespace-nowrap rounded bg-emerald-50 px-1.5 py-0.5 text-emerald-700 dark:bg-emerald-950/50 dark:text-emerald-300"
                    >
                      +{t}
                    </span>
                  ))}
                  {(rs.removed_tags ?? []).map((t) => (
                    <span
                      key={`-${t}`}
                      className="inline-flex shrink-0 items-center whitespace-nowrap rounded bg-red-50 px-1.5 py-0.5 text-red-700 line-through dark:bg-red-950/50 dark:text-red-300"
                    >
                      -{t}
                    </span>
                  ))}
                </div>
              </li>
            ))}
          </ul>
        </div>
      )}
    </div>
  );
}
