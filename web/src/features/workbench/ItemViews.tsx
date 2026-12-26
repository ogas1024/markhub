import { useState, type DragEvent, type MouseEvent } from "react";
import {
  Archive,
  ExternalLink,
  FileText,
  Film,
  Folder,
  GitBranch,
  Globe,
  Inbox,
  RotateCcw,
  Star,
  Trash2,
  User,
} from "lucide-react";
import { HighlightedMatches } from "../../components/HighlightedSnippet";
import { TagBadge } from "../../components/TagBadge";
import { attachDragCountBadge, writeDragPayload } from "../../lib/dnd";
import {
  formatCompactNumber,
  formatDateShort,
  formatDisplayUrl,
  formatDuration,
  formatRelativeDate,
  kindLabel,
  metaBoolean,
  metaNumber,
  metaString,
  safeExternalHref,
} from "../../lib/format";
import {
  buildThumbnailUrl,
  isIconThumbnail,
  triggerMissingThumbnailRefresh,
} from "../../lib/thumbnail";
import type { ItemDTO, ViewMode } from "../../lib/types";

function ItemDisplayUrl({
  item,
  className = "",
}: {
  item: ItemDTO;
  className?: string;
}) {
  const displayUrl = formatDisplayUrl(item.url);
  const href = safeExternalHref(item.url);
  if (!displayUrl) return null;

  const baseClass =
    "block w-fit max-w-full truncate font-mono text-[11px] text-zinc-400 dark:text-zinc-500";

  if (!href) {
    return (
      <span title={item.url} className={`${baseClass} ${className}`.trim()}>
        {displayUrl}
      </span>
    );
  }

  return (
    <a
      href={href}
      target="_blank"
      rel="noopener noreferrer"
      title={item.url}
      onClick={(e) => {
        e.stopPropagation();
        triggerMissingThumbnailRefresh(item);
      }}
      className={`${baseClass} transition hover:text-zinc-700 hover:underline focus-visible:text-zinc-700 focus-visible:underline focus-visible:outline-none dark:hover:text-zinc-200 dark:focus-visible:text-zinc-200 ${className}`.trim()}
    >
      {displayUrl}
    </a>
  );
}

function FolderBadge({
  item,
  onClickFolder,
  className = "",
}: {
  item: Pick<ItemDTO, "folder_id" | "folder_name">;
  onClickFolder?: (folderId: string | null) => void;
  className?: string;
}) {
  const hasFolder = Boolean(item.folder_name);
  const canFilterFolder = Boolean(onClickFolder && item.folder_id && item.folder_name);
  const canFilterInbox = Boolean(onClickFolder && !item.folder_id && !item.folder_name);

  if (hasFolder) {
    const baseClass =
      "inline-flex max-w-full items-center gap-1 rounded-md border border-zinc-200/80 bg-zinc-100/90 px-1.5 py-0 text-[11px] leading-5 text-zinc-700 dark:border-zinc-700/80 dark:bg-zinc-800/90 dark:text-zinc-200";
    const interactiveClass =
      "cursor-pointer transition hover:border-zinc-300 hover:bg-zinc-200/80 hover:text-zinc-950 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-zinc-400/70 dark:hover:border-zinc-600 dark:hover:bg-zinc-700 dark:hover:text-zinc-50 dark:focus-visible:ring-zinc-500/70";

    if (canFilterFolder && onClickFolder && item.folder_id) {
      const folderId = item.folder_id;
      return (
        <button
          type="button"
          title={`筛选文件夹：${item.folder_name}`}
          onClick={(e) => {
            e.stopPropagation();
            onClickFolder(folderId);
          }}
          className={`${baseClass} ${interactiveClass} ${className}`.trim()}
        >
          <Folder className="h-2.5 w-2.5 shrink-0" aria-hidden="true" />
          <span className="truncate">{item.folder_name}</span>
        </button>
      );
    }

    return (
      <span title={item.folder_name} className={`${baseClass} ${className}`.trim()}>
        <Folder className="h-2.5 w-2.5 shrink-0" aria-hidden="true" />
        <span className="truncate">{item.folder_name}</span>
      </span>
    );
  }

  const inboxBaseClass =
    "inline-flex max-w-full items-center gap-1 rounded-md border border-dashed border-zinc-200/90 bg-zinc-50/90 px-1.5 py-0 text-[11px] leading-5 text-zinc-500 dark:border-zinc-700/70 dark:bg-zinc-800/40 dark:text-zinc-400";
  const inboxInteractiveClass =
    "cursor-pointer transition hover:border-zinc-300 hover:bg-zinc-100 hover:text-zinc-800 focus-visible:outline-none focus-visible:ring-2 focus-visible:ring-zinc-400/70 dark:hover:border-zinc-600 dark:hover:bg-zinc-800 dark:hover:text-zinc-200 dark:focus-visible:ring-zinc-500/70";

  if (canFilterInbox && onClickFolder) {
    return (
      <button
        type="button"
        title="筛选收件箱 (Inbox)"
        onClick={(e) => {
          e.stopPropagation();
          onClickFolder(null);
        }}
        className={`${inboxBaseClass} ${inboxInteractiveClass} ${className}`.trim()}
      >
        <Inbox className="h-2.5 w-2.5 shrink-0" aria-hidden="true" />
        <span>Inbox</span>
      </button>
    );
  }

  return (
    <span className={`${inboxBaseClass} ${className}`.trim()}>
      <Inbox className="h-2.5 w-2.5 shrink-0" aria-hidden="true" />
      <span>Inbox</span>
    </span>
  );
}

