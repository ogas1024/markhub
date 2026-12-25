import { describe, expect, it } from "vitest";
import {
  computeFolderDropPosition,
  computeFolderReorderPlan,
  isFolderDropValid,
  isFolderSelfOrDescendant,
} from "./dnd";
import type { FolderTreeNodeDTO } from "./types";

function makeFolder(
  id: string,
  name: string,
  parentId?: string,
  children: FolderTreeNodeDTO[] = [],
): FolderTreeNodeDTO {
  return {
    id,
    parent_id: parentId,
    name,
    icon: "",
    sort_order: 0,
    is_private: false,
    item_count: 0,
    subtree_item_count: 0,
    created_at: "2026-12-01T00:00:00Z",
    updated_at: "2026-12-01T00:00:00Z",
    children,
  };
}

const SAMPLE_TREE: FolderTreeNodeDTO[] = [
  makeFolder("fld_a", "Alpha", undefined, [
    makeFolder("fld_a1", "Child 1", "fld_a", [
      makeFolder("fld_a1a", "Grandchild", "fld_a1"),
    ]),
    makeFolder("fld_a2", "Child 2", "fld_a"),
  ]),
  makeFolder("fld_b", "Beta"),
  makeFolder("fld_c", "Gamma"),
];

describe("dnd folder tree helpers", () => {
  it("classifies top/middle/bottom pointer zones accurately", () => {
    const rect = { top: 100, height: 40 };
    expect(computeFolderDropPosition(104, rect)).toBe("before");
    expect(computeFolderDropPosition(120, rect)).toBe("inside");
    expect(computeFolderDropPosition(136, rect)).toBe("after");
    expect(computeFolderDropPosition(0, { top: 0, height: 0 })).toBe("inside");
  });

  it("blocks self and descendant drops for inside, before, and after", () => {
    expect(isFolderSelfOrDescendant(SAMPLE_TREE, "fld_a", "fld_a")).toBe(true);
    expect(isFolderSelfOrDescendant(SAMPLE_TREE, "fld_a", "fld_a1")).toBe(true);
    expect(isFolderSelfOrDescendant(SAMPLE_TREE, "fld_a", "fld_a1a")).toBe(true);
    expect(isFolderSelfOrDescendant(SAMPLE_TREE, "fld_a", "fld_b")).toBe(false);

    expect(isFolderDropValid(SAMPLE_TREE, "fld_a", { type: "inside", targetId: "fld_a" })).toBe(false);
    expect(isFolderDropValid(SAMPLE_TREE, "fld_a", { type: "inside", targetId: "fld_a1" })).toBe(false);
    expect(isFolderDropValid(SAMPLE_TREE, "fld_a", { type: "inside", targetId: "fld_a1a" })).toBe(false);
    expect(isFolderDropValid(SAMPLE_TREE, "fld_a", { type: "before", targetId: "fld_a1" })).toBe(false);
    expect(isFolderDropValid(SAMPLE_TREE, "fld_a", { type: "after", targetId: "fld_a1a" })).toBe(false);
    expect(isFolderDropValid(SAMPLE_TREE, "fld_a", { type: "inside", targetId: "fld_b" })).toBe(true);
    expect(isFolderDropValid(SAMPLE_TREE, "fld_a", { type: "after", targetId: "fld_b" })).toBe(true);
  });

  it("computes sibling reorder, cross-parent reparent, nesting, and root un-nesting plans", () => {
    // Reorder root siblings: move Gamma before Alpha
    expect(
      computeFolderReorderPlan(SAMPLE_TREE, "fld_c", { type: "before", targetId: "fld_a" }),
    ).toEqual({
      parentId: null,
      orderedIds: ["fld_c", "fld_a", "fld_b"],
    });

    // No-op sibling drop returns null
    expect(
      computeFolderReorderPlan(SAMPLE_TREE, "fld_a", { type: "before", targetId: "fld_b" }),
    ).toBeNull();

    // Nest Beta inside Alpha (appended after existing children)
    expect(
      computeFolderReorderPlan(SAMPLE_TREE, "fld_b", { type: "inside", targetId: "fld_a" }),
    ).toEqual({
      parentId: "fld_a",
      orderedIds: ["fld_a1", "fld_a2", "fld_b"],
    });

    // Dropping direct child onto its own parent is a no-op
    expect(
      computeFolderReorderPlan(SAMPLE_TREE, "fld_a1", { type: "inside", targetId: "fld_a" }),
    ).toBeNull();

    // Reparent & reorder in one move: pull Grandchild directly before Beta at root
    expect(
      computeFolderReorderPlan(SAMPLE_TREE, "fld_a1a", { type: "before", targetId: "fld_b" }),
    ).toEqual({
      parentId: null,
      orderedIds: ["fld_a", "fld_a1a", "fld_b", "fld_c"],
    });

    // Pull nested folder to root drop zone
    expect(
      computeFolderReorderPlan(SAMPLE_TREE, "fld_a1a", { type: "root" }),
    ).toEqual({
      parentId: null,
      orderedIds: ["fld_a", "fld_b", "fld_c", "fld_a1a"],
    });

    // Cycle attempts always return null
    expect(
      computeFolderReorderPlan(SAMPLE_TREE, "fld_a", { type: "inside", targetId: "fld_a1a" }),
    ).toBeNull();
  });
});
