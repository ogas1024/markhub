import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { clampPageNumber, getPaginationPages } from "./paginationUtils";
import { Pagination } from "./Pagination";

describe("Pagination helpers (#91)", () => {
  it("returns all pages when totalPages <= 7", () => {
    expect(getPaginationPages(1, 0)).toEqual([]);
    expect(getPaginationPages(1, 1)).toEqual([1]);
    expect(getPaginationPages(3, 7)).toEqual([1, 2, 3, 4, 5, 6, 7]);
  });

  it("renders compact ellipsis window for large page counts", () => {
    expect(getPaginationPages(1, 30)).toEqual([1, 2, 3, 4, 5, "ellipsis", 30]);
    expect(getPaginationPages(4, 30)).toEqual([1, 2, 3, 4, 5, "ellipsis", 30]);
    expect(getPaginationPages(15, 30)).toEqual([
      1,
      "ellipsis",
      14,
      15,
      16,
      "ellipsis",
      30,
    ]);
    expect(getPaginationPages(27, 30)).toEqual([
      1,
      "ellipsis",
      26,
      27,
      28,
      29,
      30,
    ]);
    expect(getPaginationPages(30, 30)).toEqual([
      1,
      "ellipsis",
      26,
      27,
      28,
      29,
      30,
    ]);
  });

  it("clamps jump-to-page input values safely", () => {
    expect(clampPageNumber("", 10)).toBeNull();
    expect(clampPageNumber("abc", 10)).toBeNull();
    expect(clampPageNumber("0", 10)).toBe(1);
    expect(clampPageNumber("-5", 10)).toBe(1);
    expect(clampPageNumber("4", 10)).toBe(4);
    expect(clampPageNumber("999", 10)).toBe(10);
  });
});

describe("Pagination component (#91)", () => {
  afterEach(() => {
    cleanup();
  });

  it("renders nothing when total is 0", () => {
    const { container } = render(
      <Pagination
        total={0}
        pageSize={50}
        offset={0}
        onPageChange={vi.fn()}
        onPageSizeChange={vi.fn()}
      />,
    );
    expect(container.firstChild).toBeNull();
  });

  it("still shows page-size selector when total <= pageSize so users can switch down", () => {
    const onPageSizeChange = vi.fn();
    render(
      <Pagination
        total={25}
        pageSize={50}
        offset={0}
        onPageChange={vi.fn()}
        onPageSizeChange={onPageSizeChange}
      />,
    );

    expect(screen.getByText("第 1–25 / 共 25 条")).toBeInTheDocument();
    const select = screen.getByRole("combobox", { name: "每页显示条数" });
    expect(select).toHaveValue("50");
    expect(screen.queryByRole("button", { name: "下一页" })).not.toBeInTheDocument();

    fireEvent.change(select, { target: { value: "20" } });
    expect(onPageSizeChange).toHaveBeenCalledWith(20);
  });

  it("navigates via page buttons and clamps jump input", () => {
    const onPageChange = vi.fn();
    render(
      <Pagination
        total={600}
        pageSize={20}
        offset={0}
        onPageChange={onPageChange}
        onPageSizeChange={vi.fn()}
      />,
    );

    expect(screen.getByRole("button", { name: "第 1 页" })).toHaveAttribute(
      "aria-current",
      "page",
    );
    expect(screen.getByRole("button", { name: "上一页" })).toBeDisabled();

    fireEvent.click(screen.getByRole("button", { name: "第 30 页" }));
    expect(onPageChange).toHaveBeenLastCalledWith(29 * 20);

    const jumpInput = screen.getByRole("spinbutton", { name: "跳转到页码" });
    fireEvent.change(jumpInput, { target: { value: "999" } });
    fireEvent.submit(jumpInput.closest("form")!);
    expect(onPageChange).toHaveBeenLastCalledWith(29 * 20);

    fireEvent.change(jumpInput, { target: { value: "0" } });
    fireEvent.submit(jumpInput.closest("form")!);
    expect(onPageChange).toHaveBeenLastCalledWith(0);

    fireEvent.change(jumpInput, { target: { value: "12" } });
    fireEvent.submit(jumpInput.closest("form")!);
    expect(onPageChange).toHaveBeenLastCalledWith(11 * 20);
  });
});
