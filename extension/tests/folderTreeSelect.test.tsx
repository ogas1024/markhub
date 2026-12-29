import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { FolderTreeSelect } from "../src/popup/FolderTreeSelect";
import type { CachedFolder } from "../src/shared/types";

afterEach(() => {
  cleanup();
});

const SAMPLE_FOLDERS: CachedFolder[] = [
  {
    id: "fld_tech",
    parentId: null,
    name: "技术",
    path: "技术",
    depth: 0,
    isPrivate: false,
    itemCount: 3,
  },
  {
    id: "fld_net",
    parentId: "fld_tech",
    name: "家庭网络",
    path: "技术 / 家庭网络",
    depth: 1,
    isPrivate: false,
    itemCount: 5,
  },
  {
    id: "fld_openwrt",
    parentId: "fld_net",
    name: "OpenWrt",
    path: "技术 / 家庭网络 / OpenWrt",
    depth: 2,
    isPrivate: false,
    itemCount: 2,
  },
  {
    id: "fld_priv",
    parentId: null,
    name: "私人财务",
    path: "私人财务",
    depth: 0,
    isPrivate: true,
    itemCount: 1,
  },
  {
    id: "fld_tax",
    parentId: "fld_priv",
    name: "税务",
    path: "私人财务 / 税务",
    depth: 1,
    isPrivate: false,
    itemCount: 4,
  },
];

