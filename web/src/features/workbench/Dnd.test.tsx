import { afterEach, describe, expect, it, vi } from "vitest";
import { act, cleanup, createEvent, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { App } from "../../App";

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function createMockDataTransfer() {
  const store = new Map<string, string>();
  return {
    effectAllowed: "all",
    dropEffect: "none",
    setData: (type: string, value: string) => {
      store.set(type, value);
    },
    getData: (type: string) => store.get(type) ?? "",
    setDragImage: vi.fn(),
  };
}

function dispatchDragEvent(
  el: Element,
  type: "dragStart" | "dragOver" | "drop" | "dragEnd",
  options: { dataTransfer?: ReturnType<typeof createMockDataTransfer>; clientY?: number } = {},
) {
  const evt = createEvent[type](el);
  if (options.dataTransfer !== undefined) {
    Object.defineProperty(evt, "dataTransfer", {
      value: options.dataTransfer,
      configurable: true,
    });
  }
  if (options.clientY !== undefined) {
    Object.defineProperty(evt, "clientY", {
      value: options.clientY,
      configurable: true,
    });
  }
  fireEvent(el, evt);
}

interface RecordedCall {
  method: string;
  path: string;
  body?: unknown;
}

function setupDndApp(overrides?: Record<string, (req: RecordedCall) => Response>) {
  const calls: RecordedCall[] = [];

  const folderTreePayload = {
    structure_version: 10,
    inbox_count: 2,
    trash_count: 0,
    folders: [
      {
        id: "fld_tech",
        name: "技术",
        icon: "",
        sort_order: 0,
        is_private: false,
        item_count: 0,
        subtree_item_count: 1,
        created_at: "2026-12-01T00:00:00Z",
        updated_at: "2026-12-01T00:00:00Z",
      },
      {
        id: "fld_net",
        parent_id: "fld_tech",
        name: "家庭网络",
        icon: "",
        sort_order: 0,
        is_private: false,
        item_count: 1,
        subtree_item_count: 1,
        created_at: "2026-12-01T00:00:00Z",
        updated_at: "2026-12-01T00:00:00Z",
      },
      {
        id: "fld_design",
        name: "设计",
        icon: "",
        sort_order: 1,
        is_private: false,
        item_count: 0,
        subtree_item_count: 0,
        created_at: "2026-12-01T00:00:00Z",
        updated_at: "2026-12-01T00:00:00Z",
      },
    ],
    tree: [
      {
        id: "fld_tech",
        name: "技术",
        icon: "",
        sort_order: 0,
        is_private: false,
        item_count: 0,
        subtree_item_count: 1,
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
            item_count: 1,
            subtree_item_count: 1,
            created_at: "2026-12-01T00:00:00Z",
            updated_at: "2026-12-01T00:00:00Z",
            children: [],
          },
        ],
      },
      {
        id: "fld_design",
        name: "设计",
        icon: "",
        sort_order: 1,
        is_private: false,
        item_count: 0,
        subtree_item_count: 0,
        created_at: "2026-12-01T00:00:00Z",
        updated_at: "2026-12-01T00:00:00Z",
        children: [],
      },
    ],
  };

  const sampleItems = [
    {
      id: "itm_one",
      url: "https://docs.rs/tokio/latest/tokio/",
      canonical_key: "url:docs.rs/tokio/latest/tokio/",
      platform: "web",
      kind: "link",
      title: "Tokio Docs",
      original_title: "Tokio Docs",
      note: "",
      folder_id: "fld_net",
      folder_name: "家庭网络",
      meta: {},
      capture_channel: "web",
      created_at: "2026-12-20T08:00:00Z",
      updated_at: "2026-12-20T08:00:00Z",
      tags: [],
    },
    {
      id: "itm_two",
      url: "https://github.com/example/router",
      canonical_key: "github:repo:example/router",
      platform: "github",
      kind: "repo",
      title: "example/router",
      original_title: "example/router",
      note: "",
      meta: {},
      capture_channel: "web",
      created_at: "2026-12-19T08:00:00Z",
      updated_at: "2026-12-19T08:00:00Z",
      tags: [],
    },
  ];

  vi.spyOn(globalThis, "fetch").mockImplementation(async (input, init) => {
    const rawUrl =
      typeof input === "string"
        ? input
        : input instanceof URL
          ? input.toString()
          : input.url;
    const method = (
      init?.method ?? (input instanceof Request ? input.method : "GET")
    ).toUpperCase();
    const rawBody =
      init?.body ??
      (input instanceof Request && method !== "GET"
        ? await input.clone().text()
        : undefined);
    let parsedBody: unknown;
    if (typeof rawBody === "string" && rawBody.trim()) {
      try {
        parsedBody = JSON.parse(rawBody);
      } catch {
        parsedBody = rawBody;
      }
    }
    const pathname = new URL(rawUrl, "http://localhost").pathname;
    const key = `${method} ${pathname}`;
    const call: RecordedCall = { method, path: pathname, body: parsedBody };
    calls.push(call);

    if (overrides?.[key]) {
      return overrides[key](call);
    }

    switch (key) {
      case "GET /api/v1/auth/me":
        return jsonResponse({
          actor: "ogas",
          auth_method: "session",
          scope: "admin",
          totp_enabled: false,
          version: "dev",
        });
      case "GET /api/v1/folders":
        return jsonResponse(folderTreePayload);
      case "POST /api/v1/folders/reorder":
        return jsonResponse({ ...folderTreePayload, structure_version: 11 });
      case "GET /api/v1/tags":
        return jsonResponse({
          stats: {
            formal_count: 0,
            draft_count: 0,
            overdue_draft_count: 0,
            needs_cleanup: false,
          },
          tags: [],
        });
      case "GET /api/v1/smartlists":
        return jsonResponse({ smartlists: [], tree: [] });
      case "GET /api/v1/plans":
        return jsonResponse({
          current_structure_version: 10,
          total: 0,
          limit: 20,
          offset: 0,
          plans: [],
        });
      case "GET /api/v1/settings":
        return jsonResponse({
          proxy: { default_url: "", no_proxy: [], scopes: {} },
          webdav: { enabled: false, retention_count: 30 },
          ui: { language: "zh-CN", theme: "system" },
        });
      case "GET /api/v1/items":
        return jsonResponse({
          items: sampleItems,
          total: sampleItems.length,
          limit: 50,
          offset: 0,
        });
      case "PATCH /api/v1/items/itm_one":
        return jsonResponse({
          ...sampleItems[0],
          folder_id: (parsedBody as { folder_id?: string | null })?.folder_id ?? undefined,
        });
      case "POST /api/v1/items/batch":
        return jsonResponse({ updated: 2 });
      case "DELETE /api/v1/items/itm_one":
      case "DELETE /api/v1/items/itm_two":
        return jsonResponse({ ok: true });
      default:
        return jsonResponse({ ok: true });
    }
  });

  window.history.pushState({}, "", "/");
  window.localStorage.clear();
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
  });
  const view = render(
    <QueryClientProvider client={qc}>
      <App />
    </QueryClientProvider>,
  );

  return { calls, ...view };
}

