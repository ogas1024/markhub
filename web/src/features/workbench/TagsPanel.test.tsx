import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { TagsPanel, type TagsPanelTab } from "./TagsPanel";
import { Sidebar } from "./Sidebar";
import type { DraftTagStatsDTO, TagDTO } from "../../lib/types";

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

interface RecordedRequest {
  method: string;
  path: string;
  body?: Record<string, unknown>;
}

function makeTags(): TagDTO[] {
  return [
    {
      id: "tag_01JTECH",
      name: "tech",
      aliases: ["技术"],
      status: "formal",
      description: "技术大类",
      item_count: 1,
      total_item_count: 5,
      created_at: "2026-12-01T00:00:00Z",
      updated_at: "2026-12-01T00:00:00Z",
    },
    {
      id: "tag_01JROUTER",
      parent_id: "tag_01JTECH",
      name: "tech/soft-router",
      aliases: ["软路由", "openwrt", "旁路由"],
      status: "formal",
      description: "家庭网关与代理",
      item_count: 4,
      total_item_count: 4,
      created_at: "2026-12-02T00:00:00Z",
      updated_at: "2026-12-02T00:00:00Z",
    },
    {
      id: "tag_01JDRAFT",
      name: "temp-homelab",
      aliases: ["家庭实验室"],
      status: "draft",
      description: "",
      item_count: 2,
      total_item_count: 2,
      created_at: "2026-12-01T00:00:00Z",
      updated_at: "2026-12-01T00:00:00Z",
    },
  ];
}

const sampleStats: DraftTagStatsDTO = {
  formal_count: 2,
  draft_count: 1,
  overdue_draft_count: 1,
  needs_cleanup: true,
};

function renderPanel(options?: {
  tags?: TagDTO[];
  stats?: DraftTagStatsDTO;
  initialTab?: TagsPanelTab;
  onSelectTagFilter?: (id: string) => void;
}) {
  const qc = new QueryClient({
    defaultOptions: {
      queries: { retry: false },
      mutations: { retry: false },
    },
  });
  return render(
    <QueryClientProvider client={qc}>
      <TagsPanel
        tags={options?.tags ?? makeTags()}
        stats={options?.stats ?? sampleStats}
        initialTab={options?.initialTab ?? "all"}
        onSelectTagFilter={options?.onSelectTagFilter ?? vi.fn()}
      />
    </QueryClientProvider>,
  );
}

function stubFetch(handler: (req: RecordedRequest) => Response) {
  const requests: RecordedRequest[] = [];
  const fn = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
    const rawUrl =
      typeof input === "string" ? input : input instanceof URL ? input.toString() : input.url;
    const method = (init?.method ?? (input instanceof Request ? input.method : "GET")).toUpperCase();
    const rawBody =
      init?.body ?? (input instanceof Request && method !== "GET" ? await input.clone().text() : undefined);
    let body: Record<string, unknown> | undefined;
    if (typeof rawBody === "string" && rawBody.trim()) {
      body = JSON.parse(rawBody) as Record<string, unknown>;
    }
    const urlObj = new URL(rawUrl, "http://localhost");
    const rec: RecordedRequest = { method, path: urlObj.pathname, body };
    requests.push(rec);
    return handler(rec);
  });
  vi.stubGlobal("fetch", fn);
  return { requests, fn };
}

