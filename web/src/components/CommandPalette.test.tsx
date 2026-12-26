import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import type { ItemDTO } from "../lib/types";
import { CommandPalette } from "./CommandPalette";

const MOCK_ITEMS: ItemDTO[] = [
  {
    id: "itm_1",
    url: "https://example.com/one",
    canonical_key: "url:https://example.com/one",
    platform: "web",
    kind: "link",
    title: "First Result",
    original_title: "First Result",
    note: "",
    meta: {},
    capture_channel: "web",
    created_at: "2026-12-20T00:00:00Z",
    updated_at: "2026-12-20T00:00:00Z",
    tags: [],
  },
  {
    id: "itm_2",
    url: "https://example.com/two",
    canonical_key: "url:https://example.com/two",
    platform: "web",
    kind: "repo",
    title: "Second Result",
    original_title: "Second Result",
    note: "",
    meta: {},
    capture_channel: "web",
    created_at: "2026-12-21T00:00:00Z",
    updated_at: "2026-12-21T00:00:00Z",
    tags: [],
  },
];

function renderPalette(overrides: Partial<Parameters<typeof CommandPalette>[0]> = {}) {
  const qc = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });
  const props = {
    open: true,
    onClose: vi.fn(),
    onSelectItem: vi.fn(),
    onNavigate: vi.fn(),
    onOpenQuickSave: vi.fn(),
    onApplySearch: vi.fn(),
    onSaveSearchAsSmartList: vi.fn(),
    ...overrides,
  };
  const result = render(
    <QueryClientProvider client={qc}>
      <CommandPalette {...props} />
    </QueryClientProvider>,
  );
  return { ...result, props, qc };
}

describe("CommandPalette keyboard navigation (#90)", () => {
  beforeEach(() => {
    vi.spyOn(globalThis, "fetch").mockImplementation(async () => {
      return new Response(
        JSON.stringify({
          items: MOCK_ITEMS,
          total: MOCK_ITEMS.length,
          limit: 12,
          offset: 0,
        }),
        { status: 200, headers: { "Content-Type": "application/json" } },
      );
    });
  });

  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it("highlights the first quick action by default and executes it on Enter", () => {
    const { props } = renderPalette();
    const input = screen.getByRole("textbox");
    const options = screen.getAllByRole("option");

    expect(options[0]).toHaveAttribute("aria-selected", "true");
    expect(options[0]).toHaveTextContent("保存新链接");

    fireEvent.keyDown(input, { key: "Enter" });
    expect(props.onClose).toHaveBeenCalledTimes(1);
    expect(props.onOpenQuickSave).toHaveBeenCalledTimes(1);
  });

  it("cycles through quick actions with ArrowDown/ArrowUp wrap-around and hover sync", () => {
    const { props } = renderPalette();
    const input = screen.getByRole("textbox");
    const options = screen.getAllByRole("option");
    const lastIdx = options.length - 1;

    // Wrap up from index 0 -> last item
    fireEvent.keyDown(input, { key: "ArrowUp" });
    expect(options[lastIdx]).toHaveAttribute("aria-selected", "true");
    expect(options[0]).toHaveAttribute("aria-selected", "false");

    // Wrap down from last item -> index 0
    fireEvent.keyDown(input, { key: "ArrowDown" });
    expect(options[0]).toHaveAttribute("aria-selected", "true");

    // Move down once to "轻量启动页" (/start)
    fireEvent.keyDown(input, { key: "ArrowDown" });
    expect(options[1]).toHaveAttribute("aria-selected", "true");

    // Hover syncs highlight to index 2 ("前往主工作台")
    fireEvent.mouseEnter(options[2]);
    expect(options[2]).toHaveAttribute("aria-selected", "true");
    expect(options[1]).toHaveAttribute("aria-selected", "false");

    fireEvent.keyDown(input, { key: "Enter" });
    expect(props.onNavigate).toHaveBeenCalledWith("/");
    expect(props.onClose).toHaveBeenCalledTimes(1);
  });

  it("keeps Enter as apply-search when query is non-empty and no result is selected, then navigates results with arrows", async () => {
    const { props } = renderPalette();
    const input = screen.getByRole("textbox");

    fireEvent.change(input, { target: { value: "tokio" } });
    await waitFor(() => {
      expect(screen.getByText("First Result")).toBeInTheDocument();
    });

    const results = screen.getAllByRole("option");
    expect(results).toHaveLength(2);
    expect(results[0]).toHaveAttribute("aria-selected", "false");
    expect(results[1]).toHaveAttribute("aria-selected", "false");

    // Enter without arrow selection triggers existing "apply search" behavior.
    fireEvent.keyDown(input, { key: "Enter" });
    expect(props.onApplySearch).toHaveBeenCalledWith("tokio");
    expect(props.onSelectItem).not.toHaveBeenCalled();

    // ArrowDown highlights first result; ArrowDown again highlights second; Enter opens it.
    fireEvent.keyDown(input, { key: "ArrowDown" });
    expect(results[0]).toHaveAttribute("aria-selected", "true");
    fireEvent.keyDown(input, { key: "ArrowDown" });
    expect(results[1]).toHaveAttribute("aria-selected", "true");
    fireEvent.keyDown(input, { key: "Enter" });
    expect(props.onSelectItem).toHaveBeenCalledWith(MOCK_ITEMS[1]);
  });

  it("resets query and active highlight cleanly when reopened", () => {
    const { rerender, props, qc } = renderPalette();
    const input = screen.getByRole("textbox");
    fireEvent.keyDown(input, { key: "ArrowDown" });
    fireEvent.change(input, { target: { value: "abc" } });

    rerender(
      <QueryClientProvider client={qc}>
        <CommandPalette {...props} open={false} />
      </QueryClientProvider>,
    );
    rerender(
      <QueryClientProvider client={qc}>
        <CommandPalette {...props} open={true} />
      </QueryClientProvider>,
    );

    const reopenedInput = screen.getByRole("textbox");
    expect(reopenedInput).toHaveValue("");
    const options = screen.getAllByRole("option");
    expect(options[0]).toHaveAttribute("aria-selected", "true");
    expect(options[0]).toHaveTextContent("保存新链接");
  });

  it("closes on Escape", () => {
    const { props } = renderPalette();
    fireEvent.keyDown(window, { key: "Escape" });
    expect(props.onClose).toHaveBeenCalledTimes(1);
  });
});
