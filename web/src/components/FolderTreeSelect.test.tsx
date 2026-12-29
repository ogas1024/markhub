import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import type { FolderTreeNodeDTO } from "../lib/types";
import { FolderTreeSelect } from "./FolderTreeSelect";

const SAMPLE_TREE: FolderTreeNodeDTO[] = [
  {
    id: "fld_lib",
    name: "Library",
    icon: "",
    sort_order: 0,
    is_private: false,
    item_count: 1,
    subtree_item_count: 8,
    created_at: "2026-12-01T00:00:00Z",
    updated_at: "2026-12-01T00:00:00Z",
    children: [
      {
        id: "fld_tools",
        name: "Tools",
        parent_id: "fld_lib",
        icon: "",
        sort_order: 0,
        is_private: false,
        item_count: 2,
        subtree_item_count: 5,
        created_at: "2026-12-01T00:00:00Z",
        updated_at: "2026-12-01T00:00:00Z",
        children: [
          {
            id: "fld_ai",
            name: "AI",
            parent_id: "fld_tools",
            icon: "",
            sort_order: 0,
            is_private: false,
            item_count: 3,
            subtree_item_count: 3,
            created_at: "2026-12-01T00:00:00Z",
            updated_at: "2026-12-01T00:00:00Z",
            children: [],
          },
        ],
      },
      {
        id: "fld_secret",
        name: "Secret",
        parent_id: "fld_lib",
        icon: "",
        sort_order: 1,
        is_private: true,
        item_count: 2,
        subtree_item_count: 2,
        created_at: "2026-12-01T00:00:00Z",
        updated_at: "2026-12-01T00:00:00Z",
        children: [],
      },
    ],
  },
  {
    id: "fld_work",
    name: "Work",
    icon: "",
    sort_order: 1,
    is_private: false,
    item_count: 4,
    subtree_item_count: 4,
    created_at: "2026-12-01T00:00:00Z",
    updated_at: "2026-12-01T00:00:00Z",
    children: [],
  },
];

function renderSelect(
  overrides: Partial<Parameters<typeof FolderTreeSelect>[0]> = {},
) {
  const props: Parameters<typeof FolderTreeSelect>[0] = {
    folderTree: SAMPLE_TREE,
    value: "",
    onChange: vi.fn(),
    rootOptionLabel: "收件箱 (Inbox)",
    ariaLabel: "所属文件夹",
    ...overrides,
  };
  const result = render(<FolderTreeSelect {...props} />);
  return { ...result, props };
}

