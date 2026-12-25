import type { FolderTreeNodeDTO } from "./types";

export const MARKHUB_DND_MIME = "application/x-markhub-dnd";

export type DragPayload =
  | {
      kind: "folder";
      folderId: string;
      folderName: string;
    }
  | {
      kind: "items";
      itemIds: string[];
    };

export type FolderDropPosition = "before" | "inside" | "after";

export type FolderDropIntent =
  | { type: "inside"; targetId: string }
  | { type: "before"; targetId: string }
  | { type: "after"; targetId: string }
  | { type: "root" };

export interface FolderReorderPlan {
  parentId: string | null;
  orderedIds: string[];
}

export function writeDragPayload(
  dt: DataTransfer | null | undefined,
  payload: DragPayload,
): void {
  if (!dt) return;
  try {
    dt.effectAllowed = "move";
    const serialized = JSON.stringify(payload);
    dt.setData(MARKHUB_DND_MIME, serialized);
    // Firefox/Zen requires at least one standard MIME type to initiate drag.
    dt.setData(
      "text/plain",
      payload.kind === "folder" ? payload.folderName : `items:${payload.itemIds.join(",")}`,
    );
  } catch {
    // Ignore restricted/synthetic DataTransfer implementations.
  }
}

export function readDragPayload(
  dt: DataTransfer | null | undefined,
  fallback: DragPayload | null,
): DragPayload | null {
  if (dt) {
    try {
      const raw = dt.getData(MARKHUB_DND_MIME);
      if (raw) {
        const parsed = JSON.parse(raw) as Partial<DragPayload>;
        if (
          parsed.kind === "folder" &&
          typeof parsed.folderId === "string" &&
          parsed.folderId.length > 0
        ) {
          return {
            kind: "folder",
            folderId: parsed.folderId,
            folderName: typeof parsed.folderName === "string" ? parsed.folderName : "",
          };
        }
        if (
          parsed.kind === "items" &&
          Array.isArray(parsed.itemIds) &&
          parsed.itemIds.length > 0 &&
          parsed.itemIds.every((id): id is string => typeof id === "string" && id.length > 0)
        ) {
          return {
            kind: "items",
            itemIds: parsed.itemIds,
          };
        }
      }
    } catch {
      // Fall back to in-memory activeDrag state (required during dragover in browsers).
    }
  }
  return fallback;
}

export function attachDragCountBadge(
  dt: DataTransfer | null | undefined,
  label: string,
): void {
  if (!dt || typeof dt.setDragImage !== "function" || typeof document === "undefined") {
    return;
  }
  const badge = document.createElement("div");
  badge.textContent = label;
  badge.style.position = "fixed";
  badge.style.top = "-9999px";
  badge.style.left = "-9999px";
  badge.style.padding = "5px 10px";
  badge.style.borderRadius = "9999px";
  badge.style.background = "#18181b";
  badge.style.color = "#fafafa";
  badge.style.fontSize = "12px";
  badge.style.fontWeight = "600";
  badge.style.whiteSpace = "nowrap";
  badge.style.boxShadow = "0 4px 12px rgba(0,0,0,0.25)";
  badge.style.pointerEvents = "none";
  document.body.appendChild(badge);
  try {
    dt.setDragImage(badge, 14, 14);
  } catch {
    // Ignore environments where setDragImage is not supported.
  }
  window.setTimeout(() => {
    badge.remove();
  }, 0);
}

export function computeFolderDropPosition(
  clientY: number,
  rect: { top: number; height: number },
): FolderDropPosition {
  if (!rect || rect.height <= 0 || !Number.isFinite(clientY)) {
    return "inside";
  }
  const ratio = (clientY - rect.top) / rect.height;
  if (ratio < 0.25) return "before";
  if (ratio > 0.75) return "after";
  return "inside";
}

interface FolderTreeIndex {
  parentById: Map<string, string | null>;
  childrenByParent: Map<string | null, string[]>;
  nodeById: Map<string, FolderTreeNodeDTO>;
}