function ItemThumb({
  item,
  className,
  variant = "list",
}: {
  item: ItemDTO;
  className: string;
  variant?: "list" | "card" | "table";
}) {
  const thumbUrl = buildThumbnailUrl(item);
  const [failedUrl, setFailedUrl] = useState<string | null>(null);
  const failed = failedUrl === thumbUrl;

  if (!item.thumbnail_path || failed) {
    const Icon =
      item.kind === "video"
        ? Film
        : item.kind === "repo"
          ? GitBranch
          : item.kind === "account"
            ? User
            : Globe;
    const iconSize = variant === "table" ? "h-3.5 w-3.5" : "h-4 w-4";
    return (
      <div
        className={`flex items-center justify-center bg-zinc-100 text-zinc-400 dark:bg-zinc-800/80 dark:text-zinc-500 ${className}`}
      >
        <Icon className={iconSize} />
      </div>
    );
  }

  if (isIconThumbnail(item)) {
    if (variant === "card") {
      return (
        <div
          className={`flex items-center justify-center bg-zinc-100/80 dark:bg-zinc-900/80 ${className}`}
        >
          <div className="flex h-14 w-14 items-center justify-center rounded-xl border border-zinc-200/80 bg-white p-2.5 shadow-2xs dark:border-zinc-800 dark:bg-zinc-950">
            <img
              src={thumbUrl}
              alt=""
              loading="lazy"
              onError={() => setFailedUrl(thumbUrl)}
              className="max-h-full max-w-full object-contain"
            />
          </div>
        </div>
      );
    }

    return (
      <div
        className={`flex items-center justify-center bg-zinc-100/85 p-1 dark:bg-zinc-800/80 ${className}`}
      >
        <img
          src={thumbUrl}
          alt=""
          loading="lazy"
          onError={() => setFailedUrl(thumbUrl)}
          className="max-h-full max-w-full rounded-xs object-contain"
        />
      </div>
    );
  }

  return (
    <img
      src={thumbUrl}
      alt=""
      loading="lazy"
      onError={() => setFailedUrl(thumbUrl)}
      className={`object-cover ${className}`}
    />
  );
}

interface ItemViewsProps {
  items: ItemDTO[];
  viewMode: ViewMode;
  selectedItemId?: string;
  contextMenuItemId?: string;
  selectedIds: Set<string>;
  draggingItemIds?: Set<string>;
  onToggleSelectId: (id: string) => void;
  onSelectItem: (item: ItemDTO) => void;
  onItemContextMenu?: (item: ItemDTO, event: MouseEvent) => void;
  onItemDragStart?: (itemIds: string[]) => void;
  onItemDragEnd?: () => void;
  onClickFolder?: (folderId: string | null) => void;
  onClickTag: (tagId: string) => void;
  isTrash?: boolean;
  onRestoreItem?: (item: ItemDTO) => void;
  onPurgeItem?: (item: ItemDTO) => void;
}

