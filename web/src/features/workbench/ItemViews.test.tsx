import { useState } from "react";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { FolderDTO, FolderTreeNodeDTO, ItemDTO, SmartListDTO, TagDTO } from "../../lib/types";
import { WORKBENCH_VIEW_MODE_STORAGE_KEY } from "../../lib/viewMode";
import { ItemViews } from "./ItemViews";
import { WorkbenchPage } from "./WorkbenchPage";
import type { WorkbenchScope } from "./Sidebar";

const SAMPLE_TAG: TagDTO = {
  id: "tag_01JROUTER",
  name: "tech/soft-router",
  aliases: ["软路由"],
  status: "formal",
  description: "",
  created_at: "2026-12-01T00:00:00Z",
  updated_at: "2026-12-01T00:00:00Z",
};

const SAMPLE_ITEMS: ItemDTO[] = [
  {
    id: "itm_01JDOCS",
    url: "https://www.docs.rs/tokio/latest/tokio/",
    canonical_key: "url:https://www.docs.rs/tokio/latest/tokio/",
    platform: "web",
    kind: "link",
    title: "Tokio Async Runtime Docs",
    original_title: "Tokio Async Runtime Docs",
    note: "重点看 runtime 调度章节",
    folder_id: "fld_01JTECH",
    folder_name: "技术文档",
    ai_summary: "这是一段不应出现在普通表格里的密集摘要文本",
    meta: {
      description: "Dense meta description that should stay out of Table View",
      primary_language: "Rust",
      stars: 28500,
    },
    capture_channel: "web",
    created_at: "2026-12-22T08:00:00Z",
    updated_at: "2026-12-22T08:00:00Z",
    tags: [SAMPLE_TAG],
  },
  {
    id: "itm_01JINBOX",
    url: "https://github.com/example/openwrt-tool",
    canonical_key: "github:repo:example/openwrt-tool",
    platform: "github",
    kind: "repo",
    title: "example/openwrt-tool",
    original_title: "example/openwrt-tool",
    note: "",
    thumbnail_path: "itm_01JINBOX.webp",
    meta: {
      primary_language: "Go",
      stars: 1280,
      archived: true,
      description: "Lightweight router helper",
    },
    capture_channel: "import",
    created_at: "2026-12-19T08:00:00Z",
    updated_at: "2026-12-19T08:00:00Z",
    tags: [],
  },
];

