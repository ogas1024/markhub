import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { FolderDTO, FolderTreeNodeDTO } from "../lib/types";
import { FolderDialog, type FolderDialogState } from "./FolderDialogs";

const SAMPLE_TREE: FolderTreeNodeDTO[] = [
  {
    id: "fld_lib",
    name: "Library",
    icon: "",
    sort_order: 0,
    is_private: false,
    item_count: 1,
    subtree_item_count: 3,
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

const LIB_FOLDER: FolderDTO = {
  id: "fld_lib",
  name: "Library",
  icon: "",
  sort_order: 0,
  is_private: false,
  item_count: 1,
  subtree_item_count: 3,
  created_at: "2026-12-01T00:00:00Z",
  updated_at: "2026-12-01T00:00:00Z",
};

function renderDialog(dialog: FolderDialogState) {
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  return render(
    <QueryClientProvider client={qc}>
      <FolderDialog dialog={dialog} folderTree={SAMPLE_TREE} onClose={vi.fn()} />
    </QueryClientProvider>,
  );
}

describe("FolderDialog FolderTreeSelect integration (#111)", () => {
  afterEach(() => {
    cleanup();
  });

  it("excludes self and descendants in edit parent selector while showing root option", () => {
    renderDialog({ mode: "edit", folder: LIB_FOLDER });

    const parentTrigger = screen.getByRole("combobox", { name: "上级文件夹" });
    expect(parentTrigger).toHaveTextContent("（根目录）");

    fireEvent.click(parentTrigger);
    expect(screen.getByRole("option", { name: "（根目录）" })).toBeInTheDocument();
    expect(screen.queryByRole("option", { name: "Library" })).not.toBeInTheDocument();
    expect(screen.queryByRole("option", { name: "Tools" })).not.toBeInTheDocument();
    expect(screen.getByRole("option", { name: "Work" })).toBeInTheDocument();
  });

  it("excludes self and descendants in merge target selector and omits root option", () => {
    renderDialog({ mode: "merge", folder: LIB_FOLDER });

    const targetTrigger = screen.getByRole("combobox", { name: "目标文件夹" });
    expect(targetTrigger).toHaveTextContent("Work");

    fireEvent.click(targetTrigger);
    expect(screen.queryByRole("option", { name: "（根目录）" })).not.toBeInTheDocument();
    expect(screen.queryByRole("option", { name: "Library" })).not.toBeInTheDocument();
    expect(screen.queryByRole("option", { name: "Tools" })).not.toBeInTheDocument();
    expect(screen.getByRole("option", { name: "Work" })).toBeInTheDocument();
  });
});