export function ItemViews({
  items,
  viewMode,
  selectedItemId,
  contextMenuItemId,
  selectedIds,
  draggingItemIds,
  onToggleSelectId,
  onSelectItem,
  onItemContextMenu,
  onItemDragStart,
  onItemDragEnd,
  onClickFolder,
  onClickTag,
  isTrash = false,
  onRestoreItem,
  onPurgeItem,
}: ItemViewsProps) {
  const createItemDragProps = (item: ItemDTO) => {
    if (isTrash) {
      return { "data-item-id": item.id };
    }
    return {
      "data-item-id": item.id,
      draggable: true,
      onDragStart: (e: DragEvent<HTMLElement>) => {
        const target = e.target as HTMLElement | null;
        if (target?.closest("a, button, input, textarea, select")) {
          return;
        }
        const selectionText = window.getSelection?.()?.toString().trim();
        if (selectionText && selectionText.length > 0) {
          return;
        }
        const draggedIds =
          selectedIds.size > 1 && selectedIds.has(item.id)
            ? Array.from(selectedIds)
            : [item.id];
        writeDragPayload(e.dataTransfer, { kind: "items", itemIds: draggedIds });
        if (draggedIds.length > 1) {
          attachDragCountBadge(e.dataTransfer, `移动 ${draggedIds.length} 个条目`);
        }
        onItemDragStart?.(draggedIds);
      },
      onDragEnd: () => {
        onItemDragEnd?.();
      },
    };
  };
  if (items.length === 0) {
    return (
      <div className="flex flex-col items-center justify-center rounded-xl border border-zinc-200 bg-white px-6 py-16 text-center dark:border-zinc-800 dark:bg-zinc-900">
        <p className="text-sm font-medium text-zinc-700 dark:text-zinc-300">
          {isTrash ? "回收站为空" : "当前筛选条件下暂无条目"}
        </p>
        <p className="mt-1 text-xs text-zinc-400">
          {isTrash
            ? "软删除的条目会暂存在此，可随时还原或彻底清除。"
            : "点击右上角「保存链接」或前往「导入与墓碑」批量导入存量书签。"}
        </p>
      </div>
    );
  }

  if (viewMode === "card") {
    return (
      <div className="grid grid-cols-1 gap-3.5 sm:grid-cols-2 xl:grid-cols-3">
        {items.map((item) => {
          const active = item.id === selectedItemId;
          const menuOpen = item.id === contextMenuItemId;
          const duration = formatDuration(metaNumber(item.meta, "duration"));
          const uploader = metaString(item.meta, "uploader") || metaString(item.meta, "nickname");
          const isInvalid = metaBoolean(item.meta, "is_invalid");
          const href = safeExternalHref(item.url);

          const isDragging = Boolean(draggingItemIds?.has(item.id));

          return (
            <article
              key={item.id}
              {...createItemDragProps(item)}
              onClick={() => onSelectItem(item)}
              onContextMenu={onItemContextMenu ? (e) => onItemContextMenu(item, e) : undefined}
              className={`group flex cursor-pointer flex-col overflow-hidden rounded-xl border bg-white transition dark:bg-zinc-900 ${
                isDragging ? "opacity-50" : ""
              } ${
                active
                  ? "border-zinc-900 ring-1 ring-zinc-900/10 dark:border-zinc-300 dark:ring-zinc-100/15"
                  : menuOpen
                    ? "border-zinc-400 ring-1 ring-zinc-400/25 dark:border-zinc-600 dark:ring-zinc-500/25"
                    : "border-zinc-200 hover:border-zinc-300 dark:border-zinc-800 dark:hover:border-zinc-700"
              }`}
            >
              <div className="relative aspect-video w-full overflow-hidden border-b border-zinc-100 bg-zinc-100 dark:border-zinc-800 dark:bg-zinc-950">
                <ItemThumb item={item} variant="card" className="h-full w-full" />
                {!isTrash && (
                  <label
                    onClick={(e) => e.stopPropagation()}
                    className="absolute top-2 left-2 inline-flex h-5 w-5 items-center justify-center rounded bg-white/85 shadow-xs backdrop-blur-xs dark:bg-zinc-900/85"
                  >
                    <input
                      type="checkbox"
                      aria-label={`选择条目 ${item.title}`}
                      checked={selectedIds.has(item.id)}
                      onChange={() => onToggleSelectId(item.id)}
                      className="rounded border-zinc-300"
                    />
                  </label>
                )}
                {isInvalid && (
                  <span className="absolute top-2 right-2 rounded bg-red-600/90 px-1.5 py-0.5 text-[10px] font-medium text-white">
                    原视频已失效
                  </span>
                )}
                {duration && (
                  <span className="absolute right-2 bottom-2 rounded bg-zinc-950/80 px-1.5 py-0.5 font-mono text-[10px] tabular-nums text-white">
                    {duration}
                  </span>
                )}
              </div>

              <div className="flex min-w-0 flex-1 flex-col p-3.5">
                <div className="flex items-start justify-between gap-2">
                  <h3 className="min-w-0 break-words line-clamp-2 text-sm font-medium leading-snug text-zinc-900 dark:text-zinc-100">
                    {item.title}
                  </h3>
                  {href && (
                    <a
                      href={href}
                      target="_blank"
                      rel="noopener noreferrer"
                      onClick={(e) => {
                        e.stopPropagation();
                        triggerMissingThumbnailRefresh(item);
                      }}
                      aria-label="打开原始链接"
                      className="shrink-0 rounded p-0.5 text-zinc-400 hover:text-zinc-900 dark:hover:text-zinc-100"
                    >
                      <ExternalLink className="h-3.5 w-3.5" />
                    </a>
                  )}
                </div>

                {uploader && (
                  <p className="mt-1 truncate text-[11px] text-zinc-500 dark:text-zinc-400">
                    {uploader}
                  </p>
                )}

                <div className="mt-2 flex flex-wrap items-center gap-1">
                  <FolderBadge item={item} onClickFolder={onClickFolder} />
                  {item.tags &&
                    item.tags.slice(0, 4).map((t) => (
                      <TagBadge
                        key={t.id}
                        tag={t}
                        compact
                        onClick={() => onClickTag(t.id)}
                      />
                    ))}
                  {item.tags && item.tags.length > 4 && (
                    <span className="font-mono text-[10px] text-zinc-400 dark:text-zinc-500">
                      +{item.tags.length - 4}
                    </span>
                  )}
                </div>

                <ItemDisplayUrl item={item} className="mt-1.5" />

                {item.ai_summary && (!item.matches || item.matches.length === 0) && (
                  <p className="mt-1.5 line-clamp-2 text-[11px] text-zinc-500 dark:text-zinc-400">
                    {item.ai_summary}
                  </p>
                )}

                <HighlightedMatches matches={item.matches} maxItems={2} />

                <div className="mt-auto flex items-center justify-between gap-2 pt-2.5 text-[10px] text-zinc-400">
                  {isTrash ? (
                    <div className="flex w-full items-center justify-end gap-1" onClick={(e) => e.stopPropagation()}>
                      {onRestoreItem && (
                        <button
                          type="button"
                          onClick={() => onRestoreItem(item)}
                          className="inline-flex items-center gap-1 rounded-md border border-zinc-200 px-2 py-0.5 text-[11px] text-zinc-700 transition hover:bg-zinc-100 dark:border-zinc-700 dark:text-zinc-200 dark:hover:bg-zinc-800"
                        >
                          <RotateCcw className="h-3 w-3" />
                          还原
                        </button>
                      )}
                      {onPurgeItem && (
                        <button
                          type="button"
                          onClick={() => onPurgeItem(item)}
                          className="inline-flex items-center gap-1 rounded-md border border-red-200 px-2 py-0.5 text-[11px] text-red-600 transition hover:bg-red-50 dark:border-red-900 dark:text-red-400 dark:hover:bg-red-950/40"
                        >
                          <Trash2 className="h-3 w-3" />
                          彻底清除
                        </button>
                      )}
                    </div>
                  ) : (
                    <>
                      <span className="font-mono tabular-nums">
                        {formatRelativeDate(item.source_created_at || item.created_at)}
                      </span>
                      {item.note && (
                        <span className="inline-flex items-center gap-1 text-zinc-500 dark:text-zinc-400">
                          <FileText className="h-3 w-3" />
                          有笔记
                        </span>
                      )}
                    </>
                  )}
                </div>
              </div>
            </article>
          );
        })}
      </div>
    );
  }

  if (viewMode === "table") {
    return (
      <div className="flex min-h-0 flex-1 flex-col rounded-xl border border-zinc-200 bg-white dark:border-zinc-800 dark:bg-zinc-900">
        <div className="min-h-0 flex-1 overflow-auto rounded-xl">
          <table className="w-full border-separate border-spacing-0 text-left text-xs">
            <thead className="sticky top-0 z-10 bg-zinc-50 dark:bg-zinc-900">
              <tr className="text-[11px] text-zinc-500 dark:text-zinc-400">
                {!isTrash && (
                  <th className="sticky top-0 z-10 w-8 border-b border-zinc-200 bg-zinc-50 px-3 py-2.5 dark:border-zinc-800 dark:bg-zinc-900" />
                )}
                <th className="sticky top-0 z-10 border-b border-zinc-200 bg-zinc-50 px-3 py-2.5 font-medium dark:border-zinc-800 dark:bg-zinc-900">
                  条目
                </th>
                <th className="sticky top-0 z-10 whitespace-nowrap border-b border-zinc-200 bg-zinc-50 px-3 py-2.5 font-medium dark:border-zinc-800 dark:bg-zinc-900">
                  文件夹
                </th>
                <th className="sticky top-0 z-10 border-b border-zinc-200 bg-zinc-50 px-3 py-2.5 font-medium dark:border-zinc-800 dark:bg-zinc-900">
                  标签
                </th>
                <th className="sticky top-0 z-10 whitespace-nowrap border-b border-zinc-200 bg-zinc-50 px-3 py-2.5 text-right font-medium dark:border-zinc-800 dark:bg-zinc-900">
                  {isTrash ? "操作" : "时间"}
                </th>
              </tr>
            </thead>
            <tbody className="[&>tr>td]:border-b [&>tr>td]:border-zinc-100 [&>tr:last-child>td]:border-b-0 dark:[&>tr>td]:border-zinc-800/80">
              {items.map((item) => {
                const active = item.id === selectedItemId;
                const menuOpen = item.id === contextMenuItemId;
                const archived = metaBoolean(item.meta, "archived");
                const href = safeExternalHref(item.url);

                const isDragging = Boolean(draggingItemIds?.has(item.id));

                return (
                  <tr
                    key={item.id}
                    {...createItemDragProps(item)}
                    onClick={() => onSelectItem(item)}
                    onContextMenu={onItemContextMenu ? (e) => onItemContextMenu(item, e) : undefined}
                    className={`cursor-pointer transition ${isDragging ? "opacity-50" : ""} ${
                      active
                        ? "bg-zinc-100/90 dark:bg-zinc-800/70"
                        : menuOpen
                          ? "bg-zinc-100/70 dark:bg-zinc-800/50"
                          : "hover:bg-zinc-50 dark:hover:bg-zinc-800/40"
                    }`}
                  >
                    {!isTrash && (
                      <td className="px-3 py-2.5 align-top" onClick={(e) => e.stopPropagation()}>
                        <input
                          type="checkbox"
                          aria-label={`选择条目 ${item.title}`}
                          checked={selectedIds.has(item.id)}
                          onChange={() => onToggleSelectId(item.id)}
                          className="mt-1 rounded border-zinc-300 dark:border-zinc-700"
                        />
                      </td>
                    )}
                    <td className="max-w-md px-3 py-2.5 align-top">
                      <div className="flex items-start gap-2.5">
                        <ItemThumb
                          item={item}
                          variant="table"
                          className="mt-0.5 h-7 w-9 shrink-0 rounded border border-zinc-200/70 dark:border-zinc-800"
                        />
                        <div className="min-w-0 flex-1">
                          <div className="flex items-center gap-1.5">
                            <span className="truncate text-[13px] font-medium text-zinc-900 dark:text-zinc-100">
                              {item.title}
                            </span>
                            {archived && (
                              <span className="inline-flex shrink-0 items-center gap-0.5 rounded border border-zinc-200 px-1 py-0 text-[10px] text-zinc-500 dark:border-zinc-700">
                                <Archive className="h-2.5 w-2.5" />
                                Archived
                              </span>
                            )}
                            {href && (
                              <a
                                href={href}
                                target="_blank"
                                rel="noopener noreferrer"
                                onClick={(e) => {
                                  e.stopPropagation();
                                  triggerMissingThumbnailRefresh(item);
                                }}
                                aria-label="打开原始链接"
                                className="shrink-0 text-zinc-400 opacity-70 transition hover:text-zinc-900 hover:opacity-100 dark:hover:text-zinc-100"
                              >
                                <ExternalLink className="h-3 w-3" />
                              </a>
                            )}
                          </div>
                          <ItemDisplayUrl item={item} className="mt-0.5" />
                          <HighlightedMatches matches={item.matches} maxItems={1} />
                        </div>
                      </div>
                    </td>
                    <td className="whitespace-nowrap px-3 py-2.5 align-top">
                      <FolderBadge
                        item={item}
                        onClickFolder={onClickFolder}
                        className="max-w-[12rem]"
                      />
                    </td>
                    <td className="px-3 py-2.5 align-top">
                      {item.tags && item.tags.length > 0 && (
                        <div className="flex flex-wrap items-center gap-1">
                          {item.tags.slice(0, 4).map((t) => (
                            <TagBadge
                              key={t.id}
                              tag={t}
                              compact
                              onClick={() => onClickTag(t.id)}
                            />
                          ))}
                          {item.tags.length > 4 && (
                            <span className="font-mono text-[10px] text-zinc-400">
                              +{item.tags.length - 4}
                            </span>
                          )}
                        </div>
                      )}
                    </td>
                    <td className="whitespace-nowrap px-3 py-2.5 text-right align-top">
                      {isTrash ? (
                        <div
                          className="inline-flex items-center justify-end gap-1"
                          onClick={(e) => e.stopPropagation()}
                        >
                          {onRestoreItem && (
                            <button
                              type="button"
                              onClick={() => onRestoreItem(item)}
                              className="inline-flex items-center gap-1 rounded-md border border-zinc-200 px-2 py-0.5 text-[11px] text-zinc-700 transition hover:bg-zinc-100 dark:border-zinc-700 dark:text-zinc-200 dark:hover:bg-zinc-800"
                            >
                              <RotateCcw className="h-3 w-3" />
                              还原
                            </button>
                          )}
                          {onPurgeItem && (
                            <button
                              type="button"
                              onClick={() => onPurgeItem(item)}
                              className="inline-flex items-center gap-1 rounded-md border border-red-200 px-2 py-0.5 text-[11px] text-red-600 transition hover:bg-red-50 dark:border-red-900 dark:text-red-400 dark:hover:bg-red-950/40"
                            >
                              <Trash2 className="h-3 w-3" />
                              彻底清除
                            </button>
                          )}
                        </div>
                      ) : (
                        <span className="font-mono text-[11px] tabular-nums text-zinc-400">
                          {formatDateShort(item.source_created_at || item.created_at)}
                        </span>
                      )}
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
      </div>
    );
  }

  // Default: compact, high-density list view
  return (
    <div className="divide-y divide-zinc-100 overflow-hidden rounded-xl border border-zinc-200 bg-white dark:divide-zinc-800/80 dark:border-zinc-800 dark:bg-zinc-900">
      {items.map((item) => {
        const active = item.id === selectedItemId;
        const menuOpen = item.id === contextMenuItemId;
        const href = safeExternalHref(item.url);
        const stars = metaNumber(item.meta, "stars");
        const lang = metaString(item.meta, "primary_language");
        const uploader = metaString(item.meta, "uploader") || metaString(item.meta, "nickname");
        const duration = formatDuration(metaNumber(item.meta, "duration"));

        const isDragging = Boolean(draggingItemIds?.has(item.id));

        return (
          <div
            key={item.id}
            {...createItemDragProps(item)}
            onClick={() => onSelectItem(item)}
            onContextMenu={onItemContextMenu ? (e) => onItemContextMenu(item, e) : undefined}
            className={`group flex cursor-pointer items-start gap-2.5 px-3 py-2.5 transition sm:gap-3 sm:px-4 sm:py-3 ${
              isDragging ? "opacity-50" : ""
            } ${
              active
                ? "bg-zinc-100/90 dark:bg-zinc-800/70"
                : menuOpen
                  ? "bg-zinc-100/70 dark:bg-zinc-800/50"
                  : "hover:bg-zinc-50 dark:hover:bg-zinc-800/35"
            }`}
          >
            {!isTrash && (
              <div className="pt-1" onClick={(e) => e.stopPropagation()}>
                <input
                  type="checkbox"
                  aria-label={`选择条目 ${item.title}`}
                  checked={selectedIds.has(item.id)}
                  onChange={() => onToggleSelectId(item.id)}
                  className="rounded border-zinc-300 dark:border-zinc-700"
                />
              </div>
            )}

            <ItemThumb
              item={item}
              variant="list"
              className="mt-0.5 h-9 w-12 shrink-0 rounded-md border border-zinc-200/70 sm:h-10 sm:w-14 dark:border-zinc-800"
            />

            <div className="min-w-0 flex-1">
              <div className="flex items-start justify-between gap-2">
                <div className="flex min-w-0 items-center gap-1.5">
                  <h3 className="truncate text-sm font-medium text-zinc-900 dark:text-zinc-100">
                    {item.title}
                  </h3>
                  {href && (
                    <a
                      href={href}
                      target="_blank"
                      rel="noopener noreferrer"
                      onClick={(e) => {
                        e.stopPropagation();
                        triggerMissingThumbnailRefresh(item);
                      }}
                      aria-label="打开原始链接"
                      className="shrink-0 text-zinc-400 opacity-70 transition hover:text-zinc-900 hover:opacity-100 dark:hover:text-zinc-100"
                    >
                      <ExternalLink className="h-3.5 w-3.5" />
                    </a>
                  )}
                </div>

                <div className="flex shrink-0 items-center gap-2 text-[11px] text-zinc-400">
                  {isTrash ? (
                    <div className="flex items-center gap-1" onClick={(e) => e.stopPropagation()}>
                      {onRestoreItem && (
                        <button
                          type="button"
                          onClick={() => onRestoreItem(item)}
                          className="inline-flex items-center gap-1 rounded-md border border-zinc-200 px-2 py-0.5 text-[11px] text-zinc-700 transition hover:bg-zinc-100 dark:border-zinc-700 dark:text-zinc-200 dark:hover:bg-zinc-800"
                        >
                          <RotateCcw className="h-3 w-3" />
                          还原
                        </button>
                      )}
                      {onPurgeItem && (
                        <button
                          type="button"
                          onClick={() => onPurgeItem(item)}
                          className="inline-flex items-center gap-1 rounded-md border border-red-200 px-2 py-0.5 text-[11px] text-red-600 transition hover:bg-red-50 dark:border-red-900 dark:text-red-400 dark:hover:bg-red-950/40"
                        >
                          <Trash2 className="h-3 w-3" />
                          彻底清除
                        </button>
                      )}
                    </div>
                  ) : (
                    <span className="font-mono tabular-nums">
                      {formatRelativeDate(item.source_created_at || item.created_at)}
                    </span>
                  )}
                </div>
              </div>

              <div className="mt-1.5 flex flex-wrap items-center gap-x-1.5 gap-y-1 text-[11px] text-zinc-500 dark:text-zinc-400">
                <FolderBadge item={item} onClickFolder={onClickFolder} />
                {item.tags &&
                  item.tags.map((t) => (
                    <TagBadge
                      key={t.id}
                      tag={t}
                      compact
                      onClick={() => onClickTag(t.id)}
                    />
                  ))}
                <span className="inline-flex min-w-0 flex-wrap items-center gap-x-2 gap-y-0.5 pl-0.5">
                  <span className="font-mono text-[10px] text-zinc-400 dark:text-zinc-500">
                    {kindLabel(item.kind)}
                  </span>
                  {uploader && (
                    <span className="max-w-[14rem] truncate">UP: {uploader}</span>
                  )}
                  {duration && <span className="font-mono tabular-nums">{duration}</span>}
                  {lang && <span className="font-mono">{lang}</span>}
                  {stars !== undefined && (
                    <span className="inline-flex items-center gap-0.5 font-mono tabular-nums">
                      <Star className="h-3 w-3" />
                      {formatCompactNumber(stars)}
                    </span>
                  )}
                  {item.note && (
                    <span className="inline-flex items-center gap-0.5 text-[10px] text-zinc-500 dark:text-zinc-400">
                      <FileText className="h-2.5 w-2.5" />
                      笔记
                    </span>
                  )}
                </span>
              </div>

              <ItemDisplayUrl item={item} className="mt-1" />

              {item.ai_summary && (!item.matches || item.matches.length === 0) && (
                <p className="mt-1.5 line-clamp-1 text-xs text-zinc-500 dark:text-zinc-400">
                  {item.ai_summary}
                </p>
              )}

              <HighlightedMatches matches={item.matches} maxItems={2} />
            </div>
          </div>
        );
      })}
    </div>
  );
}
