import { afterEach, beforeEach, describe, expect, it } from "vitest";
import { formatDisplayUrl } from "./format";
import {
  WORKBENCH_VIEW_MODE_STORAGE_KEY,
  readStoredViewMode,
  writeStoredViewMode,
} from "./viewMode";

describe("formatDisplayUrl", () => {
  it("strips scheme, leading www., and trailing slashes while preserving host + path + query", () => {
    expect(formatDisplayUrl("https://www.bilibili.com/video/BV1xx411c7mD")).toBe(
      "bilibili.com/video/BV1xx411c7mD",
    );
    expect(formatDisplayUrl("http://www.example.com/")).toBe("example.com");
    expect(formatDisplayUrl("https://docs.rs/tokio/latest/tokio/")).toBe(
      "docs.rs/tokio/latest/tokio",
    );
    expect(formatDisplayUrl("https://www.youtube.com/watch?v=dQw4w9WgXcQ")).toBe(
      "youtube.com/watch?v=dQw4w9WgXcQ",
    );
    expect(formatDisplayUrl("https://bbs.nga.cn/read.php?tid=123456#l2")).toBe(
      "bbs.nga.cn/read.php?tid=123456",
    );
  });

  it("preserves non-default ports and decodes readable UTF-8 paths", () => {
    expect(formatDisplayUrl("http://localhost:8080/items/42/")).toBe(
      "localhost:8080/items/42",
    );
    expect(
      formatDisplayUrl("https://zh.wikipedia.org/wiki/%E8%BD%AF%E8%B7%AF%E7%94%B1"),
    ).toBe("zh.wikipedia.org/wiki/软路由");
  });

  it("handles malformed percent-encoding, non-http schemes, and unparseable values safely", () => {
    expect(formatDisplayUrl("https://example.com/%E0%A4%A")).toBe(
      "example.com/%E0%A4%A",
    );
    expect(formatDisplayUrl("javascript:alert(1)")).toBe("javascript:alert(1)");
    expect(formatDisplayUrl("www.example.org/notes/")).toBe("example.org/notes");
    expect(formatDisplayUrl("   ")).toBe("");
  });
});

describe("workbench view mode storage", () => {
  beforeEach(() => {
    window.localStorage.clear();
  });

  afterEach(() => {
    window.localStorage.clear();
  });

  it("defaults to list and persists valid view modes", () => {
    expect(readStoredViewMode()).toBe("list");

    writeStoredViewMode("table");
    expect(window.localStorage.getItem(WORKBENCH_VIEW_MODE_STORAGE_KEY)).toBe("table");
    expect(readStoredViewMode()).toBe("table");

    writeStoredViewMode("card");
    expect(readStoredViewMode()).toBe("card");
  });

  it("ignores corrupt or unknown stored values", () => {
    window.localStorage.setItem(WORKBENCH_VIEW_MODE_STORAGE_KEY, "kanban");
    expect(readStoredViewMode()).toBe("list");
  });
});
