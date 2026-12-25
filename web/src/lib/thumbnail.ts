import { metaNumber, metaString } from "./format";
import type { ItemDTO } from "./types";

export function buildThumbnailUrl(item: Pick<ItemDTO, "id" | "updated_at">): string {
  const base = `/api/v1/thumbnails/${encodeURIComponent(item.id)}`;
  if (item.updated_at) {
    return `${base}?v=${encodeURIComponent(item.updated_at)}`;
  }
  return base;
}

export function isIconThumbnail(item: Pick<ItemDTO, "meta">): boolean {
  const kind = metaString(item.meta, "thumbnail_kind");
  if (kind === "icon") return true;
  if (kind === "cover") return false;

  const w = metaNumber(item.meta, "thumbnail_width");
  const h = metaNumber(item.meta, "thumbnail_height");
  if (w !== undefined && h !== undefined && w > 0 && h > 0) {
    const maxDim = Math.max(w, h);
    const minDim = Math.min(w, h);
    if (maxDim < 128) return true;
    if (maxDim <= 256 && minDim * 5 >= maxDim * 4) return true;
  }
  return false;
}

export function triggerMissingThumbnailRefresh(
  item: Pick<ItemDTO, "id" | "thumbnail_path">,
): void {
  if (item.thumbnail_path) return;
  const url = `/api/v1/items/${encodeURIComponent(item.id)}/thumbnail/refresh`;
  void globalThis
    .fetch(url, {
      method: "POST",
      credentials: "include",
      keepalive: true,
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify({ force: false }),
    })
    .catch(() => {
      // Non-blocking background backfill: never interrupt outbound navigation.
    });
}