export function buildFolderTreeIndex(nodes: FolderTreeNodeDTO[]): FolderTreeIndex {
  const parentById = new Map<string, string | null>();
  const childrenByParent = new Map<string | null, string[]>();
  const nodeById = new Map<string, FolderTreeNodeDTO>();

  const walk = (list: FolderTreeNodeDTO[], parentId: string | null) => {
    const ids: string[] = [];
    for (const node of list) {
      ids.push(node.id);
      parentById.set(node.id, parentId);
      nodeById.set(node.id, node);
      walk(node.children ?? [], node.id);
    }
    childrenByParent.set(parentId, ids);
  };

  walk(nodes, null);
  return { parentById, childrenByParent, nodeById };
}

export function isFolderSelfOrDescendant(
  nodes: FolderTreeNodeDTO[],
  ancestorId: string,
  candidateId: string,
): boolean {
  if (ancestorId === candidateId) return true;
  const { parentById } = buildFolderTreeIndex(nodes);
  const visited = new Set<string>();
  let cur: string | null | undefined = candidateId;
  while (cur) {
    if (cur === ancestorId) return true;
    if (visited.has(cur)) return false;
    visited.add(cur);
    cur = parentById.get(cur);
  }
  return false;
}

export function isFolderDropValid(
  nodes: FolderTreeNodeDTO[],
  draggedId: string,
  intent: FolderDropIntent,
): boolean {
  const { parentById, nodeById } = buildFolderTreeIndex(nodes);
  if (!nodeById.has(draggedId)) return false;

  if (intent.type === "root") {
    return true;
  }
  if (!nodeById.has(intent.targetId)) {
    return false;
  }
  if (intent.type === "inside") {
    return !isFolderSelfOrDescendant(nodes, draggedId, intent.targetId);
  }
  // "before" or "after"
  if (intent.targetId === draggedId) {
    return false;
  }
  const targetParentId = parentById.get(intent.targetId) ?? null;
  if (targetParentId !== null && isFolderSelfOrDescendant(nodes, draggedId, targetParentId)) {
    return false;
  }
  return true;
}

export function computeFolderReorderPlan(
  nodes: FolderTreeNodeDTO[],
  draggedId: string,
  intent: FolderDropIntent,
): FolderReorderPlan | null {
  if (!isFolderDropValid(nodes, draggedId, intent)) {
    return null;
  }
  const { parentById, childrenByParent } = buildFolderTreeIndex(nodes);
  const currentParentId = parentById.get(draggedId) ?? null;

  if (intent.type === "root") {
    const rootSiblings = childrenByParent.get(null) ?? [];
    if (currentParentId === null && rootSiblings[rootSiblings.length - 1] === draggedId) {
      return null;
    }
    const next = [...rootSiblings.filter((id) => id !== draggedId), draggedId];
    return { parentId: null, orderedIds: next };
  }

  if (intent.type === "inside") {
    if (currentParentId === intent.targetId) {
      return null;
    }
    const targetChildren = childrenByParent.get(intent.targetId) ?? [];
    const next = [...targetChildren.filter((id) => id !== draggedId), draggedId];
    return { parentId: intent.targetId, orderedIds: next };
  }

  // "before" or "after"
  const targetParentId = parentById.get(intent.targetId) ?? null;
  const currentSiblings = childrenByParent.get(targetParentId) ?? [];
  const withoutDragged = currentSiblings.filter((id) => id !== draggedId);
  const targetIdx = withoutDragged.indexOf(intent.targetId);
  if (targetIdx < 0) return null;

  const insertIdx = intent.type === "before" ? targetIdx : targetIdx + 1;
  const next = [
    ...withoutDragged.slice(0, insertIdx),
    draggedId,
    ...withoutDragged.slice(insertIdx),
  ];

  if (
    currentParentId === targetParentId &&
    next.length === currentSiblings.length &&
    next.every((id, idx) => id === currentSiblings[idx])
  ) {
    return null;
  }

  return { parentId: targetParentId, orderedIds: next };
}
