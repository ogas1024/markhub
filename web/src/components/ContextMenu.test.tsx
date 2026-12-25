import { afterEach, describe, expect, it, vi } from "vitest";
import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { ContextMenu, type ContextMenuEntry } from "./ContextMenu";
import {
  computeMenuPosition,
  computeSubmenuPosition,
  shouldBypassContextMenu,
} from "../lib/contextMenu";

describe("contextMenu helpers (#61)", () => {
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it("computes viewport-clamped menu positions with bottom/right auto-flip", () => {
    // Normal placement within viewport
    expect(
      computeMenuPosition({ x: 100, y: 120 }, { width: 200, height: 180 }, { width: 1280, height: 800 }),
    ).toEqual({ left: 100, top: 120 });

    // Near right edge -> flips left
    expect(
      computeMenuPosition({ x: 1200, y: 120 }, { width: 200, height: 180 }, { width: 1280, height: 800 }),
    ).toEqual({ left: 1000, top: 120 });

    // Near bottom edge -> flips up
    expect(
      computeMenuPosition({ x: 100, y: 740 }, { width: 200, height: 180 }, { width: 1280, height: 800 }),
    ).toEqual({ left: 100, top: 560 });

    // Near bottom-right corner -> flips both directions
    expect(
      computeMenuPosition({ x: 1250, y: 780 }, { width: 200, height: 180 }, { width: 1280, height: 800 }),
    ).toEqual({ left: 1050, top: 600 });

    // Clamps to minimum margin on tiny viewports
    expect(
      computeMenuPosition({ x: 50, y: 50 }, { width: 260, height: 260 }, { width: 240, height: 240 }),
    ).toEqual({ left: 8, top: 8 });
  });

  it("computes submenu positions flipping left near right edge and clamping vertically", () => {
    // Normal right-side submenu
    expect(
      computeSubmenuPosition(
        { left: 100, right: 300, top: 150, bottom: 182 },
        { width: 200, height: 180 },
        { width: 1280, height: 800 },
      ),
    ).toEqual({ left: 304, top: 146 });

    // Flips left when overflowing right edge and clamps above bottom edge
    expect(
      computeSubmenuPosition(
        { left: 1000, right: 1200, top: 700, bottom: 732 },
        { width: 220, height: 200 },
        { width: 1280, height: 800 },
      ),
    ).toEqual({ left: 776, top: 592 });
  });

  it("bypasses custom context menu on Shift+Right-Click, editable elements, and text selection", () => {
    const plainDiv = document.createElement("div");
    const input = document.createElement("input");
    const textarea = document.createElement("textarea");
    const editableDiv = document.createElement("div");
    editableDiv.setAttribute("contenteditable", "true");
    document.body.append(plainDiv, input, textarea, editableDiv);

    expect(shouldBypassContextMenu({ shiftKey: false, target: plainDiv })).toBe(false);
    expect(shouldBypassContextMenu({ shiftKey: true, target: plainDiv })).toBe(true);
    expect(shouldBypassContextMenu({ shiftKey: false, target: input })).toBe(true);
    expect(shouldBypassContextMenu({ shiftKey: false, target: textarea })).toBe(true);
    expect(shouldBypassContextMenu({ shiftKey: false, target: editableDiv })).toBe(true);

    vi.spyOn(window, "getSelection").mockReturnValue({
      toString: () => "selected snippet",
    } as Selection);
    expect(shouldBypassContextMenu({ shiftKey: false, target: plainDiv })).toBe(true);

    plainDiv.remove();
    input.remove();
    textarea.remove();
    editableDiv.remove();
  });
});

