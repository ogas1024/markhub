import { useState } from "react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { ItemDetailDrawer } from "./ItemDetailDrawer";
import type { FolderTreeNodeDTO, ItemDTO } from "../../lib/types";

const SAMPLE_FOLDER_TREE: FolderTreeNodeDTO[] = [
  {
    id: "fld_01JTECH",
    name: "技术",
    icon: "",
    sort_order: 0,
    is_private: false,
    item_count: 1,
    subtree_item_count: 2,
    created_at: "2026-12-01T00:00:00Z",
    updated_at: "2026-12-01T00:00:00Z",
    children: [
      {
        id: "fld_01JGO",
        name: "Go",
        parent_id: "fld_01JTECH",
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
];

function jsonResponse(body: unknown, status = 200): Response {
  return new Response(JSON.stringify(body), {
    status,
    headers: { "Content-Type": "application/json" },
  });
}

function makeItem(overrides: Partial<ItemDTO> = {}): ItemDTO {
  return {
    id: "itm_01JEDITURL",
    url: "https://github.com/ogas1024/markhub",
    canonical_key: "github:repo:ogas1024/markhub",
    platform: "github",
    kind: "repo",
    title: "MarkHub 仓库",
    original_title: "ogas1024/markhub",
    note: "保留的个人笔记",
    folder_id: "fld_01JTECH",
    folder_name: "技术",
    meta: {},
    capture_channel: "web",
    created_at: "2026-12-20T08:00:00Z",
    updated_at: "2026-12-20T08:00:00Z",
    tags: [],
    ...overrides,
  };
}

function renderDrawer(initialItem: ItemDTO, onUpdatedSpy = vi.fn()) {
  const qc = new QueryClient({
    defaultOptions: {
      queries: { retry: false },
      mutations: { retry: false },
    },
  });

  function Harness() {
    const [item, setItem] = useState<ItemDTO>(initialItem);
    return (
      <ItemDetailDrawer
        item={item}
        folderTree={SAMPLE_FOLDER_TREE}
        allTags={[]}
        onClose={vi.fn()}
        onUpdated={(next) => {
          setItem(next);
          onUpdatedSpy(next);
        }}
        onRemoved={vi.fn()}
      />
    );
  }

  return render(
    <QueryClientProvider client={qc}>
      <Harness />
    </QueryClientProvider>,
  );
}

describe("ItemDetailDrawer URL editing (#60)", () => {
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it("saves edited URL, normalizes input value, and immediately reflects updated canonical_key, platform, and kind", async () => {
    let capturedBody: Record<string, unknown> | undefined;
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const rawBody =
        init?.body ?? (input instanceof Request ? await input.clone().text() : undefined);
      if (typeof rawBody === "string" && rawBody.trim()) {
        capturedBody = JSON.parse(rawBody) as Record<string, unknown>;
      }
      return jsonResponse({
        ...makeItem(),
        url: "https://www.bilibili.com/video/BV17x411w7KC",
        canonical_key: "bilibili:video:BV17x411w7KC",
        platform: "bilibili",
        kind: "video",
        external_id: "BV17x411w7KC",
        updated_at: "2026-12-25T09:00:00Z",
      });
    });
    vi.stubGlobal("fetch", fetchMock);

    const onUpdated = vi.fn();
    renderDrawer(makeItem(), onUpdated);

    const urlInput = screen.getByLabelText("链接 URL") as HTMLInputElement;
    expect(urlInput.type).toBe("url");
    expect(urlInput.value).toBe("https://github.com/ogas1024/markhub");

    fireEvent.change(urlInput, {
      target: { value: "https://www.bilibili.com/video/BV17x411w7KC?spm_id_from=333" },
    });
    fireEvent.click(screen.getByRole("button", { name: "保存更改" }));

    await waitFor(() => expect(onUpdated).toHaveBeenCalledTimes(1));

    expect(capturedBody?.url).toBe("https://www.bilibili.com/video/BV17x411w7KC?spm_id_from=333");
    expect(urlInput.value).toBe("https://www.bilibili.com/video/BV17x411w7KC");
    expect(screen.getByText("Key: bilibili:video:BV17x411w7KC")).toBeTruthy();
    expect(screen.getByText("Platform: bilibili · Kind: video")).toBeTruthy();
    expect(screen.getByText("视频")).toBeTruthy();
    expect(screen.getByText("bilibili.com")).toBeTruthy();
  });

  it("shows inline validation error for invalid URL without firing PATCH", async () => {
    const fetchMock = vi.fn();
    vi.stubGlobal("fetch", fetchMock);

    renderDrawer(makeItem());

    const urlInput = screen.getByLabelText("链接 URL");
    fireEvent.change(urlInput, { target: { value: "not-a-valid-url" } });
    fireEvent.click(screen.getByRole("button", { name: "保存更改" }));

    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("http://");
    expect(urlInput.getAttribute("aria-invalid")).toBe("true");
    expect(fetchMock).not.toHaveBeenCalled();
  });

  it("displays inline 409 Conflict feedback naming the colliding Item when edited URL already exists", async () => {
    const fetchMock = vi.fn(async () =>
      jsonResponse(
        {
          title: "Conflict",
          status: 409,
          detail: 'conflict: URL already exists on active item "已有文档" (itm_01JOTHER)',
        },
        409,
      ),
    );
    vi.stubGlobal("fetch", fetchMock);

    renderDrawer(makeItem());

    const urlInput = screen.getByLabelText("链接 URL");
    fireEvent.change(urlInput, { target: { value: "https://example.com/duplicate" } });
    fireEvent.click(screen.getByRole("button", { name: "保存更改" }));

    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("已有文档");
    expect(urlInput.getAttribute("aria-invalid")).toBe("true");
  });

  it("disables URL input when Item is in Trash", () => {
    renderDrawer(makeItem({ deleted_at: "2026-12-24T12:00:00Z" }));
    const urlInput = screen.getByLabelText("链接 URL") as HTMLInputElement;
    expect(urlInput.disabled).toBe(true);
    expect(screen.queryByRole("button", { name: "刷新标题" })).toBeNull();
  });
});

describe("ItemDetailDrawer manual title refresh (#87)", () => {
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it("populates title input on 刷新标题 without auto-saving, and persists only after clicking 保存更改", async () => {
    const requests: Array<{ url: string; method: string; body?: Record<string, unknown> }> = [];
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const urlStr = typeof input === "string" ? input : input instanceof Request ? input.url : input.toString();
      const method = (init?.method ?? (input instanceof Request ? input.method : "GET")).toUpperCase();
      const rawBody =
        init?.body ?? (input instanceof Request ? await input.clone().text() : undefined);
      const parsedBody =
        typeof rawBody === "string" && rawBody.trim()
          ? (JSON.parse(rawBody) as Record<string, unknown>)
          : undefined;
      requests.push({ url: urlStr, method, body: parsedBody });

      if (urlStr.includes("/api/v1/items/probe-title")) {
        return jsonResponse({
          normalized_url: "https://github.com/ogas1024/markhub",
          available: true,
          title: "GitHub - ogas1024/markhub: Self-hosted bookmark hub",
          source: "og:title",
        });
      }
      if (method === "PATCH") {
        return jsonResponse({
          ...makeItem(),
          title: String(parsedBody?.title ?? ""),
          updated_at: "2026-12-27T09:00:00Z",
        });
      }
      return jsonResponse({});
    });
    vi.stubGlobal("fetch", fetchMock);

    const onUpdated = vi.fn();
    renderDrawer(makeItem(), onUpdated);

    const titleInput = screen.getByLabelText("自定义标题") as HTMLInputElement;
    expect(titleInput.value).toBe("MarkHub 仓库");

    fireEvent.click(screen.getByRole("button", { name: "刷新标题" }));

    await waitFor(() =>
      expect(titleInput.value).toBe("GitHub - ogas1024/markhub: Self-hosted bookmark hub"),
    );

    // Must NOT auto-commit to DB or trigger thumbnail refresh.
    expect(onUpdated).not.toHaveBeenCalled();
    expect(requests.some((r) => r.method === "PATCH")).toBe(false);
    expect(requests.some((r) => r.url.includes("/thumbnail/refresh"))).toBe(false);
    expect(screen.getByText("已获取网页标题，请确认后点击「保存更改」")).toBeTruthy();

    // Clicking 保存更改 persists the reviewed title.
    fireEvent.click(screen.getByRole("button", { name: "保存更改" }));
    await waitFor(() => expect(onUpdated).toHaveBeenCalledTimes(1));
    const patchReq = requests.find((r) => r.method === "PATCH");
    expect(patchReq?.body?.title).toBe("GitHub - ogas1024/markhub: Self-hosted bookmark hub");
  });

  it("shows graceful failure feedback and preserves current title when site blocks probing", async () => {
    const fetchMock = vi.fn(async () =>
      jsonResponse({
        normalized_url: "https://github.com/ogas1024/markhub",
        available: false,
        reason: "http_error",
      }),
    );
    vi.stubGlobal("fetch", fetchMock);

    renderDrawer(makeItem());

    const titleInput = screen.getByLabelText("自定义标题") as HTMLInputElement;
    fireEvent.click(screen.getByRole("button", { name: "刷新标题" }));

    const alert = await screen.findByRole("alert");
    expect(alert.textContent).toContain("拒绝访问");
    expect(titleInput.value).toBe("MarkHub 仓库");
  });
});