describe("ItemViews (#59, #82, #84)", () => {
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it.each(["list", "card", "table"] as const)(
    "renders dimmed clickable URL in %s view without selecting the row",
    (mode) => {
      const fetchSpy = vi.spyOn(globalThis, "fetch").mockResolvedValue(new Response("{}"));
      const onSelectItem = vi.fn();

      render(
        <ItemViews
          items={SAMPLE_ITEMS}
          viewMode={mode}
          selectedIds={new Set()}
          onToggleSelectId={vi.fn()}
          onSelectItem={onSelectItem}
          onClickFolder={vi.fn()}
          onClickTag={vi.fn()}
        />,
      );

      const urlLink = screen.getByRole("link", { name: "docs.rs/tokio/latest/tokio" });
      expect(urlLink).toHaveAttribute("href", "https://www.docs.rs/tokio/latest/tokio/");
      expect(urlLink).toHaveAttribute("target", "_blank");
      expect(urlLink).toHaveAttribute("rel", "noopener noreferrer");
      expect(urlLink).toHaveAttribute("title", "https://www.docs.rs/tokio/latest/tokio/");
      expect(urlLink.className).toContain("font-mono");
      expect(urlLink.className).toContain("text-[11px]");
      expect(urlLink.className).toContain("text-zinc-400");
      expect(urlLink.className).toContain("dark:text-zinc-500");
      expect(urlLink.className).toContain("hover:underline");
      expect(urlLink.className).toContain("hover:text-zinc-700");
      expect(urlLink.className).toContain("dark:hover:text-zinc-200");

      // Clicking the URL opens externally and triggers missing thumbnail backfill without selecting row.
      fireEvent.click(urlLink);
      expect(onSelectItem).not.toHaveBeenCalled();
      expect(fetchSpy).toHaveBeenCalledWith(
        "/api/v1/items/itm_01JDOCS/thumbnail/refresh",
        expect.objectContaining({ method: "POST", keepalive: true }),
      );
    },
  );

  it.each(["list", "card"] as const)(
    "places folder, tags, and compact metadata above the dimmed URL in %s view while keeping AI summary and highlights readable",
    (mode) => {
      const matchedItem: ItemDTO = {
        ...SAMPLE_ITEMS[0],
        matches: [
          {
            field: "note",
            snippet: "重点看 runtime 调度章节",
            ranges: [{ start: 4, end: 11 }],
          },
        ],
      };

      const { rerender } = render(
        <ItemViews
          items={[SAMPLE_ITEMS[0]]}
          viewMode={mode}
          selectedIds={new Set()}
          onToggleSelectId={vi.fn()}
          onSelectItem={vi.fn()}
          onClickFolder={vi.fn()}
          onClickTag={vi.fn()}
        />,
      );

      const title = screen.getByRole("heading", { name: "Tokio Async Runtime Docs" });
      const folderBtn = screen.getByRole("button", { name: "技术文档" });
      const tagBtn = screen.getByRole("button", { name: "#tech/soft-router" });
      const urlLink = screen.getByRole("link", { name: "docs.rs/tokio/latest/tokio" });
      const summary = screen.getByText("这是一段不应出现在普通表格里的密集摘要文本");

      expect(title.compareDocumentPosition(folderBtn) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
      expect(title.compareDocumentPosition(tagBtn) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
      expect(folderBtn.compareDocumentPosition(urlLink) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
      expect(tagBtn.compareDocumentPosition(urlLink) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();
      expect(urlLink.compareDocumentPosition(summary) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy();

      rerender(
        <ItemViews
          items={[matchedItem]}
          viewMode={mode}
          selectedIds={new Set()}
          onToggleSelectId={vi.fn()}
          onSelectItem={vi.fn()}
          onClickFolder={vi.fn()}
          onClickTag={vi.fn()}
        />,
      );

      expect(screen.getByText("命中：笔记")).toBeInTheDocument();
      expect(screen.getByText("runtime").tagName.toLowerCase()).toBe("mark");
    },
  );

  it.each(["list", "card", "table"] as const)(
    "makes folder and Inbox badges clickable in %s view without opening the detail drawer",
    (mode) => {
      const onSelectItem = vi.fn();
      const onClickFolder = vi.fn();

      render(
        <ItemViews
          items={SAMPLE_ITEMS}
          viewMode={mode}
          selectedIds={new Set()}
          onToggleSelectId={vi.fn()}
          onSelectItem={onSelectItem}
          onClickFolder={onClickFolder}
          onClickTag={vi.fn()}
        />,
      );

      const folderBtn = screen.getByRole("button", { name: "技术文档" });
      expect(folderBtn).toHaveAttribute("type", "button");
      expect(folderBtn.className).toContain("hover:bg-zinc-200/80");
      expect(folderBtn.className).toContain("dark:hover:bg-zinc-700");
      expect(folderBtn.className).toContain("focus-visible:ring-2");

      fireEvent.click(folderBtn);
      expect(onClickFolder).toHaveBeenCalledWith("fld_01JTECH");
      expect(onSelectItem).not.toHaveBeenCalled();

      const inboxBtn = screen.getByRole("button", { name: "Inbox" });
      expect(inboxBtn).toHaveAttribute("type", "button");
      expect(inboxBtn.className).toContain("hover:bg-zinc-100");
      expect(inboxBtn.className).toContain("dark:hover:bg-zinc-800");
      expect(inboxBtn.className).toContain("focus-visible:ring-2");

      fireEvent.click(inboxBtn);
      expect(onClickFolder).toHaveBeenCalledWith(null);
      expect(onSelectItem).not.toHaveBeenCalled();
    },
  );

  it("renders non-interactive folder and Inbox spans when onClickFolder is omitted", () => {
    render(
      <ItemViews
        items={SAMPLE_ITEMS}
        viewMode="list"
        selectedIds={new Set()}
        onToggleSelectId={vi.fn()}
        onSelectItem={vi.fn()}
        onClickTag={vi.fn()}
      />,
    );

    expect(screen.queryByRole("button", { name: "技术文档" })).not.toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Inbox" })).not.toBeInTheDocument();
    expect(screen.getByText("技术文档")).toBeInTheDocument();
    expect(screen.getByText("Inbox")).toBeInTheDocument();
  });

  it("renders Table View with dedicated 条目/文件夹/标签/时间 columns, no Stars or Language columns, and no dense excerpt row", () => {
    const onClickTag = vi.fn();
    render(
      <ItemViews
        items={SAMPLE_ITEMS}
        viewMode="table"
        selectedIds={new Set()}
        onToggleSelectId={vi.fn()}
        onSelectItem={vi.fn()}
        onClickTag={onClickTag}
      />,
    );

    const headers = screen.getAllByRole("columnheader").map((th) => th.textContent?.trim());
    expect(headers).toEqual(["", "条目", "文件夹", "标签", "时间"]);
    expect(screen.queryByText("语言 / 类型")).not.toBeInTheDocument();
    expect(screen.queryByText("Stars")).not.toBeInTheDocument();
    expect(screen.queryByText("仓库 / 条目")).not.toBeInTheDocument();

    // Dense excerpt/summary lines are omitted in general Table View when there is no search match.
    expect(
      screen.queryByText("这是一段不应出现在普通表格里的密集摘要文本"),
    ).not.toBeInTheDocument();
    expect(
      screen.queryByText("Dense meta description that should stay out of Table View"),
    ).not.toBeInTheDocument();
    expect(screen.queryByText("Lightweight router helper")).not.toBeInTheDocument();

    // Dedicated folder and tag cells render cleanly.
    const rows = screen.getAllByRole("row");
    const firstRowCells = within(rows[1]).getAllByRole("cell");
    expect(within(firstRowCells[1]).getByText("Tokio Async Runtime Docs")).toBeInTheDocument();
    expect(within(firstRowCells[1]).getByText("docs.rs/tokio/latest/tokio")).toBeInTheDocument();
    expect(within(firstRowCells[2]).getByText("技术文档")).toBeInTheDocument();
    const tagButton = within(firstRowCells[3]).getByRole("button", { name: "#tech/soft-router" });
    expect(tagButton).toBeInTheDocument();
    fireEvent.click(tagButton);
    expect(onClickTag).toHaveBeenCalledWith(SAMPLE_TAG.id);
    expect(within(firstRowCells[4]).getByText("2026-12-22")).toBeInTheDocument();

    // Inbox row renders muted Inbox badge in the folder column.
    const secondRowCells = within(rows[2]).getAllByRole("cell");
    expect(within(secondRowCells[2]).getByText("Inbox")).toBeInTheDocument();
    expect(within(secondRowCells[4]).getByText("2026-12-19")).toBeInTheDocument();
  });

  it("shows HighlightedMatches in Table View when active search matches are present", () => {
    const matchedItem: ItemDTO = {
      ...SAMPLE_ITEMS[0],
      matches: [
        {
          field: "note",
          snippet: "重点看 runtime 调度章节",
          ranges: [{ start: 4, end: 11 }],
        },
      ],
    };

    render(
      <ItemViews
        items={[matchedItem]}
        viewMode="table"
        selectedIds={new Set()}
        onToggleSelectId={vi.fn()}
        onSelectItem={vi.fn()}
        onClickTag={vi.fn()}
      />,
    );

    expect(screen.getByText("命中：笔记")).toBeInTheDocument();
    expect(screen.getByText("runtime").tagName.toLowerCase()).toBe("mark");
  });

  it("renders restore and purge actions in Table View when viewing Trash", () => {
    const onRestoreItem = vi.fn();
    const onPurgeItem = vi.fn();
    const onSelectItem = vi.fn();

    render(
      <ItemViews
        items={[SAMPLE_ITEMS[0]]}
        viewMode="table"
        selectedIds={new Set()}
        onToggleSelectId={vi.fn()}
        onSelectItem={onSelectItem}
        onClickTag={vi.fn()}
        isTrash
        onRestoreItem={onRestoreItem}
        onPurgeItem={onPurgeItem}
      />,
    );

    const headers = screen.getAllByRole("columnheader").map((th) => th.textContent?.trim());
    expect(headers).toEqual(["条目", "文件夹", "标签", "操作"]);

    fireEvent.click(screen.getByRole("button", { name: "还原" }));
    expect(onRestoreItem).toHaveBeenCalledWith(SAMPLE_ITEMS[0]);
    expect(onSelectItem).not.toHaveBeenCalled();

    fireEvent.click(screen.getByRole("button", { name: "彻底清除" }));
    expect(onPurgeItem).toHaveBeenCalledWith(SAMPLE_ITEMS[0]);
    expect(onSelectItem).not.toHaveBeenCalled();
  });

  it("renders non-http URLs safely as non-clickable text", () => {
    const unsafeItem: ItemDTO = {
      ...SAMPLE_ITEMS[0],
      id: "itm_01JUNSAFE",
      url: "javascript:alert(1)",
    };

    render(
      <ItemViews
        items={[unsafeItem]}
        viewMode="list"
        selectedIds={new Set()}
        onToggleSelectId={vi.fn()}
        onSelectItem={vi.fn()}
        onClickTag={vi.fn()}
      />,
    );

    expect(screen.getByText("javascript:alert(1)").tagName.toLowerCase()).toBe("span");
    expect(screen.queryByRole("link", { name: "javascript:alert(1)" })).not.toBeInTheDocument();
  });
});

describe("WorkbenchPage view mode persistence (#59)", () => {
  const folders: FolderDTO[] = [
    {
      id: "fld_01JTECH",
      name: "技术文档",
      icon: "",
      sort_order: 0,
      is_private: false,
      item_count: 1,
      subtree_item_count: 1,
      created_at: "2026-12-01T00:00:00Z",
      updated_at: "2026-12-01T00:00:00Z",
    },
  ];
  const folderTree: FolderTreeNodeDTO[] = [{ ...folders[0], children: [] }];
  const smartLists: SmartListDTO[] = [
    {
      id: "smt_01JCARD",
      name: "B站视频",
      icon: "",
      query_ast: { field: "kind", op: "eq", value: "video" },
      effective_query_ast: { field: "kind", op: "eq", value: "video" },
      query_text: "kind=video",
      effective_text: "kind=video",
      view_mode: "card",
      sort_by: "created_at",
      sort_dir: "desc",
      sort_order: 0,
      item_count: 1,
      created_at: "2026-12-20T00:00:00Z",
      updated_at: "2026-12-20T00:00:00Z",
    },
  ];

  beforeEach(() => {
    window.localStorage.clear();
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const url = typeof input === "string" ? input : input instanceof URL ? input.toString() : input.url;
      if (url.includes("/api/v1/smartlists/smt_01JCARD/items")) {
        return new Response(
          JSON.stringify({
            smartlist: smartLists[0],
            items: [SAMPLE_ITEMS[0]],
            total: 1,
            limit: 50,
            offset: 0,
          }),
          { status: 200, headers: { "Content-Type": "application/json" } },
        );
      }
      return new Response(
        JSON.stringify({
          items: SAMPLE_ITEMS,
          total: SAMPLE_ITEMS.length,
          limit: 50,
          offset: 0,
        }),
        { status: 200, headers: { "Content-Type": "application/json" } },
      );
    });
  });

  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
    window.localStorage.clear();
  });

  function Harness({
    initialScope,
    onSelectItem = vi.fn(),
  }: {
    initialScope: WorkbenchScope;
    onSelectItem?: (item: ItemDTO | null) => void;
  }) {
    const [scope, setScope] = useState<WorkbenchScope>(initialScope);
    return (
      <div>
        <nav aria-label="test-scopes">
          <button type="button" onClick={() => setScope({ type: "all" })}>
            scope-all
          </button>
          <button type="button" onClick={() => setScope({ type: "inbox" })}>
            scope-inbox
          </button>
          <button type="button" onClick={() => setScope({ type: "folder", folderId: "fld_01JTECH" })}>
            scope-folder
          </button>
          <button type="button" onClick={() => setScope({ type: "tag", tagId: SAMPLE_TAG.id })}>
            scope-tag
          </button>
          <button type="button" onClick={() => setScope({ type: "trash" })}>
            scope-trash
          </button>
          <button type="button" onClick={() => setScope({ type: "smartlist", smartListId: "smt_01JCARD" })}>
            scope-smartlist
          </button>
        </nav>
        <WorkbenchPage
          scope={scope}
          onSelectScope={setScope}
          searchQueryText=""
          onSearchQueryTextChange={vi.fn()}
          onOpenCommandPalette={vi.fn()}
          onOpenQuickSave={vi.fn()}
          selectedItem={null}
          onSelectItem={onSelectItem}
          folders={folders}
          folderTree={folderTree}
          smartLists={smartLists}
          tags={[SAMPLE_TAG]}
          onEditSmartList={vi.fn()}
          onCreateChildSmartList={vi.fn()}
          onSaveAsSmartList={vi.fn()}
        />
      </div>
    );
  }

  function renderHarness(
    initialScope: WorkbenchScope = { type: "all" },
    onSelectItem?: (item: ItemDTO | null) => void,
  ) {
    const qc = new QueryClient({
      defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    return render(
      <QueryClientProvider client={qc}>
        <Harness initialScope={initialScope} onSelectItem={onSelectItem} />
      </QueryClientProvider>,
    );
  }

  it("persists chosen view mode across all/inbox/folder/tag/trash and reloads while honoring SmartList saved view_mode", async () => {
    const firstRender = renderHarness({ type: "all" });
    expect(await screen.findByText("Tokio Async Runtime Docs")).toBeInTheDocument();

    const switcher = screen.getByRole("group", { name: "切换展示视图" });
    expect(within(switcher).getByRole("button", { name: "列表" })).toHaveAttribute("aria-pressed", "true");
    expect(within(switcher).getByRole("button", { name: "卡片" })).toBeInTheDocument();
    expect(within(switcher).getByRole("button", { name: "表格" })).toBeInTheDocument();

    // Select Table view on "all" scope -> persists to localStorage.
    fireEvent.click(within(switcher).getByRole("button", { name: "表格" }));
    expect(window.localStorage.getItem(WORKBENCH_VIEW_MODE_STORAGE_KEY)).toBe("table");
    expect(within(switcher).getByRole("button", { name: "表格" })).toHaveAttribute("aria-pressed", "true");

    // Switching between regular scopes preserves Table view.
    for (const btnName of ["scope-folder", "scope-inbox", "scope-tag", "scope-trash"]) {
      fireEvent.click(screen.getByRole("button", { name: btnName }));
      expect(within(switcher).getByRole("button", { name: "表格" })).toHaveAttribute("aria-pressed", "true");
      expect(await screen.findByRole("table")).toBeInTheDocument();
    }

    // Switching to SmartList honors its saved view_mode ("card") without clobbering localStorage.
    fireEvent.click(screen.getByRole("button", { name: "scope-smartlist" }));
    expect(within(switcher).getByRole("button", { name: "卡片" })).toHaveAttribute("aria-pressed", "true");
    expect(window.localStorage.getItem(WORKBENCH_VIEW_MODE_STORAGE_KEY)).toBe("table");

    // Temporarily toggling SmartList layout does not overwrite regular-scope localStorage preference.
    fireEvent.click(within(switcher).getByRole("button", { name: "列表" }));
    expect(within(switcher).getByRole("button", { name: "列表" })).toHaveAttribute("aria-pressed", "true");
    expect(window.localStorage.getItem(WORKBENCH_VIEW_MODE_STORAGE_KEY)).toBe("table");

    // Returning to regular scope restores persisted Table view.
    fireEvent.click(screen.getByRole("button", { name: "scope-folder" }));
    expect(within(switcher).getByRole("button", { name: "表格" })).toHaveAttribute("aria-pressed", "true");

    // Simulated reload starts in persisted Table view.
    firstRender.unmount();
    renderHarness({ type: "all" });
    expect(await screen.findByRole("table")).toBeInTheDocument();
    const reloadedSwitcher = screen.getByRole("group", { name: "切换展示视图" });
    expect(within(reloadedSwitcher).getByRole("button", { name: "表格" })).toHaveAttribute(
      "aria-pressed",
      "true",
    );
  });

  it("filters by folder or Inbox and resets pagination to page 1 when clicking badges without opening detail drawer (#84)", async () => {
    const requestedUrls: string[] = [];
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const url = typeof input === "string" ? input : input instanceof URL ? input.toString() : input.url;
      requestedUrls.push(url);
      return new Response(
        JSON.stringify({
          items: SAMPLE_ITEMS,
          total: 60,
          limit: 50,
          offset: 0,
        }),
        { status: 200, headers: { "Content-Type": "application/json" } },
      );
    });

    const onSelectItem = vi.fn();
    renderHarness({ type: "all" }, onSelectItem);
    expect(await screen.findByText("Tokio Async Runtime Docs")).toBeInTheDocument();

    // Advance to page 2 (offset=50) first to confirm clicking a badge resets pagination to offset=0.
    fireEvent.click(screen.getByRole("button", { name: "下一页" }));
    await waitFor(() => {
      expect(requestedUrls.some((u) => u.includes("offset=50"))).toBe(true);
    });
    const folderBadgePage2 = await screen.findByRole("button", { name: "技术文档" });

    // Click folder badge -> switches scope to folder, queries offset=0, does not open detail drawer.
    fireEvent.click(folderBadgePage2);
    expect(screen.getByRole("heading", { level: 1, name: "技术文档" })).toBeInTheDocument();
    await waitFor(() => {
      const last = requestedUrls[requestedUrls.length - 1];
      expect(last).toContain("folder_id=fld_01JTECH");
      expect(last).toContain("offset=0");
    });

    // Advance to page 2 inside folder scope, then click Inbox badge -> switches to inbox with offset=0.
    fireEvent.click(await screen.findByRole("button", { name: "下一页" }));
    await waitFor(() => {
      const last = requestedUrls[requestedUrls.length - 1];
      expect(last).toContain("folder_id=fld_01JTECH");
      expect(last).toContain("offset=50");
    });

    fireEvent.click(await screen.findByRole("button", { name: "Inbox" }));
    expect(screen.getByRole("heading", { level: 1, name: "收件箱" })).toBeInTheDocument();
    await waitFor(() => {
      const last = requestedUrls[requestedUrls.length - 1];
      expect(last).toContain("inbox=true");
      expect(last).toContain("offset=0");
    });

    // Advance to page 2 inside inbox scope, then click Inbox badge again -> stays in inbox and resets offset=0.
    fireEvent.click(await screen.findByRole("button", { name: "下一页" }));
    await waitFor(() => {
      const last = requestedUrls[requestedUrls.length - 1];
      expect(last).toContain("inbox=true");
      expect(last).toContain("offset=50");
    });

    fireEvent.click(await screen.findByRole("button", { name: "Inbox" }));
    await waitFor(() => {
      const last = requestedUrls[requestedUrls.length - 1];
      expect(last).toContain("inbox=true");
      expect(last).toContain("offset=0");
    });
    expect(onSelectItem).not.toHaveBeenCalled();
  });

  it("renders sticky table headers inside an overflow-auto scroll container (#92)", () => {
    render(
      <ItemViews
        items={SAMPLE_ITEMS}
        viewMode="table"
        selectedIds={new Set()}
        onToggleSelectId={vi.fn()}
        onSelectItem={vi.fn()}
        onClickTag={vi.fn()}
      />,
    );

    const table = screen.getByRole("table");
    const scrollWrapper = table.parentElement;
    expect(scrollWrapper?.className).toContain("overflow-auto");

    const headers = screen.getAllByRole("columnheader");
    for (const th of headers) {
      expect(th.className).toContain("sticky");
      expect(th.className).toContain("top-0");
      expect(th.className).toContain("bg-zinc-50");
      expect(th.className).toContain("dark:bg-zinc-900");
    }
  });

  it("persists page size in localStorage, updates API limit, and resets offset to 0 (#91)", async () => {
    const requestedUrls: string[] = [];
    vi.spyOn(globalThis, "fetch").mockImplementation(async (input) => {
      const url = typeof input === "string" ? input : input instanceof URL ? input.toString() : input.url;
      requestedUrls.push(url);
      return new Response(
        JSON.stringify({
          items: SAMPLE_ITEMS,
          total: 120,
          limit: 50,
          offset: 0,
        }),
        { status: 200, headers: { "Content-Type": "application/json" } },
      );
    });

    const firstRender = renderHarness({ type: "all" });
    expect(await screen.findByText("Tokio Async Runtime Docs")).toBeInTheDocument();

    // Go to page 2 first
    fireEvent.click(screen.getByRole("button", { name: "下一页" }));
    await waitFor(() => {
      expect(requestedUrls.some((u) => u.includes("offset=50"))).toBe(true);
    });

    // Switch page size to 20 -> persists, requests limit=20, resets offset=0
    const select = await screen.findByRole("combobox", { name: "每页显示条数" });
    fireEvent.change(select, { target: { value: "20" } });
    expect(window.localStorage.getItem("mh_workbench_page_size")).toBe("20");
    await waitFor(() => {
      const last = requestedUrls[requestedUrls.length - 1];
      expect(last).toContain("limit=20");
      expect(last).toContain("offset=0");
    });

    // Simulated reload uses persisted page size 20
    firstRender.unmount();
    renderHarness({ type: "all" });
    expect(await screen.findByRole("combobox", { name: "每页显示条数" })).toHaveValue("20");
  });

  it("renders floating sticky batch action bar in list mode and docked bar in table mode (#94)", async () => {
    renderHarness({ type: "all" });
    expect(await screen.findByText("Tokio Async Runtime Docs")).toBeInTheDocument();

    expect(screen.queryByRole("region", { name: "批量操作栏" })).not.toBeInTheDocument();

    // Check an item in list mode -> sticky bottom bar appears
    const checkbox = screen.getByRole("checkbox", { name: "选择条目 Tokio Async Runtime Docs" });
    fireEvent.click(checkbox);

    const listBar = screen.getByRole("region", { name: "批量操作栏" });
    expect(listBar).toHaveTextContent("已选 1 项");
    expect(listBar.className).toContain("sticky");
    expect(listBar.className).toContain("bottom-3");
    expect(listBar.className).toContain("bg-white/95");

    // Switch to table mode -> bar stays visible and docked cleanly without hiding rows
    const switcher = screen.getByRole("group", { name: "切换展示视图" });
    fireEvent.click(within(switcher).getByRole("button", { name: "表格" }));
    const tableBar = await screen.findByRole("region", { name: "批量操作栏" });
    expect(tableBar).toHaveTextContent("已选 1 项");
    expect(tableBar.className).toContain("shrink-0");

    // Cancel clears selection and hides the bar
    fireEvent.click(within(tableBar).getByRole("button", { name: "取消选择" }));
    expect(screen.queryByRole("region", { name: "批量操作栏" })).not.toBeInTheDocument();
  });
});