describe("FolderTreeSelect (#111)", () => {
  afterEach(() => {
    cleanup();
  });

  it("renders trigger with aria-expanded, root label, selected path, and privacy lock badge", () => {
    const { rerender, props } = renderSelect({ value: "" });
    const trigger = screen.getByRole("combobox", { name: "所属文件夹" });
    expect(trigger).toHaveAttribute("aria-expanded", "false");
    expect(trigger).toHaveTextContent("收件箱 (Inbox)");

    rerender(<FolderTreeSelect {...props} value="fld_secret" />);
    expect(trigger).toHaveTextContent("Library / Secret");
    expect(within(trigger).getByTitle("隐私文件夹")).toBeInTheDocument();
  });

  it("opens collapsible tree popover with short names, search input, and selects on click", () => {
    const { props } = renderSelect({ value: "fld_ai" });
    const trigger = screen.getByRole("combobox", { name: "所属文件夹" });

    fireEvent.click(trigger);
    expect(trigger).toHaveAttribute("aria-expanded", "true");

    const searchInput = screen.getByLabelText("搜索文件夹");
    expect(document.activeElement).toBe(searchInput);

    const listbox = screen.getByRole("listbox");
    const options = within(listbox).getAllByRole("option");
    expect(options).toHaveLength(6); // Root + Library, Tools, AI, Secret, Work
    expect(options[0]).toHaveTextContent("收件箱 (Inbox)");
    expect(options[3]).toHaveTextContent("AI");
    expect(options[3]).not.toHaveTextContent("Library / Tools / AI");
    expect(options[3]).toHaveAttribute("title", "Library / Tools / AI");
    expect(options[3]).toHaveAttribute("aria-selected", "true");
    expect(within(options[4]).getByTitle("隐私文件夹")).toBeInTheDocument();

    fireEvent.click(options[5]);
    expect(props.onChange).toHaveBeenCalledWith("fld_work");
    expect(trigger).toHaveAttribute("aria-expanded", "false");
  });

  it("collapses/expands branches and auto-expands ancestors of selected folder on reopen", () => {
    renderSelect({ value: "fld_ai" });
    const trigger = screen.getByRole("combobox", { name: "所属文件夹" });

    fireEvent.click(trigger);
    expect(screen.getByRole("option", { name: "AI" })).toBeInTheDocument();

    // Collapse Library -> hides Tools, AI, Secret
    fireEvent.click(screen.getByRole("button", { name: "收起 Library" }));
    expect(screen.queryByRole("option", { name: "Tools" })).not.toBeInTheDocument();
    expect(screen.queryByRole("option", { name: "AI" })).not.toBeInTheDocument();

    // Close and reopen: ancestor chain (Library -> Tools) must auto-expand for selected fld_ai
    fireEvent.click(trigger);
    expect(trigger).toHaveAttribute("aria-expanded", "false");

    fireEvent.click(trigger);
    expect(screen.getByRole("option", { name: "Tools" })).toBeInTheDocument();
    expect(screen.getByRole("option", { name: "AI" })).toBeInTheDocument();
  });

  it("filters tree by name/path while auto-expanding matching ancestors and supports empty state", () => {
    const { props } = renderSelect({ value: "" });
    const trigger = screen.getByRole("combobox", { name: "所属文件夹" });
    fireEvent.click(trigger);

    fireEvent.click(screen.getByRole("button", { name: "收起 Library" }));
    expect(screen.queryByRole("option", { name: "AI" })).not.toBeInTheDocument();

    const searchInput = screen.getByLabelText("搜索文件夹");
    fireEvent.change(searchInput, { target: { value: "ai" } });

    const options = screen.getAllByRole("option");
    expect(options.map((o) => o.textContent)).toEqual([
      expect.stringContaining("Library"),
      expect.stringContaining("Tools"),
      expect.stringContaining("AI"),
    ]);
    expect(options[2]).toHaveAttribute("data-active", "true");

    fireEvent.keyDown(searchInput, { key: "Enter" });
    expect(props.onChange).toHaveBeenCalledWith("fld_ai");

    // Reopen and test unmatched search
    fireEvent.click(trigger);
    fireEvent.change(screen.getByLabelText("搜索文件夹"), {
      target: { value: "no-match-xyz" },
    });
    expect(screen.queryAllByRole("option")).toHaveLength(0);
    expect(screen.getByText("未找到匹配的文件夹")).toBeInTheDocument();
  });

  it("excludes specified folder IDs and their subtrees and omits root option when not provided", () => {
    renderSelect({
      value: "fld_work",
      rootOptionLabel: undefined,
      excludeIds: ["fld_tools"],
    });
    fireEvent.click(screen.getByRole("combobox", { name: "所属文件夹" }));

    expect(screen.queryByRole("option", { name: /收件箱/ })).not.toBeInTheDocument();
    expect(screen.getByRole("option", { name: "Library" })).toBeInTheDocument();
    expect(screen.queryByRole("option", { name: "Tools" })).not.toBeInTheDocument();
    expect(screen.queryByRole("option", { name: "AI" })).not.toBeInTheDocument();
    expect(screen.getByRole("option", { name: "Secret" })).toBeInTheDocument();
    expect(screen.getByRole("option", { name: "Work" })).toBeInTheDocument();
  });

  it("supports keyboard navigation (ArrowDown/ArrowUp/Enter/Escape) and click-outside dismissal", () => {
    const { props } = renderSelect({ value: "" });
    const trigger = screen.getByRole("combobox", { name: "所属文件夹" });

    // Open via ArrowDown on trigger
    fireEvent.keyDown(trigger, { key: "ArrowDown" });
    expect(trigger).toHaveAttribute("aria-expanded", "true");

    const searchInput = screen.getByLabelText("搜索文件夹");
    fireEvent.click(screen.getByRole("button", { name: "收起 Tools" }));

    // Visible options: Inbox (0), Library (1), Tools (2), Secret (3), Work (4)
    const options = screen.getAllByRole("option");
    expect(options).toHaveLength(5);
    expect(options[0]).toHaveAttribute("data-active", "true");

    fireEvent.keyDown(searchInput, { key: "ArrowUp" });
    expect(options[4]).toHaveAttribute("data-active", "true");

    fireEvent.keyDown(searchInput, { key: "ArrowDown" });
    expect(options[0]).toHaveAttribute("data-active", "true");

    fireEvent.keyDown(searchInput, { key: "ArrowDown" });
    fireEvent.keyDown(searchInput, { key: "ArrowDown" });
    expect(options[2]).toHaveAttribute("data-active", "true");

    fireEvent.keyDown(searchInput, { key: "Enter" });
    expect(props.onChange).toHaveBeenCalledWith("fld_tools");
    expect(trigger).toHaveAttribute("aria-expanded", "false");

    // Escape closes without calling onChange again
    fireEvent.click(trigger);
    expect(trigger).toHaveAttribute("aria-expanded", "true");
    fireEvent.keyDown(screen.getByLabelText("搜索文件夹"), { key: "Escape" });
    expect(trigger).toHaveAttribute("aria-expanded", "false");
    expect(props.onChange).toHaveBeenCalledTimes(1);

    // Click outside closes without selecting
    fireEvent.click(trigger);
    expect(trigger).toHaveAttribute("aria-expanded", "true");
    fireEvent.mouseDown(document.body);
    expect(trigger).toHaveAttribute("aria-expanded", "false");
    expect(props.onChange).toHaveBeenCalledTimes(1);
  });

  it("respects disabled state and renders missingLabel when value is absent from tree", () => {
    const { rerender, props } = renderSelect({ disabled: true });
    const trigger = screen.getByRole("combobox", { name: "所属文件夹" });
    expect(trigger).toBeDisabled();
    fireEvent.click(trigger);
    expect(trigger).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByRole("listbox")).not.toBeInTheDocument();

    rerender(
      <FolderTreeSelect
        {...props}
        disabled={false}
        value="fld_deleted"
        rootOptionLabel={undefined}
        missingLabel="(已删除文件夹: fld_deleted)"
        invalid
      />,
    );
    expect(trigger).toHaveTextContent("(已删除文件夹: fld_deleted)");
  });
});
