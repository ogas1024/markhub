import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, within } from "@testing-library/react";
import type { FolderTreeNodeDTO } from "../lib/types";
import { FolderPickerDialog } from "./FolderPickerDialog";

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
        id: "fld_media",
        name: "Media",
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

function renderPicker(
  overrides: Partial<Parameters<typeof FolderPickerDialog>[0]> = {},
) {
  const props: Parameters<typeof FolderPickerDialog>[0] = {
    open: true,
    title: "移动到文件夹",
    folderTree: SAMPLE_TREE,
    inboxCount: 6,
    onSelect: vi.fn(),
    onClose: vi.fn(),
    ...overrides,
  };
  const result = render(<FolderPickerDialog {...props} />);
  return { ...result, props };
}

describe("FolderPickerDialog (#93)", () => {
  afterEach(() => {
    cleanup();
  });

  it("renders Inbox at top and indented nested folders with item counts and auto-focused search input", () => {
    renderPicker({ currentFolderId: "fld_ai" });

    const dialog = screen.getByRole("dialog", { name: "移动到文件夹" });
    const searchInput = within(dialog).getByLabelText("搜索文件夹");
    expect(document.activeElement).toBe(searchInput);

    const options = within(dialog).getAllByRole("option");
    expect(options).toHaveLength(6); // Inbox, Library, Tools, AI, Entertainment, Work
    expect(options[0]).toHaveTextContent("收件箱 (Inbox)");
    expect(options[0]).toHaveTextContent("6");
    expect(options[1]).toHaveTextContent("Library");
    expect(options[1]).toHaveTextContent("8");
    expect(options[2]).toHaveTextContent("Tools");
    expect(options[2]).toHaveTextContent("5");
    expect(options[3]).toHaveTextContent("AI");
    expect(options[3]).toHaveTextContent("当前");
    expect(options[3]).toHaveAttribute("aria-selected", "true");
    // Individual rows render short folder names rather than truncated full paths.
    expect(options[3]).not.toHaveTextContent("Library / Tools / AI");
    expect(options[3]).toHaveAttribute("title", "Library / Tools / AI");
  });

  it("highlights Inbox when currentFolderId is null and shows no current badge when undefined (batch)", () => {
    const { rerender, props } = renderPicker({ currentFolderId: null });
    const inboxOption = screen.getByRole("option", { name: /收件箱 \(Inbox\)/ });
    expect(inboxOption).toHaveTextContent("当前");
    expect(inboxOption).toHaveAttribute("aria-selected", "true");

    rerender(<FolderPickerDialog {...props} currentFolderId={undefined} />);
    expect(screen.queryByText("当前")).not.toBeInTheDocument();
  });

  it("collapses and expands nested branches without triggering selection", () => {
    const { props } = renderPicker();

    expect(screen.getByRole("option", { name: "AI" })).toBeInTheDocument();
    expect(screen.getByRole("option", { name: "Media" })).toBeInTheDocument();

    // Collapse Tools -> hides AI, keeps Media
    fireEvent.click(screen.getByRole("button", { name: "收起 Tools" }));
    expect(screen.queryByRole("option", { name: "AI" })).not.toBeInTheDocument();
    expect(screen.getByRole("option", { name: "Media" })).toBeInTheDocument();
    expect(props.onSelect).not.toHaveBeenCalled();
    expect(props.onClose).not.toHaveBeenCalled();

    // Collapse Library -> hides Tools and Media
    fireEvent.click(screen.getByRole("button", { name: "收起 Library" }));
    expect(screen.queryByRole("option", { name: "Tools" })).not.toBeInTheDocument();
    expect(screen.queryByRole("option", { name: "Media" })).not.toBeInTheDocument();

    // Expand Library -> Tools returns (still collapsed), Media returns
    fireEvent.click(screen.getByRole("button", { name: "展开 Library" }));
    expect(screen.getByRole("option", { name: "Tools" })).toBeInTheDocument();
    expect(screen.queryByRole("option", { name: "AI" })).not.toBeInTheDocument();

    // Expand Tools -> AI returns
    fireEvent.click(screen.getByRole("button", { name: "展开 Tools" }));
    expect(screen.getByRole("option", { name: "AI" })).toBeInTheDocument();
  });

  it("filters by name/path while preserving parent hierarchy and auto-expanding collapsed ancestors", () => {
    const { props } = renderPicker();

    // Collapse Library first so AI is hidden
    fireEvent.click(screen.getByRole("button", { name: "收起 Library" }));
    expect(screen.queryByRole("option", { name: "AI" })).not.toBeInTheDocument();

    const searchInput = screen.getByLabelText("搜索文件夹");
    fireEvent.change(searchInput, { target: { value: "ai" } });

    // Hierarchy context Library -> Tools -> AI is visible; unrelated branches hidden
    const options = screen.getAllByRole("option");
    expect(options.map((o) => o.textContent)).toEqual([
      expect.stringContaining("Library"),
      expect.stringContaining("Tools"),
      expect.stringContaining("AI"),
    ]);
    // First direct match (AI) is highlighted by default so Enter picks it immediately
    expect(options[2]).toHaveAttribute("aria-selected", "true");

    fireEvent.keyDown(searchInput, { key: "Enter" });
    expect(props.onSelect).toHaveBeenCalledWith("fld_ai", "Library / Tools / AI");
    expect(props.onClose).toHaveBeenCalledTimes(1);
  });

  it("supports searching Inbox and shows empty state when nothing matches", () => {
    const { props } = renderPicker();
    const searchInput = screen.getByLabelText("搜索文件夹");

    fireEvent.change(searchInput, { target: { value: "inbox" } });
    const options = screen.getAllByRole("option");
    expect(options).toHaveLength(1);
    expect(options[0]).toHaveTextContent("收件箱 (Inbox)");

    fireEvent.change(searchInput, { target: { value: "does-not-exist" } });
    expect(screen.queryAllByRole("option")).toHaveLength(0);
    expect(screen.getByText("未找到匹配的文件夹")).toBeInTheDocument();

    // Enter with no options does not select
    fireEvent.keyDown(searchInput, { key: "Enter" });
    expect(props.onSelect).not.toHaveBeenCalled();
  });

  it("navigates visible options with ArrowDown/ArrowUp/Enter and closes on Escape", () => {
    const { props } = renderPicker();
    const searchInput = screen.getByLabelText("搜索文件夹");

    // Collapse Tools so visible options are: Inbox (0), Library (1), Tools (2), Entertainment (3), Work (4)
    fireEvent.click(screen.getByRole("button", { name: "收起 Tools" }));
    const options = screen.getAllByRole("option");
    expect(options).toHaveLength(5);
    expect(options[0]).toHaveAttribute("aria-selected", "true");

    // Wrap up from Inbox -> Work
    fireEvent.keyDown(searchInput, { key: "ArrowUp" });
    expect(options[4]).toHaveAttribute("aria-selected", "true");

    // Wrap down -> Inbox, then down twice -> Tools
    fireEvent.keyDown(searchInput, { key: "ArrowDown" });
    expect(options[0]).toHaveAttribute("aria-selected", "true");
    fireEvent.keyDown(searchInput, { key: "ArrowDown" });
    fireEvent.keyDown(searchInput, { key: "ArrowDown" });
    expect(options[2]).toHaveAttribute("aria-selected", "true");

    // Enter selects Tools
    fireEvent.keyDown(searchInput, { key: "Enter" });
    expect(props.onSelect).toHaveBeenCalledWith("fld_tools", "Library / Tools");
    expect(props.onClose).toHaveBeenCalledTimes(1);

    // Escape closes without selecting
    const { props: escProps } = renderPicker();
    fireEvent.keyDown(window, { key: "Escape" });
    expect(escProps.onClose).toHaveBeenCalledTimes(1);
    expect(escProps.onSelect).not.toHaveBeenCalled();
  });

  it("moves to Inbox on click and resets state when reopened", () => {
    const { rerender, props } = renderPicker();
    const searchInput = screen.getByLabelText("搜索文件夹");
    fireEvent.change(searchInput, { target: { value: "work" } });

    rerender(<FolderPickerDialog {...props} open={false} />);
    rerender(<FolderPickerDialog {...props} open={true} />);

    expect(screen.getByLabelText("搜索文件夹")).toHaveValue("");
    fireEvent.click(screen.getByRole("option", { name: /收件箱 \(Inbox\)/ }));
    expect(props.onSelect).toHaveBeenCalledWith(null, "收件箱");
    expect(props.onClose).toHaveBeenCalledTimes(1);
  });
});
