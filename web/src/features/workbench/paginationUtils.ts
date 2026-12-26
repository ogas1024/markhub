export type PaginationToken = number | "ellipsis";

/**
 * Generates a compact list of page numbers and ellipsis tokens for pagination.
 * Always includes page 1 and `totalPages`, keeping the rendered button count bounded.
 */
export function getPaginationPages(
  currentPage: number,
  totalPages: number,
): PaginationToken[] {
  if (totalPages <= 0) return [];
  if (totalPages <= 7) {
    return Array.from({ length: totalPages }, (_, i) => i + 1);
  }

  const page = Math.min(Math.max(1, currentPage), totalPages);

  if (page <= 4) {
    return [1, 2, 3, 4, 5, "ellipsis", totalPages];
  }

  if (page >= totalPages - 3) {
    return [
      1,
      "ellipsis",
      totalPages - 4,
      totalPages - 3,
      totalPages - 2,
      totalPages - 1,
      totalPages,
    ];
  }

  return [1, "ellipsis", page - 1, page, page + 1, "ellipsis", totalPages];
}

export function clampPageNumber(raw: string, totalPages: number): number | null {
  const parsed = Number.parseInt(raw.trim(), 10);
  if (!Number.isFinite(parsed) || Number.isNaN(parsed)) return null;
  if (totalPages <= 0) return 1;
  return Math.min(Math.max(1, parsed), totalPages);
}
