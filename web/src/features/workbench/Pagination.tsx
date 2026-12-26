import { useState, type FormEvent } from "react";
import { ChevronLeft, ChevronRight } from "lucide-react";
import {
  PAGE_SIZE_OPTIONS,
  type PageSizeOption,
} from "../../lib/viewMode";
import { clampPageNumber, getPaginationPages } from "./paginationUtils";

export function Pagination({
  total,
  pageSize,
  offset,
  onPageChange,
  onPageSizeChange,
  className = "",
}: {
  total: number;
  pageSize: PageSizeOption;
  offset: number;
  onPageChange: (nextOffset: number) => void;
  onPageSizeChange: (nextPageSize: PageSizeOption) => void;
  className?: string;
}) {
  const [jumpValue, setJumpValue] = useState("");

  if (total <= 0) return null;

  const totalPages = Math.max(1, Math.ceil(total / pageSize));
  const currentPage = Math.min(
    totalPages,
    Math.floor(Math.max(0, offset) / pageSize) + 1,
  );
  const startItem = offset + 1;
  const endItem = Math.min(offset + pageSize, total);
  const tokens = getPaginationPages(currentPage, totalPages);

  const goToPage = (page: number) => {
    const clamped = Math.min(Math.max(1, page), totalPages);
    onPageChange((clamped - 1) * pageSize);
  };

  const handleJumpSubmit = (e: FormEvent) => {
    e.preventDefault();
    const target = clampPageNumber(jumpValue, totalPages);
    if (target === null) return;
    goToPage(target);
    setJumpValue("");
  };

  return (
    <nav
      aria-label="分页导航"
      className={`flex flex-wrap items-center justify-between gap-2.5 text-xs text-zinc-500 dark:text-zinc-400 ${className}`.trim()}
    >
      <div className="flex flex-wrap items-center gap-2.5">
        <span className="font-mono tabular-nums">
          第 {startItem}–{endItem} / 共 {total} 条
        </span>
        <label className="inline-flex items-center gap-1.5">
          <span className="text-[11px] text-zinc-400 dark:text-zinc-500">每页</span>
          <select
            aria-label="每页显示条数"
            value={pageSize}
            onChange={(e) => {
              const next = Number(e.target.value) as PageSizeOption;
              if (PAGE_SIZE_OPTIONS.includes(next)) {
                onPageSizeChange(next);
              }
            }}
            className="rounded-md border border-zinc-200 bg-white px-2 py-1 font-mono text-[11px] tabular-nums text-zinc-700 outline-none transition hover:border-zinc-300 focus:border-zinc-500 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-200 dark:hover:border-zinc-700"
          >
            {PAGE_SIZE_OPTIONS.map((opt) => (
              <option key={opt} value={opt}>
                {opt} 条
              </option>
            ))}
          </select>
        </label>
      </div>

      {totalPages > 1 && (
        <div className="flex flex-wrap items-center gap-1.5">
          <button
            type="button"
            disabled={currentPage <= 1}
            onClick={() => goToPage(currentPage - 1)}
            className="inline-flex items-center gap-0.5 rounded-lg border border-zinc-200 bg-white px-2.5 py-1 transition hover:bg-zinc-50 disabled:opacity-40 dark:border-zinc-800 dark:bg-zinc-900 dark:hover:bg-zinc-800"
          >
            <ChevronLeft className="h-3.5 w-3.5" aria-hidden="true" />
            <span>上一页</span>
          </button>

          <div className="flex items-center gap-1">
            {tokens.map((token, idx) =>
              token === "ellipsis" ? (
                <span
                  key={`ellipsis-${idx}`}
                  aria-hidden="true"
                  className="px-1 font-mono text-[11px] text-zinc-400 dark:text-zinc-500"
                >
                  …
                </span>
              ) : (
                <button
                  key={token}
                  type="button"
                  aria-current={token === currentPage ? "page" : undefined}
                  aria-label={`第 ${token} 页`}
                  onClick={() => goToPage(token)}
                  className={`min-w-7 rounded-md border px-2 py-1 font-mono text-[11px] tabular-nums transition ${
                    token === currentPage
                      ? "border-zinc-900 bg-zinc-900 font-medium text-white dark:border-zinc-100 dark:bg-zinc-100 dark:text-zinc-900"
                      : "border-zinc-200 bg-white text-zinc-600 hover:bg-zinc-50 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-300 dark:hover:bg-zinc-800"
                  }`}
                >
                  {token}
                </button>
              ),
            )}
          </div>

          <button
            type="button"
            disabled={currentPage >= totalPages}
            onClick={() => goToPage(currentPage + 1)}
            className="inline-flex items-center gap-0.5 rounded-lg border border-zinc-200 bg-white px-2.5 py-1 transition hover:bg-zinc-50 disabled:opacity-40 dark:border-zinc-800 dark:bg-zinc-900 dark:hover:bg-zinc-800"
          >
            <span>下一页</span>
            <ChevronRight className="h-3.5 w-3.5" aria-hidden="true" />
          </button>

          <form
            onSubmit={handleJumpSubmit}
            className="ml-1 inline-flex items-center gap-1"
          >
            <input
              type="number"
              inputMode="numeric"
              min={1}
              max={totalPages}
              aria-label="跳转到页码"
              value={jumpValue}
              onChange={(e) => setJumpValue(e.target.value)}
              placeholder="页码"
              className="w-14 rounded-md border border-zinc-200 bg-white px-2 py-1 font-mono text-[11px] tabular-nums text-zinc-700 outline-none transition focus:border-zinc-500 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-200"
            />
            <button
              type="submit"
              disabled={!jumpValue.trim()}
              className="rounded-md border border-zinc-200 bg-white px-2 py-1 text-[11px] text-zinc-700 transition hover:bg-zinc-50 disabled:opacity-40 dark:border-zinc-800 dark:bg-zinc-900 dark:text-zinc-200 dark:hover:bg-zinc-800"
            >
              跳转
            </button>
          </form>
        </div>
      )}
    </nav>
  );
}
