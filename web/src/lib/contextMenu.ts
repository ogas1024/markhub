export interface ContextMenuAnchor {
  x: number;
  y: number;
  /** Optional trigger identifier matching `data-context-menu-trigger` so clicking the same button toggles closed. */
  triggerId?: string;
}

export interface RectBox {
  left: number;
  right: number;
  top: number;
  bottom: number;
}

const DEFAULT_MARGIN = 8;

/**
 * Preserves native browser right-click inside editable fields, on selected text,
 * and whenever the user holds Shift + Right-Click.
 */
export function shouldBypassContextMenu(
  e: Pick<MouseEvent, "shiftKey" | "target">,
): boolean {
  if (e.shiftKey) return true;
  const target = e.target;
  if (target instanceof Element) {
    if (
      target.closest(
        'input, textarea, select, [contenteditable=""], [contenteditable="true"]',
      )
    ) {
      return true;
    }
    if (target instanceof HTMLElement && target.isContentEditable) {
      return true;
    }
  }
  const selection = typeof window !== "undefined" ? window.getSelection() : null;
  if (selection && selection.toString().trim().length > 0) {
    return true;
  }
  return false;
}

export function getButtonMenuAnchor(
  el: HTMLElement,
  triggerId?: string,
): ContextMenuAnchor {
  const rect = el.getBoundingClientRect();
  return {
    x: rect.left,
    y: rect.bottom + 4,
    triggerId,
  };
}

export function computeMenuPosition(
  anchor: { x: number; y: number },
  size: { width: number; height: number },
  viewport: { width: number; height: number },
  margin = DEFAULT_MARGIN,
): { left: number; top: number } {
  let left = anchor.x;
  let top = anchor.y;

  if (left + size.width > viewport.width - margin) {
    left = left - size.width;
  }
  const maxLeft = Math.max(margin, viewport.width - size.width - margin);
  left = Math.min(Math.max(margin, left), maxLeft);

  if (top + size.height > viewport.height - margin) {
    top = top - size.height;
  }
  const maxTop = Math.max(margin, viewport.height - size.height - margin);
  top = Math.min(Math.max(margin, top), maxTop);

  return { left, top };
}

export function computeSubmenuPosition(
  parentRect: RectBox,
  size: { width: number; height: number },
  viewport: { width: number; height: number },
  margin = DEFAULT_MARGIN,
): { left: number; top: number } {
  let left = parentRect.right + 4;
  if (left + size.width > viewport.width - margin) {
    left = parentRect.left - size.width - 4;
  }
  const maxLeft = Math.max(margin, viewport.width - size.width - margin);
  left = Math.min(Math.max(margin, left), maxLeft);

  let top = parentRect.top - 4;
  const maxTop = Math.max(margin, viewport.height - size.height - margin);
  top = Math.min(Math.max(margin, top), maxTop);

  return { left, top };
}