describe("FolderTreeSelect (#112)", () => {
  it("renders collapsed root hierarchy, toggles expand/collapse, and selects nested folders", () => {
    const onChange = vi.fn();
    render(
      <FolderTreeSelect
        id="test-folder"
        ariaLabel="文件夹"
        folders={SAMPLE_FOLDERS}
        value=""
        onChange={onChange}
      />,
    );

    const trigger = screen.getByRole("button", { name: "文件夹" });
    expect(trigger).toHaveAttribute("aria-expanded", "false");
    expect(trigger).toHaveTextContent("收件箱 (Inbox)");

    fireEvent.click(trigger);
    expect(trigger).toHaveAttribute("aria-expanded", "true");
    expect(screen.getByRole("listbox", { name: "文件夹列表" })).toBeInTheDocument();

    // Roots visible, nested children collapsed initially
    expect(screen.getByRole("option", { name: /技术/ })).toBeInTheDocument();
    expect(screen.getByRole("option", { name: /私人财务/ })).toBeInTheDocument();
    expect(screen.queryByRole("option", { name: /家庭网络/ })).not.toBeInTheDocument();

    // Expand 技术 -> 家庭网络 -> OpenWrt
    fireEvent.click(screen.getByRole("button", { name: "展开 技术" }));
    expect(screen.getByRole("option", { name: /家庭网络/ })).toBeInTheDocument();
    expect(screen.queryByRole("option", { name: /OpenWrt/ })).not.toBeInTheDocument();

    fireEvent.click(screen.getByRole("button", { name: "展开 家庭网络" }));
    const openwrtOption = screen.getByRole("option", { name: /OpenWrt/ });
    expect(openwrtOption).toBeInTheDocument();

    // Selecting a folder invokes onChange and closes popover
    fireEvent.click(openwrtOption);
    expect(onChange).toHaveBeenCalledWith("fld_openwrt");
    expect(trigger).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByRole("listbox")).not.toBeInTheDocument();
  });

  it("auto-expands ancestors of currently selected nested folder on open", () => {
    render(
      <FolderTreeSelect
        id="test-folder"
        ariaLabel="文件夹"
        folders={SAMPLE_FOLDERS}
        value="fld_openwrt"
        onChange={() => {}}
      />,
    );

    const trigger = screen.getByRole("button", { name: "文件夹" });
    expect(trigger).toHaveTextContent("技术 / 家庭网络 / OpenWrt");

    fireEvent.click(trigger);
    expect(screen.getByRole("option", { name: /家庭网络/ })).toBeInTheDocument();
    expect(screen.getByRole("option", { name: /OpenWrt/ })).toHaveAttribute(
      "aria-selected",
      "true",
    );
  });

  it("filters by folder name or path, auto-expands matching branches, and shows empty state", () => {
    render(
      <FolderTreeSelect
        id="test-folder"
        ariaLabel="文件夹"
        folders={SAMPLE_FOLDERS}
        value=""
        onChange={() => {}}
      />,
    );

    fireEvent.click(screen.getByRole("button", { name: "文件夹" }));
    const searchInput = screen.getByLabelText("搜索文件夹");

    fireEvent.change(searchInput, { target: { value: "openwrt" } });
    // Ancestors are auto-expanded and shown for path context, unrelated roots hidden
    expect(screen.getByRole("option", { name: /技术/ })).toBeInTheDocument();
    expect(screen.getByRole("option", { name: /家庭网络/ })).toBeInTheDocument();
    expect(screen.getByRole("option", { name: /OpenWrt/ })).toBeInTheDocument();
    expect(screen.queryByRole("option", { name: /私人财务/ })).not.toBeInTheDocument();

    fireEvent.change(searchInput, { target: { value: "不存在的目录" } });
    expect(screen.getByText("未找到匹配的文件夹")).toBeInTheDocument();
  });

  it("shows private lock indicator on private folders and their nested children", () => {
    render(
      <FolderTreeSelect
        id="test-folder"
        ariaLabel="文件夹"
        folders={SAMPLE_FOLDERS}
        value="fld_tax"
        onChange={() => {}}
      />,
    );

    const trigger = screen.getByRole("button", { name: "文件夹" });
    expect(trigger.querySelector('[aria-label="隐私文件夹"]')).not.toBeNull();

    fireEvent.click(trigger);
    const privOption = screen.getByRole("option", { name: /私人财务/ });
    const taxOption = screen.getByRole("option", { name: /税务/ });
    expect(privOption.querySelector('[aria-label="隐私文件夹"]')).not.toBeNull();
    expect(taxOption.querySelector('[aria-label="隐私文件夹"]')).not.toBeNull();
  });

  it("supports keyboard navigation (ArrowDown, ArrowUp, Enter, Escape) and click-outside close", () => {
    const onChange = vi.fn();
    render(
      <div>
        <FolderTreeSelect
          id="test-folder"
          ariaLabel="文件夹"
          folders={SAMPLE_FOLDERS}
          value=""
          onChange={onChange}
        />
        <button type="button">Outside</button>
      </div>,
    );

    const trigger = screen.getByRole("button", { name: "文件夹" });
    // Open with ArrowDown
    fireEvent.keyDown(trigger, { key: "ArrowDown" });
    expect(trigger).toHaveAttribute("aria-expanded", "true");

    const searchInput = screen.getByLabelText("搜索文件夹");
    // Currently active: Inbox -> ArrowDown -> 技术 -> ArrowDown -> 私人财务 -> ArrowUp -> 技术
    fireEvent.keyDown(searchInput, { key: "ArrowDown" });
    fireEvent.keyDown(searchInput, { key: "ArrowDown" });
    fireEvent.keyDown(searchInput, { key: "ArrowUp" });
    fireEvent.keyDown(searchInput, { key: "Enter" });
    expect(onChange).toHaveBeenCalledWith("fld_tech");
    expect(trigger).toHaveAttribute("aria-expanded", "false");

    // Re-open and close with Escape (no extra onChange)
    fireEvent.click(trigger);
    expect(trigger).toHaveAttribute("aria-expanded", "true");
    fireEvent.keyDown(screen.getByLabelText("搜索文件夹"), { key: "Escape" });
    expect(trigger).toHaveAttribute("aria-expanded", "false");
    expect(onChange).toHaveBeenCalledTimes(1);

    // Re-open and close via click-outside
    fireEvent.click(trigger);
    expect(trigger).toHaveAttribute("aria-expanded", "true");
    fireEvent.mouseDown(screen.getByRole("button", { name: "Outside" }));
    expect(trigger).toHaveAttribute("aria-expanded", "false");
  });

  it("respects disabled state and does not open dropdown", () => {
    render(
      <FolderTreeSelect
        id="test-folder"
        ariaLabel="文件夹"
        folders={SAMPLE_FOLDERS}
        value="fld_tech"
        disabled
        onChange={() => {}}
      />,
    );

    const trigger = screen.getByRole("button", { name: "文件夹" });
    expect(trigger).toBeDisabled();
    expect(trigger).toHaveAttribute("aria-expanded", "false");

    fireEvent.click(trigger);
    fireEvent.keyDown(trigger, { key: "ArrowDown" });
    expect(trigger).toHaveAttribute("aria-expanded", "false");
    expect(screen.queryByRole("listbox")).not.toBeInTheDocument();
  });
});