describe("ItemDetailDrawer folder tree selector (#111)", () => {
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it("changes folder via FolderTreeSelect and persists selected nested folder on save", async () => {
    let capturedBody: Record<string, unknown> | undefined;
    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const rawBody =
        init?.body ?? (input instanceof Request ? await input.clone().text() : undefined);
      if (typeof rawBody === "string" && rawBody.trim()) {
        capturedBody = JSON.parse(rawBody) as Record<string, unknown>;
      }
      return jsonResponse({
        ...makeItem(),
        folder_id: "fld_01JGO",
        folder_name: "Go",
      });
    });
    vi.stubGlobal("fetch", fetchMock);

    const onUpdated = vi.fn();
    renderDrawer(makeItem(), onUpdated);

    const folderTrigger = screen.getByRole("combobox", { name: "所属文件夹" });
    expect(folderTrigger).toHaveTextContent("技术");

    fireEvent.click(folderTrigger);
    fireEvent.click(screen.getByRole("option", { name: "Go" }));
    expect(folderTrigger).toHaveTextContent("技术 / Go");

    fireEvent.click(screen.getByRole("button", { name: "保存更改" }));
    await waitFor(() => expect(onUpdated).toHaveBeenCalledTimes(1));
    expect(capturedBody?.folder_id).toBe("fld_01JGO");
  });

  it("disables FolderTreeSelect when Item is in Trash", () => {
    renderDrawer(makeItem({ deleted_at: "2026-12-24T12:00:00Z" }));
    expect(screen.getByRole("combobox", { name: "所属文件夹" })).toBeDisabled();
  });
});
