import type { FolderTreeNodeDTO } from "./types";

export interface FilteredFolderTreeNode {
  node: FolderTreeNodeDTO;
  path: string;
  isPrivate: boolean;
  matchesSelf: boolean;
  children: FilteredFolderTreeNode[];
}

export interface FolderTreeOption {
  id: string;
  folderId: string | null;
  label: string;
  matchesSelf: boolean;
}

export interface FolderNodeMeta {
  node: FolderTreeNodeDTO;
  path: string;
  isPrivate: boolean;
  ancestorIds: string[];
}

export interface FilterFolderTreeOptions {
  excludeIds?: ReadonlySet<string>;
}

/**
 * Collect the target folder ID and all of its descendant folder IDs.
 * Useful for preventing circular parent assignments or self/descendant merges.
 */
export function collectSubtreeIds(
  nodes: FolderTreeNodeDTO[] | null | undefined,
  rootId: string,
): Set<string> {
  const out = new Set<string>();
  const collectAll = (list: FolderTreeNodeDTO[] | null | undefined) => {
    if (!list) return;
    for (const n of list) {
      out.add(n.id);
      collectAll(n.children);
    }
  };
  const walk = (list: FolderTreeNodeDTO[] | null | undefined): boolean => {
    if (!list) return false;
    for (const n of list) {
      if (n.id === rootId) {
        out.add(n.id);
        collectAll(n.children);
        return true;
      }
      if (walk(n.children)) return true;
    }
    return false;
  };
  walk(nodes);
  return out;
}

/**
 * Collect every folder ID in a tree into a Set.
 */
export function collectAllFolderIds(
  nodes: FolderTreeNodeDTO[] | null | undefined,
): Set<string> {
  const out = new Set<string>();
  const walk = (list: FolderTreeNodeDTO[] | null | undefined) => {
    if (!list) return;
    for (const n of list) {
      out.add(n.id);
      walk(n.children);
    }
  };
  walk(nodes);
  return out;
}

/**
 * Locate a folder node by ID and return its full path, effective privacy
 * (inheriting ancestor privacy), and ancestor ID chain (root -> direct parent).
 */
export function findFolderNodeMeta(
  nodes: FolderTreeNodeDTO[] | null | undefined,
  targetId: string | null | undefined,
  parentPath = "",
  parentPrivate = false,
  ancestors: string[] = [],
): FolderNodeMeta | null {
  if (!targetId || !nodes || nodes.length === 0) return null;
  for (const node of nodes) {
    const path = parentPath ? `${parentPath} / ${node.name}` : node.name;
    const isPrivate = parentPrivate || node.is_private;
    if (node.id === targetId) {
      return { node, path, isPrivate, ancestorIds: ancestors };
    }
    if (node.children && node.children.length > 0) {
      const found = findFolderNodeMeta(
        node.children,
        targetId,
        path,
        isPrivate,
        [...ancestors, node.id],
      );
      if (found) return found;
    }
  }
  return null;
}

/**
 * Filter a folder tree by normalized lowercase query while preserving matching
 * ancestor chains and optionally pruning excluded folder subtrees.
 */
export function filterFolderTree(
  nodes: FolderTreeNodeDTO[] | null | undefined,
  normalizedQuery: string,
  options?: FilterFolderTreeOptions,
  parentPath = "",
  parentPrivate = false,
): FilteredFolderTreeNode[] {
  if (!nodes || nodes.length === 0) return [];
  const excludeIds = options?.excludeIds;
  const out: FilteredFolderTreeNode[] = [];
  for (const node of nodes) {
    if (excludeIds?.has(node.id)) continue;
    const path = parentPath ? `${parentPath} / ${node.name}` : node.name;
    const isPrivate = parentPrivate || node.is_private;
    const children = filterFolderTree(
      node.children,
      normalizedQuery,
      options,
      path,
      isPrivate,
    );
    if (!normalizedQuery) {
      out.push({ node, path, isPrivate, matchesSelf: false, children });
      continue;
    }
    const matchesSelf =
      node.name.toLowerCase().includes(normalizedQuery) ||
      path.toLowerCase().includes(normalizedQuery);
    if (matchesSelf || children.length > 0) {
      out.push({ node, path, isPrivate, matchesSelf, children });
    }
  }
  return out;
}

/**
 * Flatten the currently visible nodes of a filtered tree in visual order,
 * respecting collapsed branches unless an active search query auto-expands them.
 */
export function collectVisibleFolderOptions(
  nodes: FilteredFolderTreeNode[],
  collapsed: Record<string, boolean>,
  isSearching: boolean,
  out: FolderTreeOption[],
): void {
  for (const entry of nodes) {
    out.push({
      id: entry.node.id,
      folderId: entry.node.id,
      label: entry.path,
      matchesSelf: entry.matchesSelf,
    });
    if (entry.children.length > 0 && (isSearching || !collapsed[entry.node.id])) {
      collectVisibleFolderOptions(entry.children, collapsed, isSearching, out);
    }
  }
}

/**
 * Compute the next/previous option in a visible list with wrap-around for
 * ArrowDown (+1) and ArrowUp (-1) keyboard navigation.
 */
export function stepVisibleFolderOption(
  options: FolderTreeOption[],
  activeId: string | null,
  direction: 1 | -1,
): FolderTreeOption | null {
  if (options.length === 0) return null;
  const idx = activeId ? options.findIndex((o) => o.id === activeId) : -1;
  if (direction === 1) {
    return options[(idx + 1) % options.length];
  }
  return options[idx < 0 ? options.length - 1 : (idx - 1 + options.length) % options.length];
}

/**
 * Check whether an optional root/special label matches a normalized search query.
 */
export function matchesRootOptionQuery(label: string, normalizedQuery: string): boolean {
  if (!normalizedQuery) return true;
  return label.toLowerCase().includes(normalizedQuery);
}