describe("TagsPanel unified Tags & Alias manager (#53)", () => {
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it("switches between 全部 / 正式 / 草稿 tabs and preserves 14-day overdue banner + Agent prompt in Draft tab", async () => {
    const writeText = vi.fn().mockResolvedValue(undefined);
    Object.defineProperty(navigator, "clipboard", {
      value: { writeText },
      configurable: true,
    });

    renderPanel({ initialTab: "all" });

    // All tab shows both Formal and Draft tags
    expect(screen.getByTestId("tag-row-tag_01JROUTER")).toBeTruthy();
    expect(screen.getByTestId("tag-row-tag_01JDRAFT")).toBeTruthy();

    // Switch to Formal tab
    fireEvent.click(screen.getByRole("tab", { name: /正式/ }));
    expect(screen.getByTestId("tag-row-tag_01JROUTER")).toBeTruthy();
    expect(screen.queryByTestId("tag-row-tag_01JDRAFT")).toBeNull();

    // Switch to Draft tab: shows overdue banner & Agent cleanup copy action
    fireEvent.click(screen.getByRole("tab", { name: /草稿/ }));
    expect(screen.getByTestId("tag-row-tag_01JDRAFT")).toBeTruthy();
    expect(screen.queryByTestId("tag-row-tag_01JROUTER")).toBeNull();
    expect(screen.getByText(/草稿标签待整理队列/)).toBeTruthy();
    expect(screen.getByText(/1 个已超 14 天/)).toBeTruthy();

    fireEvent.click(screen.getByRole("button", { name: /一键复制 Agent 整理指令/ }));
    await waitFor(() => expect(writeText).toHaveBeenCalledTimes(1));
    expect(writeText.mock.calls[0][0]).toContain("markhub tags list --draft");
  });

  it("live search matches aliases, displays #primary with muted (matched_alias), and highlights matching alias chips", () => {
    renderPanel({ initialTab: "all" });

    const searchInput = screen.getByLabelText("搜索标签主名或别名");
    fireEvent.change(searchInput, { target: { value: "软路由" } });

    expect(screen.getByTestId("tag-row-tag_01JROUTER")).toBeTruthy();
    expect(screen.queryByTestId("tag-row-tag_01JDRAFT")).toBeNull();

    const hint = screen.getByTestId("matched-alias-hint-tag_01JROUTER");
    expect(hint.textContent).toBe("(软路由)");

    // Matched alias chip is highlighted, non-matching chips are not
    expect(screen.getByTestId("alias-chip-tag_01JROUTER-0").getAttribute("data-highlighted")).toBe(
      "true",
    );
    expect(screen.getByTestId("alias-chip-tag_01JROUTER-1").getAttribute("data-highlighted")).toBe(
      "false",
    );
  });

  it("creates a new formal tag with aliases, description, and optional parent_id via POST /api/v1/tags", async () => {
    const { requests } = stubFetch(() =>
      jsonResponse(
        {
          id: "tag_01JNEW",
          parent_id: "tag_01JTECH",
          name: "tech/rust",
          aliases: ["锈", "rustlang"],
          status: "formal",
          description: "Rust 生态",
          created_at: "2026-12-25T00:00:00Z",
          updated_at: "2026-12-25T00:00:00Z",
        },
        201,
      ),
    );

    renderPanel({ initialTab: "formal" });

    fireEvent.click(screen.getByRole("button", { name: /新建标签/ }));
    fireEvent.change(screen.getByLabelText("新标签主名"), { target: { value: "tech/rust" } });
    fireEvent.change(screen.getByLabelText("初始别名"), { target: { value: "锈, rustlang" } });
    fireEvent.change(screen.getByLabelText("新标签描述"), { target: { value: "Rust 生态" } });
    fireEvent.change(screen.getByLabelText("新标签父级标签"), {
      target: { value: "tag_01JTECH" },
    });
    fireEvent.click(screen.getByRole("button", { name: "确认创建" }));

    await waitFor(() => expect(requests.length).toBe(1));
    expect(requests[0]).toEqual({
      method: "POST",
      path: "/api/v1/tags",
      body: {
        name: "tech/rust",
        aliases: ["锈", "rustlang"],
        status: "formal",
        description: "Rust 生态",
        parent_id: "tag_01JTECH",
      },
    });
  });

  it("supports inline alias Add (Enter + comma + 409 conflict), Edit (preserving order + Esc cancel), Delete (×), and 1-click 设为主名 swap", async () => {
    let failAddWithConflict = false;
    const { requests } = stubFetch((req) => {
      if (failAddWithConflict) {
        return jsonResponse(
          {
            title: "Conflict",
            status: 409,
            detail: 'conflict: alias "技术" is already assigned to tag "tech"',
          },
          409,
        );
      }
      return jsonResponse({
        ...makeTags()[1],
        updated_at: "2026-12-25T09:00:00Z",
        ...req.body,
      });
    });

    renderPanel({ initialTab: "all" });
    const routerRow = screen.getByTestId("tag-row-tag_01JROUTER");

    // 1. Add alias via Enter
    fireEvent.click(within(routerRow).getByRole("button", { name: "为 tech/soft-router 添加别名" }));
    const addInput = within(routerRow).getByLabelText("为 tech/soft-router 输入新别名");
    fireEvent.change(addInput, { target: { value: "家庭网关" } });
    fireEvent.keyDown(addInput, { key: "Enter" });

    await waitFor(() => expect(requests.length).toBe(1));
    expect(requests[0]).toEqual({
      method: "PATCH",
      path: "/api/v1/tags/tag_01JROUTER",
      body: { add_aliases: ["家庭网关"] },
    });

    // 2. Add alias via comma with 409 conflict feedback naming colliding tag
    failAddWithConflict = true;
    fireEvent.click(within(routerRow).getByRole("button", { name: "为 tech/soft-router 添加别名" }));
    const conflictInput = within(routerRow).getByLabelText("为 tech/soft-router 输入新别名");
    fireEvent.change(conflictInput, { target: { value: "技术," } });

    const alert = await within(routerRow).findByRole("alert");
    expect(alert.textContent).toContain("tech");
    failAddWithConflict = false;

    // 3. Edit alias inline: Esc cancels without firing PATCH, Enter saves preserving alias order
    fireEvent.click(within(routerRow).getByRole("button", { name: "openwrt" }));
    const editAliasInput = within(routerRow).getByLabelText("编辑别名 openwrt");
    fireEvent.change(editAliasInput, { target: { value: "OpenWrt-24" } });
    fireEvent.keyDown(editAliasInput, { key: "Escape" });
    expect(within(routerRow).queryByLabelText("编辑别名 openwrt")).toBeNull();
    expect(requests.length).toBe(2);

    fireEvent.click(within(routerRow).getByRole("button", { name: "openwrt" }));
    const editAliasInput2 = within(routerRow).getByLabelText("编辑别名 openwrt");
    fireEvent.change(editAliasInput2, { target: { value: "OpenWrt" } });
    fireEvent.keyDown(editAliasInput2, { key: "Enter" });

    await waitFor(() => expect(requests.length).toBe(3));
    expect(requests[2]).toEqual({
      method: "PATCH",
      path: "/api/v1/tags/tag_01JROUTER",
      body: { aliases: ["软路由", "OpenWrt", "旁路由"] },
    });

    // 4. 1-click Primary Name Swap (设为主名)
    fireEvent.click(within(routerRow).getByRole("button", { name: "将 软路由 设为主名" }));
    await waitFor(() => expect(requests.length).toBe(4));
    expect(requests[3]).toEqual({
      method: "PATCH",
      path: "/api/v1/tags/tag_01JROUTER",
      body: { promote_alias: "软路由" },
    });

    // 5. Delete alias chip (×)
    fireEvent.click(within(routerRow).getByRole("button", { name: "删除别名 旁路由" }));
    await waitFor(() => expect(requests.length).toBe(5));
    expect(requests[4]).toEqual({
      method: "PATCH",
      path: "/api/v1/tags/tag_01JROUTER",
      body: { remove_aliases: ["旁路由"] },
    });
  });

  it("supports primary name rename with opt-in keep_old_name_as_alias (default unchecked), promote Draft -> Formal, merge, and delete", async () => {
    const { requests } = stubFetch((req) => {
      if (req.method === "DELETE") return jsonResponse({ ok: true });
      return jsonResponse({ ...makeTags()[1], updated_at: "2026-12-25T09:00:00Z" });
    });

    renderPanel({ initialTab: "all" });
    const routerRow = screen.getByTestId("tag-row-tag_01JROUTER");

    // 1. Rename Formal tag with checkbox default unchecked -> does NOT send keep_old_name_as_alias
    fireEvent.click(within(routerRow).getByRole("button", { name: "编辑标签 tech/soft-router" }));
    const keepCheckbox = within(routerRow).getByRole("checkbox", {
      name: "将旧主名保留为别名",
    }) as HTMLInputElement;
    expect(keepCheckbox.checked).toBe(false);

    fireEvent.change(within(routerRow).getByLabelText("编辑标签主名"), {
      target: { value: "tech/router" },
    });
    fireEvent.click(within(routerRow).getByRole("button", { name: "保存修改" }));

    await waitFor(() => expect(requests.length).toBe(1));
    expect(requests[0].path).toBe("/api/v1/tags/tag_01JROUTER");
    expect(requests[0].body?.name).toBe("tech/router");
    expect(requests[0].body?.keep_old_name_as_alias).toBeUndefined();

    // 2. Rename WITH opt-in checkbox checked + clear parent_id
    fireEvent.click(within(routerRow).getByRole("button", { name: "编辑标签 tech/soft-router" }));
    fireEvent.change(within(routerRow).getByLabelText("编辑标签主名"), {
      target: { value: "net/router" },
    });
    fireEvent.click(within(routerRow).getByRole("checkbox", { name: "将旧主名保留为别名" }));
    fireEvent.change(within(routerRow).getByLabelText("父级标签"), { target: { value: "" } });
    fireEvent.click(within(routerRow).getByRole("button", { name: "保存修改" }));

    await waitFor(() => expect(requests.length).toBe(2));
    expect(requests[1].body).toMatchObject({
      name: "net/router",
      keep_old_name_as_alias: true,
      parent_id: null,
    });

    // 3. Promote Draft -> Formal
    const draftRow = screen.getByTestId("tag-row-tag_01JDRAFT");
    fireEvent.click(within(draftRow).getByRole("button", { name: "升格为正式" }));
    await waitFor(() => expect(requests.length).toBe(3));
    expect(requests[2]).toEqual({
      method: "PATCH",
      path: "/api/v1/tags/tag_01JDRAFT",
      body: { status: "formal" },
    });

    // 4. Merge tag with 原主名与别名并入目标别名 checked by default
    fireEvent.click(within(draftRow).getByRole("button", { name: "合并标签 temp-homelab" }));
    const mergeCheckbox = within(draftRow).getByRole("checkbox", {
      name: "原主名与别名并入目标别名",
    }) as HTMLInputElement;
    expect(mergeCheckbox.checked).toBe(true);
    fireEvent.change(within(draftRow).getByLabelText("合并目标标签"), {
      target: { value: "tag_01JROUTER" },
    });
    fireEvent.click(within(draftRow).getByRole("button", { name: "确认合并" }));

    await waitFor(() => expect(requests.length).toBe(4));
    expect(requests[3]).toEqual({
      method: "POST",
      path: "/api/v1/tags/tag_01JDRAFT/merge",
      body: { target_tag_id: "tag_01JROUTER", add_as_alias: true },
    });

    // 5. Delete tag via inline confirmation
    fireEvent.click(within(routerRow).getByRole("button", { name: "删除标签 tech/soft-router" }));
    fireEvent.click(within(routerRow).getByRole("button", { name: "确认删除" }));

    await waitFor(() => expect(requests.length).toBe(5));
    expect(requests[4]).toEqual({
      method: "DELETE",
      path: "/api/v1/tags/tag_01JROUTER",
      body: undefined,
    });
  });

  it("Sidebar provides explicit 标签管理 entry and overflow link when formal tags exceed 24", () => {
    const manyFormalTags: TagDTO[] = Array.from({ length: 26 }, (_, i) => ({
      id: `tag_${i}`,
      name: `topic/tag-${i + 1}`,
      aliases: [],
      status: "formal",
      description: "",
      item_count: 1,
      total_item_count: 1,
      created_at: "2026-12-01T00:00:00Z",
      updated_at: "2026-12-01T00:00:00Z",
    }));

    const onSelectScope = vi.fn();
    render(
      <Sidebar
        me={{ actor: "ogas", auth_method: "session", scope: "admin", totp_enabled: false, version: "dev" }}
        activePage="workbench"
        scope={{ type: "inbox" }}
        onSelectScope={onSelectScope}
        onNavigate={vi.fn()}
        onOpenQuickSave={vi.fn()}
        inboxCount={0}
        trashCount={0}
        pendingPlansCount={0}
        folderTree={[]}
        smartListTree={[]}
        tags={manyFormalTags}
        theme="system"
        onCycleTheme={vi.fn()}
        onLogout={vi.fn()}
        onCreateFolder={vi.fn()}
        onEditFolder={vi.fn()}
        onMergeFolder={vi.fn()}
        onToggleFolderPrivate={vi.fn()}
        onDeleteFolder={vi.fn()}
        onCreateSmartList={vi.fn()}
        onEditSmartList={vi.fn()}
        onDeleteSmartList={vi.fn()}
      />,
    );

    // Explicit 标签管理 entry opens unified Tags Manager
    fireEvent.click(screen.getByRole("button", { name: "标签管理" }));
    expect(onSelectScope).toHaveBeenCalledWith({ type: "tags", initialTab: "all" });

    // Overflow button surfaces remaining formal tags beyond 24
    fireEvent.click(screen.getByRole("button", { name: /查看全部 26 个正式标签/ }));
    expect(onSelectScope).toHaveBeenCalledWith({ type: "tags", initialTab: "formal" });
  });
});
