import type { ComponentProps } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, createEvent, fireEvent, render, screen, within } from "@testing-library/react";
import { Sidebar, type WorkbenchScope } from "./Sidebar";
import type { FolderTreeNodeDTO, Me, SmartListTreeNodeDTO, TagDTO } from "../../lib/types";

const defaultMe: Me = {
  actor: "ogas",
  auth_method: "session",
  scope: "admin",
  totp_enabled: false,
  version: "dev",
};

const sampleFolderTree: FolderTreeNodeDTO[] = [
  {
    id: "fld_tech",
    name: "技术",
    icon: "",
    sort_order: 0,
    is_private: false,
    item_count: 2,
    subtree_item_count: 5,
    created_at: "2026-12-01T00:00:00Z",
    updated_at: "2026-12-01T00:00:00Z",
    children: [
      {
        id: "fld_net",
        parent_id: "fld_tech",
        name: "家庭网络",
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
];

const sampleSmartListTree: SmartListTreeNodeDTO[] = [
  {
    id: "smt_bili",
    name: "B站收藏",
    icon: "",
    query_ast: { field: "platform", op: "eq", value: "bilibili" },
    effective_query_ast: { field: "platform", op: "eq", value: "bilibili" },
    query_text: "platform=bilibili",
    effective_text: "platform=bilibili",
    view_mode: "list",
    sort_by: "created_at",
    sort_dir: "desc",
    sort_order: 0,
    item_count: 4,
    created_at: "2026-12-20T00:00:00Z",
    updated_at: "2026-12-20T00:00:00Z",
    children: [
      {
        id: "smt_vid",
        parent_id: "smt_bili",
        name: "软路由视频",
        icon: "",
        query_ast: { field: "kind", op: "eq", value: "video" },
        effective_query_ast: { field: "kind", op: "eq", value: "video" },
        query_text: "kind=video",
        effective_text: "platform=bilibili AND kind=video",
        view_mode: "card",
        sort_by: "created_at",
        sort_dir: "desc",
        sort_order: 0,
        item_count: 2,
        created_at: "2026-12-20T00:00:00Z",
        updated_at: "2026-12-20T00:00:00Z",
        children: [],
      },
    ],
  },
];

const sampleTags: TagDTO[] = [
  {
    id: "tag_router",
    name: "tech/soft-router",
    aliases: ["openwrt"],
    status: "formal",
    description: "",
    item_count: 3,
    total_item_count: 3,
    created_at: "2026-12-01T00:00:00Z",
    updated_at: "2026-12-01T00:00:00Z",
  },
];

function createMockDataTransfer(initial?: Record<string, string>) {
  const store = new Map<string, string>(Object.entries(initial ?? {}));
  return {
    effectAllowed: "all",
    dropEffect: "none",
    setData: (type: string, value: string) => {
      store.set(type, value);
    },
    getData: (type: string) => store.get(type) ?? "",
  };
}

function renderSidebar(overrides: Partial<ComponentProps<typeof Sidebar>> = {}) {
  const props: ComponentProps<typeof Sidebar> = {
    me: defaultMe,
    activePage: "workbench",
    scope: { type: "inbox" } as WorkbenchScope,
    onSelectScope: vi.fn(),
    onNavigate: vi.fn(),
    onOpenQuickSave: vi.fn(),
    inboxCount: 5,
    trashCount: 2,
    pendingPlansCount: 1,
    stalePendingPlansCount: 0,
    folderTree: sampleFolderTree,
    smartListTree: sampleSmartListTree,
    tags: sampleTags,
    theme: "system",
    onCycleTheme: vi.fn(),
    onLogout: vi.fn(),
    onCreateFolder: vi.fn(),
    onEditFolder: vi.fn(),
    onMergeFolder: vi.fn(),
    onToggleFolderPrivate: vi.fn(),
    onDeleteFolder: vi.fn(),
    onCreateSmartList: vi.fn(),
    onEditSmartList: vi.fn(),
    onDeleteSmartList: vi.fn(),
    onDropItemsToFolder: vi.fn(),
    onDropItemsToTrash: vi.fn(),
    ...overrides,
  };
  return { ...render(<Sidebar {...props} />), props };
}

describe("Sidebar layout, row stability, and section headers (#80, #81, #83)", () => {
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it("pins primary top and system bottom sections on tall desktop viewports with responsive fallback and persistent DnD targets (#80)", () => {
    const onDismissDndError = vi.fn();
    const onDropItemsToFolder = vi.fn();
    const onDropItemsToTrash = vi.fn();

    renderSidebar({
      activeDrag: { kind: "items", itemIds: ["itm_1", "itm_2"] },
      dndError: "移动失败：同名目录冲突",
      onDismissDndError,
      onDropItemsToFolder,
      onDropItemsToTrash,
    });

    const nav = screen.getByRole("navigation", { name: "侧边栏导航" });
    const primary = document.querySelector<HTMLElement>('[data-sidebar-section="primary"]')!;
    const middle = document.querySelector<HTMLElement>('[data-sidebar-section="middle"]')!;
    const system = document.querySelector<HTMLElement>('[data-sidebar-section="system"]')!;

    // Fallback (mobile / short viewport): entire <nav> scrolls while middle grows naturally without shrinking.
    expect(nav).toHaveClass("overflow-y-auto", "sidebar-pin:overflow-hidden");
    expect(primary).toHaveClass("shrink-0", "border-b");
    expect(middle).toHaveClass(
      "grow",
      "shrink-0",
      "sidebar-pin:min-h-0",
      "sidebar-pin:flex-1",
      "sidebar-pin:overflow-y-auto",
    );
    expect(system).toHaveClass("shrink-0", "border-t", "sidebar-pin:py-2");

    // Brand header and account footer remain shrink-0 so they never compress in either mode.
    const aside = nav.closest("aside")!;
    expect(aside.firstElementChild).toHaveClass("shrink-0");
    expect(aside.lastElementChild).toHaveClass("shrink-0");

    // Primary, middle, and system items live in their respective sections.
    expect(within(primary).getByRole("button", { name: /全部条目/ })).toBeInTheDocument();
    const inboxDropTarget = within(primary).getByRole("button", { name: /收件箱/ });
    expect(within(primary).getByRole("button", { name: /草稿标签/ })).toBeInTheDocument();

    expect(within(middle).getByText("文件夹")).toBeInTheDocument();
    expect(within(middle).getByText("视图 (SmartList)")).toBeInTheDocument();
    expect(within(middle).getByText("正式标签")).toBeInTheDocument();

    const settingsBtn = within(system).getByRole("button", { name: /设置/ });
    expect(settingsBtn).toHaveClass("py-1.5", "sidebar-pin:py-1");
    const trashDropTarget = within(system).getByRole("button", { name: /回收站/ });

    // dndError renders outside <nav> so scroll position never hides drag-and-drop errors.
    const alert = screen.getByRole("alert");
    expect(alert).toHaveTextContent("移动失败：同名目录冲突");
    expect(nav.contains(alert)).toBe(false);
    fireEvent.click(within(alert).getByRole("button", { name: "关闭错误提示" }));
    expect(onDismissDndError).toHaveBeenCalledTimes(1);

    // Pinned Inbox and Trash drop targets remain droppable.
    const dt = createMockDataTransfer();
    const inboxDragOver = createEvent.dragOver(inboxDropTarget);
    Object.defineProperty(inboxDragOver, "dataTransfer", { value: dt });
    fireEvent(inboxDropTarget, inboxDragOver);
    expect(inboxDropTarget).toHaveAttribute("data-drop-active", "true");
    const inboxDrop = createEvent.drop(inboxDropTarget);
    Object.defineProperty(inboxDrop, "dataTransfer", { value: dt });
    fireEvent(inboxDropTarget, inboxDrop);
    expect(onDropItemsToFolder).toHaveBeenCalledWith(["itm_1", "itm_2"], null, "收件箱");

    const trashDragOver = createEvent.dragOver(trashDropTarget);
    Object.defineProperty(trashDragOver, "dataTransfer", { value: dt });
    fireEvent(trashDropTarget, trashDragOver);
    expect(trashDropTarget).toHaveAttribute("data-drop-active", "true");
    const trashDrop = createEvent.drop(trashDropTarget);
    Object.defineProperty(trashDrop, "dataTransfer", { value: dt });
    fireEvent(trashDropTarget, trashDrop);
    expect(onDropItemsToTrash).toHaveBeenCalledWith(["itm_1", "itm_2"]);
  });

  it("keeps fixed row and trailing-slot heights on Folder and SmartList rows across default, hover/focus, and menu-open states (#81)", () => {
    renderSidebar();

    const folderRow = document.querySelector<HTMLElement>('[data-folder-id="fld_net"]')!;
    const smartListRow = document.querySelector<HTMLElement>('[data-smartlist-id="smt_vid"]')!;

    for (const [row, triggerLabel] of [
      [folderRow, "文件夹操作 家庭网络"],
      [smartListRow, "视图操作 软路由视频"],
    ] as const) {
      expect(row).toHaveClass("h-7");
      expect(row).not.toHaveClass("py-1.5");

      const trailingSlot = row.querySelector<HTMLElement>("[data-row-trailing]")!;
      const triggerBtn = within(row).getByRole("button", { name: triggerLabel });
      const countSpan = row.querySelector<HTMLElement>("[data-row-count]")!;

      // Fixed heights guarantee zero vertical layout shift when swapping count <-> trigger.
      expect(trailingSlot).toHaveClass("h-5");
      expect(triggerBtn).toHaveClass("h-5", "w-5", "hidden", "group-hover:inline-flex", "group-focus-within:inline-flex");
      expect(countSpan).toHaveClass("h-5", "inline-flex", "group-hover:hidden", "group-focus-within:hidden");
      expect(countSpan).not.toHaveClass("hidden");

      // Opening context menu swaps display cleanly without conflicting display classes or changing row height classes.
      fireEvent.click(triggerBtn);
      expect(triggerBtn).toHaveAttribute("aria-expanded", "true");
      expect(triggerBtn).toHaveClass("h-5", "w-5", "inline-flex");
      expect(triggerBtn).not.toHaveClass("hidden");
      expect(countSpan).toHaveClass("h-5", "hidden");
      expect(countSpan).not.toHaveClass("inline-flex");
      expect(row).toHaveClass("h-7");

      // Toggling button again restores default state.
      fireEvent.click(triggerBtn);
      expect(triggerBtn).toHaveAttribute("aria-expanded", "false");
      expect(triggerBtn).toHaveClass("hidden", "group-hover:inline-flex", "group-focus-within:inline-flex");
      expect(countSpan).toHaveClass("inline-flex", "group-hover:hidden", "group-focus-within:hidden");
    }
  });

  it("renders higher-contrast section headers, subtle group dividers, harmonious header actions, and softer empty hints (#83)", () => {
    renderSidebar({
      folderTree: [],
      smartListTree: [],
      tags: [],
    });

    const foldersHeader = document.querySelector<HTMLElement>('[data-section-header="folders"]')!;
    const smartListsHeader = document.querySelector<HTMLElement>('[data-section-header="smartlists"]')!;
    const tagsHeader = document.querySelector<HTMLElement>('[data-section-header="tags"]')!;

    for (const header of [foldersHeader, smartListsHeader, tagsHeader]) {
      expect(header).toHaveClass("font-semibold", "text-zinc-600", "dark:text-zinc-300");
      expect(header).not.toHaveClass("text-zinc-400");
    }

    // Subtle dividers separate SmartLists and Tags groups inside the middle section.
    const smartListsGroup = document.querySelector<HTMLElement>('[data-sidebar-group="smartlists"]')!;
    const tagsGroup = document.querySelector<HTMLElement>('[data-sidebar-group="tags"]')!;
    for (const group of [smartListsGroup, tagsGroup]) {
      expect(group).toHaveClass("border-t", "border-zinc-200/70", "pt-3", "dark:border-zinc-800/70");
    }

    // Empty hints stay visibly softer than section headers in both light and dark modes.
    for (const emptyText of ["暂无文件夹", "暂无纯查询视图", "暂无正式标签"]) {
      const hint = screen.getByText(emptyText);
      expect(hint).toHaveClass("text-zinc-400", "dark:text-zinc-500");
      expect(hint).not.toHaveClass("font-semibold");
    }

    // Header action controls use harmonious contrast.
    expect(screen.getByRole("button", { name: "新建根文件夹" })).toHaveClass("text-zinc-500", "dark:text-zinc-400");
    expect(screen.getByRole("button", { name: "新建 SmartList 视图" })).toHaveClass("text-zinc-500", "dark:text-zinc-400");
    expect(screen.getByRole("button", { name: "标签管理" })).toHaveClass("text-zinc-500", "dark:text-zinc-400");
  });
});