describe("ContextMenu component (#61)", () => {
  afterEach(() => {
    cleanup();
    vi.restoreAllMocks();
  });

  it("supports keyboard Esc, Arrow navigation, submenu ArrowRight/ArrowLeft, Enter, and outside click dismissal", () => {
    const onFirst = vi.fn();
    const onSubChild = vi.fn();
    const onLast = vi.fn();
    const onClose = vi.fn();

    const entries: ContextMenuEntry[] = [
      { id: "first", label: "打开链接", onSelect: onFirst },
      { id: "disabled", label: "禁用项", disabled: true, onSelect: vi.fn() },
      { type: "separator", id: "sep-1" },
      {
        id: "move",
        label: "移动到文件夹…",
        children: [
          { id: "inbox", label: "收件箱 (Inbox)", onSelect: onSubChild },
          { id: "tech", label: "技术", onSelect: vi.fn() },
        ],
      },
      { id: "delete", label: "移入回收站", danger: true, onSelect: onLast },
    ];

    const { rerender } = render(
      <ContextMenu
        anchor={{ x: 120, y: 140 }}
        entries={entries}
        onClose={onClose}
        ariaLabel="测试菜单"
      />,
    );

    const rootMenu = screen.getByRole("menu", { name: "测试菜单" });
    expect(rootMenu).toBeInTheDocument();

    // ArrowDown focuses first enabled item; next ArrowDown skips disabled item & separator to "移动到文件夹…"
    fireEvent.keyDown(document, { key: "ArrowDown" });
    expect(document.activeElement).toBe(screen.getByRole("menuitem", { name: "打开链接" }));

    fireEvent.keyDown(document, { key: "ArrowDown" });
    expect(document.activeElement).toBe(screen.getByRole("menuitem", { name: "移动到文件夹…" }));

    // ArrowRight opens submenu and focuses first child
    fireEvent.keyDown(document, { key: "ArrowRight" });
    expect(screen.getByRole("menu", { name: "移动到文件夹…" })).toBeInTheDocument();
    expect(document.activeElement).toBe(screen.getByRole("menuitem", { name: "收件箱 (Inbox)" }));

    // ArrowLeft closes submenu and returns focus to parent item
    fireEvent.keyDown(document, { key: "ArrowLeft" });
    expect(screen.queryByRole("menu", { name: "移动到文件夹…" })).not.toBeInTheDocument();
    expect(document.activeElement).toBe(screen.getByRole("menuitem", { name: "移动到文件夹…" }));

    // ArrowRight + Enter triggers submenu child and closes menu
    fireEvent.keyDown(document, { key: "ArrowRight" });
    fireEvent.keyDown(document, { key: "Enter" });
    expect(onSubChild).toHaveBeenCalledTimes(1);
    expect(onClose).toHaveBeenCalledTimes(1);

    // Re-open to test Escape and outside click
    onClose.mockClear();
    rerender(
      <ContextMenu
        anchor={{ x: 122, y: 142 }}
        entries={entries}
        onClose={onClose}
        ariaLabel="测试菜单"
      />,
    );

    // ArrowUp wraps to last enabled item ("移入回收站")
    fireEvent.keyDown(document, { key: "ArrowUp" });
    expect(document.activeElement).toBe(screen.getByRole("menuitem", { name: "移入回收站" }));

    fireEvent.keyDown(document, { key: "Escape" });
    expect(onClose).toHaveBeenCalledTimes(1);

    // Outside mousedown dismisses menu
    onClose.mockClear();
    fireEvent.mouseDown(document.body);
    expect(onClose).toHaveBeenCalledTimes(1);
  });

  it("flips rendered position when anchored near bottom-right viewport edges", () => {
    const origW = window.innerWidth;
    const origH = window.innerHeight;
    Object.defineProperty(window, "innerWidth", { value: 800, configurable: true });
    Object.defineProperty(window, "innerHeight", { value: 600, configurable: true });

    try {
      render(
        <ContextMenu
          anchor={{ x: 780, y: 580 }}
          entries={[
            { id: "a", label: "操作 A", onSelect: vi.fn() },
            { id: "b", label: "操作 B", onSelect: vi.fn() },
          ]}
          onClose={vi.fn()}
          ariaLabel="边界菜单"
        />,
      );

      const menu = screen.getByRole("menu", { name: "边界菜单" });
      const left = Number.parseFloat(menu.style.left);
      const top = Number.parseFloat(menu.style.top);
      expect(left).toBeLessThan(780);
      expect(top).toBeLessThan(580);
      expect(left).toBeGreaterThanOrEqual(8);
      expect(top).toBeGreaterThanOrEqual(8);
    } finally {
      Object.defineProperty(window, "innerWidth", { value: origW, configurable: true });
      Object.defineProperty(window, "innerHeight", { value: origH, configurable: true });
    }
  });
});