describe("Drag-and-drop for Folders and Items (#62)", () => {
  afterEach(() => {
    cleanup();
    vi.useRealTimers();
    vi.restoreAllMocks();
    window.localStorage.clear();
  });

  it("supports folder sibling reorder, nesting, moving to root, cycle rejection, auto-expand, and 409 error feedback", async () => {
    const { calls } = setupDndApp();
    expect(await screen.findByText("Tokio Docs")).toBeInTheDocument();

    const techRow = document.querySelector<HTMLElement>('[data-folder-id="fld_tech"]')!;
    const netRow = document.querySelector<HTMLElement>('[data-folder-id="fld_net"]')!;
    const designRow = document.querySelector<HTMLElement>('[data-folder-id="fld_design"]')!;

    vi.spyOn(techRow, "getBoundingClientRect").mockReturnValue({
      top: 100,
      bottom: 140,
      height: 40,
      left: 0,
      right: 200,
      width: 200,
      x: 0,
      y: 100,
      toJSON: () => ({}),
    });
    vi.spyOn(netRow, "getBoundingClientRect").mockReturnValue({
      top: 140,
      bottom: 180,
      height: 40,
      left: 0,
      right: 200,
      width: 200,
      x: 0,
      y: 140,
      toJSON: () => ({}),
    });

    // 1. Reorder sibling: drag 设计 onto top zone (<25%) of 技术 -> before indicator + POST /folders/reorder
    const dtReorder = createMockDataTransfer();
    dispatchDragEvent(designRow, "dragStart", { dataTransfer: dtReorder });
    dispatchDragEvent(techRow, "dragOver", { dataTransfer: dtReorder, clientY: 104 });
    expect(techRow.querySelector('[data-drop-indicator="before"]')).toBeInTheDocument();
    dispatchDragEvent(techRow, "drop", { dataTransfer: dtReorder, clientY: 104 });

    await waitFor(() => {
      expect(calls).toContainEqual({
        method: "POST",
        path: "/api/v1/folders/reorder",
        body: { parent_id: null, ordered_ids: ["fld_design", "fld_tech"] },
      });
    });

    // 2. Nest folder: drag 设计 onto middle zone (50%) of 技术 -> parent_id = fld_tech
    const dtNest = createMockDataTransfer();
    dispatchDragEvent(designRow, "dragStart", { dataTransfer: dtNest });
    dispatchDragEvent(techRow, "dragOver", { dataTransfer: dtNest, clientY: 120 });
    expect(techRow).toHaveAttribute("data-drop-position", "inside");
    dispatchDragEvent(techRow, "drop", { dataTransfer: dtNest, clientY: 120 });

    await waitFor(() => {
      expect(calls).toContainEqual({
        method: "POST",
        path: "/api/v1/folders/reorder",
        body: { parent_id: "fld_tech", ordered_ids: ["fld_net", "fld_design"] },
      });
    });

    // 3. Cycle rejection: drag 技术 onto its descendant 家庭网络 -> invalid indicator & NO API call
    const reorderCountBeforeCycle = calls.filter((c) => c.path === "/api/v1/folders/reorder").length;
    const dtCycle = createMockDataTransfer();
    dispatchDragEvent(techRow, "dragStart", { dataTransfer: dtCycle });
    dispatchDragEvent(netRow, "dragOver", { dataTransfer: dtCycle, clientY: 160 });
    expect(netRow).toHaveAttribute("data-drop-invalid", "true");
    dispatchDragEvent(netRow, "drop", { dataTransfer: dtCycle, clientY: 160 });
    expect(calls.filter((c) => c.path === "/api/v1/folders/reorder").length).toBe(
      reorderCountBeforeCycle,
    );

    // 4. Move nested folder back to root via footer root drop zone
    const dtRoot = createMockDataTransfer();
    dispatchDragEvent(netRow, "dragStart", { dataTransfer: dtRoot });
    const footerRootZone = document.querySelector<HTMLElement>('[data-folder-root-dropzone="footer"]');
    expect(footerRootZone).toBeInTheDocument();
    dispatchDragEvent(footerRootZone!, "dragOver", { dataTransfer: dtRoot });
    dispatchDragEvent(footerRootZone!, "drop", { dataTransfer: dtRoot });

    await waitFor(() => {
      expect(calls).toContainEqual({
        method: "POST",
        path: "/api/v1/folders/reorder",
        body: { parent_id: null, ordered_ids: ["fld_tech", "fld_design", "fld_net"] },
      });
    });

    // 5. Auto-expand collapsed folder after hovering over middle zone
    fireEvent.click(screen.getByRole("button", { name: "收起 技术" }));
    expect(document.querySelector('[data-folder-id="fld_net"]')).not.toBeInTheDocument();

    vi.useFakeTimers();
    const dtExpand = createMockDataTransfer();
    dispatchDragEvent(designRow, "dragStart", { dataTransfer: dtExpand });
    dispatchDragEvent(techRow, "dragOver", { dataTransfer: dtExpand, clientY: 120 });
    act(() => {
      vi.advanceTimersByTime(600);
    });
    expect(document.querySelector('[data-folder-id="fld_net"]')).toBeInTheDocument();
    dispatchDragEvent(designRow, "dragEnd");
  });

  it("shows inline error alert when folder reorder fails with 409 conflict", async () => {
    setupDndApp({
      "POST /api/v1/folders/reorder": () =>
        jsonResponse(
          { detail: 'sibling folder with name "设计" already exists' },
          409,
        ),
    });

    expect(await screen.findByText("Tokio Docs")).toBeInTheDocument();
    const techRow = document.querySelector<HTMLElement>('[data-folder-id="fld_tech"]')!;
    const designRow = document.querySelector<HTMLElement>('[data-folder-id="fld_design"]')!;

    const dt = createMockDataTransfer();
    fireEvent.dragStart(designRow, { dataTransfer: dt });
    fireEvent.dragOver(techRow, { dataTransfer: dt });
    fireEvent.drop(techRow, { dataTransfer: dt });

    expect(await screen.findByRole("alert")).toHaveTextContent(
      'sibling folder with name "设计" already exists',
    );
  });

  it("drags single and multi-selected items to Folder, Inbox, and Trash across views without blocking link clicks", async () => {
    const { calls } = setupDndApp();
    expect(await screen.findByText("Tokio Docs")).toBeInTheDocument();

    // Verify items are draggable in List, Card, and Table views
    for (const viewLabel of ["列表", "卡片", "表格"]) {
      fireEvent.click(screen.getByRole("button", { name: viewLabel }));
      const row = document.querySelector<HTMLElement>('[data-item-id="itm_one"]');
      expect(row).toHaveAttribute("draggable", "true");
    }
    fireEvent.click(screen.getByRole("button", { name: "列表" }));

    // Dragging an anchor link inside an item does not start an item drag
    const urlLink = screen.getByRole("link", { name: "docs.rs/tokio/latest/tokio" });
    const dtLink = createMockDataTransfer();
    fireEvent.dragStart(urlLink, { dataTransfer: dtLink });
    expect(dtLink.getData("application/x-markhub-dnd")).toBe("");

    const itemOneEl = document.querySelector<HTMLElement>('[data-item-id="itm_one"]')!;
    const designRow = document.querySelector<HTMLElement>('[data-folder-id="fld_design"]')!;
    const inboxBtn = document.querySelector<HTMLElement>('[data-drop-target="inbox"]')!;
    const trashBtn = document.querySelector<HTMLElement>('[data-drop-target="trash"]')!;

    // 1. Single item drop onto Sidebar Folder -> PATCH /api/v1/items/itm_one
    const dtSingleFolder = createMockDataTransfer();
    fireEvent.dragStart(itemOneEl, { dataTransfer: dtSingleFolder });
    fireEvent.dragOver(designRow, { dataTransfer: dtSingleFolder });
    expect(designRow).toHaveAttribute("data-drop-position", "inside");
    fireEvent.drop(designRow, { dataTransfer: dtSingleFolder });

    await waitFor(() => {
      expect(calls).toContainEqual({
        method: "PATCH",
        path: "/api/v1/items/itm_one",
        body: { folder_id: "fld_design" },
      });
    });

    // 2. Single item drop onto Inbox -> PATCH /api/v1/items/itm_one { folder_id: null }
    const dtSingleInbox = createMockDataTransfer();
    fireEvent.dragStart(itemOneEl, { dataTransfer: dtSingleInbox });
    fireEvent.dragOver(inboxBtn, { dataTransfer: dtSingleInbox });
    expect(inboxBtn).toHaveAttribute("data-drop-active", "true");
    fireEvent.drop(inboxBtn, { dataTransfer: dtSingleInbox });

    await waitFor(() => {
      expect(calls).toContainEqual({
        method: "PATCH",
        path: "/api/v1/items/itm_one",
        body: { folder_id: null },
      });
    });

    // 3. Multi-select drag: select both items, verify badge "移动 2 个条目", drop onto Folder -> POST /api/v1/items/batch
    fireEvent.click(screen.getByLabelText("选择条目 Tokio Docs"));
    fireEvent.click(screen.getByLabelText("选择条目 example/router"));

    const dtBatchFolder = createMockDataTransfer();
    fireEvent.dragStart(itemOneEl, { dataTransfer: dtBatchFolder });
    expect(screen.getByTestId("drag-count-badge")).toHaveTextContent("移动 2 个条目");
    expect(dtBatchFolder.setDragImage).toHaveBeenCalled();

    fireEvent.dragOver(designRow, { dataTransfer: dtBatchFolder });
    fireEvent.drop(designRow, { dataTransfer: dtBatchFolder });

    await waitFor(() => {
      expect(calls).toContainEqual({
        method: "POST",
        path: "/api/v1/items/batch",
        body: { item_ids: ["itm_one", "itm_two"], folder_id: "fld_design" },
      });
    });
    expect(screen.queryByTestId("drag-count-badge")).not.toBeInTheDocument();

    // 4. Multi-select drag to Trash -> soft-deletes all selected items via DELETE /api/v1/items/{id}
    fireEvent.click(screen.getByLabelText("选择条目 Tokio Docs"));
    fireEvent.click(screen.getByLabelText("选择条目 example/router"));

    const dtBatchTrash = createMockDataTransfer();
    fireEvent.dragStart(itemOneEl, { dataTransfer: dtBatchTrash });
    fireEvent.dragOver(trashBtn, { dataTransfer: dtBatchTrash });
    expect(trashBtn).toHaveAttribute("data-drop-active", "true");
    fireEvent.drop(trashBtn, { dataTransfer: dtBatchTrash });

    await waitFor(() => {
      expect(calls).toContainEqual({
        method: "DELETE",
        path: "/api/v1/items/itm_one",
        body: undefined,
      });
      expect(calls).toContainEqual({
        method: "DELETE",
        path: "/api/v1/items/itm_two",
        body: undefined,
      });
    });
  });
});
