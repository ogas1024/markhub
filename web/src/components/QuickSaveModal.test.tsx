import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { FolderTreeNodeDTO } from "../lib/types";
import { QuickSaveModal } from "./QuickSaveModal";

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
        id: "fld_01JPRIVATE",
        name: "私密笔记",
        parent_id: "fld_01JTECH",
        icon: "",
        sort_order: 0,
        is_private: true,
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

function renderModal(props: Partial<Parameters<typeof QuickSaveModal>[0]> = {}) {
  const qc = new QueryClient({
    defaultOptions: {
      queries: { retry: false },
      mutations: { retry: false },
    },
  });

  return render(
    <QueryClientProvider client={qc}>
      <QuickSaveModal
        folderTree={SAMPLE_FOLDER_TREE}
        allTags={[]}
        onClose={vi.fn()}
        {...props}
      />
    </QueryClientProvider>,
  );
}

describe("QuickSaveModal auto-fetch title (#87)", () => {
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it("auto-fills probed title on URL blur when title is empty and feeds it into AI recommendation", async () => {
    const aiRecommendTitles: Array<string | undefined> = [];

    const fetchMock = vi.fn(async (input: RequestInfo | URL, init?: RequestInit) => {
      const urlStr = typeof input === "string" ? input : input instanceof Request ? input.url : input.toString();
      const rawBody =
        init?.body ?? (input instanceof Request ? await input.clone().text() : undefined);
      const parsedBody =
        typeof rawBody === "string" && rawBody.trim()
          ? (JSON.parse(rawBody) as Record<string, unknown>)
          : {};

      if (urlStr.includes("/api/v1/items/check-url")) {
        return jsonResponse({
          normalized_url: "https://example.com/guide",
          canonical_key: "web:link:example.com/guide",
          platform: "web",
          kind: "link",
          exists: false,
          tombstoned: false,
        });
      }
      if (urlStr.includes("/api/v1/items/probe-title")) {
        return jsonResponse({
          normalized_url: "https://example.com/guide",
          available: true,
          title: "Go 并发实战指南",
          source: "og:title",
        });
      }
      if (urlStr.includes("/api/v1/ai/recommend")) {
        aiRecommendTitles.push(parsedBody.title as string | undefined);
        return jsonResponse({
          available: true,
          folder: { id: "fld_01JTECH", name: "技术", path: "技术" },
          tags: [],
        });
      }
      return jsonResponse({});
    });
    vi.stubGlobal("fetch", fetchMock);

    renderModal({ aiRecommendEnabled: true });

    const urlInput = screen.getByLabelText("URL");
    const titleInput = screen.getByLabelText("标题（可选）") as HTMLInputElement;

    fireEvent.change(urlInput, { target: { value: "https://example.com/guide" } });
    fireEvent.blur(urlInput);

    await waitFor(() => expect(titleInput.value).toBe("Go 并发实战指南"));
    await waitFor(() => expect(aiRecommendTitles).toContain("Go 并发实战指南"));
  });

  it("never overwrites user-entered title even when probe resolves afterwards", async () => {
    let resolveProbe!: (res: Response) => void;
    const probePromise = new Promise<Response>((resolve) => {
      resolveProbe = resolve;
    });

    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const urlStr = typeof input === "string" ? input : input instanceof Request ? input.url : input.toString();
      if (urlStr.includes("/api/v1/items/check-url")) {
        return jsonResponse({
          normalized_url: "https://example.com/slow",
          canonical_key: "web:link:example.com/slow",
          platform: "web",
          kind: "link",
          exists: false,
          tombstoned: false,
        });
      }
      if (urlStr.includes("/api/v1/items/probe-title")) {
        return probePromise;
      }
      return jsonResponse({});
    });
    vi.stubGlobal("fetch", fetchMock);

    renderModal();

    const urlInput = screen.getByLabelText("URL");
    const titleInput = screen.getByLabelText("标题（可选）") as HTMLInputElement;

    fireEvent.change(urlInput, { target: { value: "https://example.com/slow" } });
    fireEvent.blur(urlInput);

    // User types a custom title before the probe finishes.
    fireEvent.change(titleInput, { target: { value: "我手写的标题" } });

    resolveProbe(
      jsonResponse({
        normalized_url: "https://example.com/slow",
        available: true,
        title: "网页抓取的原标题",
        source: "title",
      }),
    );

    // Wait a tick and verify manual input is preserved.
    await waitFor(() => expect(titleInput.value).toBe("我手写的标题"));
  });

  it("probes title on mount when initialUrl is prefilled without initialTitle, and degrades silently on failure", async () => {
    const calledUrls: string[] = [];
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const urlStr = typeof input === "string" ? input : input instanceof Request ? input.url : input.toString();
      calledUrls.push(urlStr);
      if (urlStr.includes("/api/v1/items/check-url")) {
        return jsonResponse({
          normalized_url: "https://example.com/blocked",
          canonical_key: "web:link:example.com/blocked",
          platform: "web",
          kind: "link",
          exists: false,
          tombstoned: false,
        });
      }
      if (urlStr.includes("/api/v1/items/probe-title")) {
        return jsonResponse({
          normalized_url: "https://example.com/blocked",
          available: false,
          reason: "http_error",
        });
      }
      return jsonResponse({});
    });
    vi.stubGlobal("fetch", fetchMock);

    renderModal({ initialUrl: "https://example.com/blocked" });

    await waitFor(() =>
      expect(calledUrls.some((u) => u.includes("/api/v1/items/probe-title"))).toBe(true),
    );
    const titleInput = screen.getByLabelText("标题（可选）") as HTMLInputElement;
    expect(titleInput.value).toBe("");
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("defaults to Inbox and clears AI recommendation when selecting a private folder via FolderTreeSelect (#111)", async () => {
    const fetchMock = vi.fn(async (input: RequestInfo | URL) => {
      const urlStr = typeof input === "string" ? input : input instanceof Request ? input.url : input.toString();
      if (urlStr.includes("/api/v1/items/check-url")) {
        return jsonResponse({
          normalized_url: "https://example.com/article",
          canonical_key: "web:link:example.com/article",
          platform: "web",
          kind: "link",
          exists: false,
          tombstoned: false,
        });
      }
      if (urlStr.includes("/api/v1/items/probe-title")) {
        return jsonResponse({
          normalized_url: "https://example.com/article",
          available: true,
          title: "示例文章",
          source: "title",
        });
      }
      if (urlStr.includes("/api/v1/ai/recommend")) {
        return jsonResponse({
          available: true,
          folder: { id: "fld_01JTECH", name: "技术", path: "技术", reason: "技术文章" },
          tags: [],
        });
      }
      return jsonResponse({});
    });
    vi.stubGlobal("fetch", fetchMock);

    renderModal({ aiRecommendEnabled: true });

    const folderTrigger = screen.getByRole("combobox", { name: "文件夹" });
    expect(folderTrigger).toHaveTextContent("收件箱 (Inbox)");

    const urlInput = screen.getByLabelText("URL");
    fireEvent.change(urlInput, { target: { value: "https://example.com/article" } });
    fireEvent.blur(urlInput);

    await waitFor(() => expect(screen.getByText("技术文章")).toBeInTheDocument());

    fireEvent.click(folderTrigger);
    fireEvent.click(screen.getByRole("option", { name: "私密笔记" }));
    expect(folderTrigger).toHaveTextContent("技术 / 私密笔记");
    expect(screen.queryByText("技术文章")).not.toBeInTheDocument();
  });
});
