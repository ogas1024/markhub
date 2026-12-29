import { describe, expect, it } from "vitest";
import { hashCanonicalKey, sha256Hex } from "../src/shared/hash";
import {
  buildCachedFolderTree,
  buildLocalKeyCache,
  flattenFolderTree,
  getAncestorFolderIds,
  isCachedFolderPrivate,
  isPlatformIndicatorEntity,
  lookupUrlLocally,
  markLocalCacheItemThumbnail,
  removeLocalCacheItemById,
  upsertLocalCacheItem,
} from "../src/shared/localCache";
import { DEFAULT_SETTINGS, type ExtensionSettings, type FolderTreeNodeDTO } from "../src/shared/types";

const CONFIGURED_SETTINGS: ExtensionSettings = {
  ...DEFAULT_SETTINGS,
  serverUrl: "https://markhub.example.com",
  apiToken: "mh_test_token",
};

const SAMPLE_TREE: FolderTreeNodeDTO[] = [
  {
    id: "fld_tech",
    parent_id: null,
    name: "技术",
    icon: "cpu",
    sort_order: 0,
    is_private: false,
    item_count: 5,
    subtree_item_count: 12,
    children: [
      {
        id: "fld_net",
        parent_id: "fld_tech",
        name: "家庭网络",
        icon: "network",
        sort_order: 0,
        is_private: false,
        item_count: 7,
        subtree_item_count: 7,
        children: [],
      },
    ],
  },
  {
    id: "fld_priv",
    parent_id: null,
    name: "私人财务",
    icon: "lock",
    sort_order: 1,
    is_private: true,
    item_count: 2,
    subtree_item_count: 2,
    children: [],
  },
];

describe("SHA-256 canonical key hashing", () => {
  it("matches NIST FIPS 180-4 test vectors", () => {
    expect(sha256Hex("")).toBe("e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855");
    expect(sha256Hex("abc")).toBe(
      "ba7816bf8f01cfea414140de5dae2223b00361a396177a9cb410ff61f20015ad",
    );
    expect(sha256Hex("abcdbcdecdefdefgefghfghighijhijkijkljklmklmnlmnomnopnopq")).toBe(
      "248d6a61d20638b8e5c026930c3e6039a33ce45964ff2167f6ecedd419db06c1",
    );
  });

  it("produces compact 32-char (128-bit) hex hashes for local storage", () => {
    const h = hashCanonicalKey("bilibili:video:BV17x411w7KC");
    expect(h).toMatch(/^[0-9a-f]{32}$/);
  });
});

describe("local canonical-key hash cache (F-EXT-2 & A11)", () => {
  const folders = flattenFolderTree(SAMPLE_TREE);
  const cache = buildLocalKeyCache(
    [
      {
        item_id: "itm_bili",
        canonical_key: "bilibili:video:BV17x411w7KC",
        platform: "bilibili",
        kind: "video",
        folder_id: "fld_net",
        has_thumbnail: true,
      },
      {
        item_id: "itm_gh",
        canonical_key: "github:repo:ogas1024/markhub",
        platform: "github",
        kind: "repo",
        folder_id: null,
        has_thumbnail: false,
      },
      {
        item_id: "itm_yt",
        canonical_key: "youtube:video:dQw4w9WgXcQ",
        platform: "youtube",
        kind: "video",
        folder_id: "fld_tech",
      },
      {
        item_id: "itm_up",
        canonical_key: "bilibili:account:539418077",
        platform: "bilibili",
        kind: "account",
        folder_id: "fld_tech",
      },
    ],
    "2026-12-24T04:00:00Z",
  );

  it("stores only SHA-256 hashes (no plaintext URLs or canonical keys in cache keys)", () => {
    const serialized = JSON.stringify(cache);
    expect(serialized).not.toContain("BV17x411w7KC");
    expect(serialized).not.toContain("ogas1024/markhub");
    expect(cache.total).toBe(4);
  });

  it("matches Bilibili tracking-param & av-id variants locally with hints and nested folder path", () => {
    const hitByBv = lookupUrlLocally(
      "https://www.bilibili.com/video/BV17x411w7KC/?spm_id_from=333.1007&vd_source=abc&p=2&t=120",
      cache,
      folders,
      CONFIGURED_SETTINGS,
    );
    expect(hitByBv.saved).toBe(true);
    expect(hitByBv.itemId).toBe("itm_bili");
    expect(hitByBv.folderName).toBe("家庭网络");
    expect(hitByBv.folderPath).toBe("技术 / 家庭网络");
    expect(hitByBv.isPlatformEntity).toBe(true);
    expect(hitByBv.hints).toEqual({ p: "2", t: "120" });
    expect(hitByBv.suggestedNoteAppend).toContain("P2 · t=120");

    const hitByAv = lookupUrlLocally(
      "https://m.bilibili.com/video/av170001",
      cache,
      folders,
      CONFIGURED_SETTINGS,
    );
    expect(hitByAv.saved).toBe(true);
    expect(hitByAv.itemId).toBe("itm_bili");
  });

  it("matches GitHub repo case-insensitively and resolves Inbox when folder_id is null", () => {
    const hit = lookupUrlLocally(
      "https://github.com/OGAS1024/MarkHub/",
      cache,
      folders,
      CONFIGURED_SETTINGS,
    );
    expect(hit.saved).toBe(true);
    expect(hit.itemId).toBe("itm_gh");
    expect(hit.folderPath).toBe("Inbox");
    expect(hit.isPlatformEntity).toBe(true);

    const issue = lookupUrlLocally(
      "https://github.com/ogas1024/markhub/issues/35",
      cache,
      folders,
      CONFIGURED_SETTINGS,
    );
    expect(issue.saved).toBe(false);
    expect(issue.kind).toBe("link");
    expect(issue.isPlatformEntity).toBe(false);
  });

  it("matches YouTube shorts/youtu.be variants and Bilibili UP space locally", () => {
    expect(
      lookupUrlLocally("https://youtu.be/dQw4w9WgXcQ?si=track&t=42", cache, folders, CONFIGURED_SETTINGS),
    ).toMatchObject({
      saved: true,
      itemId: "itm_yt",
      folderPath: "技术",
      hints: { t: "42" },
    });

    expect(
      lookupUrlLocally("https://space.bilibili.com/539418077/video", cache, folders, CONFIGURED_SETTINGS),
    ).toMatchObject({
      saved: true,
      itemId: "itm_up",
      kind: "account",
      isPlatformEntity: true,
    });
  });

  it("supports optimistic local cache upsert & removal without network sync", () => {
    const updated = upsertLocalCacheItem(cache, {
      id: "itm_new",
      canonical_key: "url:example.com/article",
      platform: "web",
      kind: "link",
      folder_id: "fld_tech",
    });
    expect(updated.total).toBe(5);
    expect(
      lookupUrlLocally("https://example.com/article?utm_source=rss", updated, folders, CONFIGURED_SETTINGS),
    ).toMatchObject({
      saved: true,
      itemId: "itm_new",
      folderPath: "技术",
    });

    const removed = removeLocalCacheItemById(updated, "itm_new");
    expect(removed.total).toBe(4);
    expect(
      lookupUrlLocally("https://example.com/article", removed, folders, CONFIGURED_SETTINGS).saved,
    ).toBe(false);
  });

  it("identifies platform indicator entities accurately", () => {
    expect(isPlatformIndicatorEntity("bilibili", "video")).toBe(true);
    expect(isPlatformIndicatorEntity("bilibili", "account")).toBe(true);
    expect(isPlatformIndicatorEntity("youtube", "video")).toBe(true);
    expect(isPlatformIndicatorEntity("youtube", "account")).toBe(true);
    expect(isPlatformIndicatorEntity("github", "repo")).toBe(true);
    expect(isPlatformIndicatorEntity("github", "link")).toBe(false);
    expect(isPlatformIndicatorEntity("web", "link")).toBe(false);
  });

  it("tracks hasThumbnail from canonical-keys sync and updates it locally without network calls", () => {
    const withThumb = lookupUrlLocally(
      "https://www.bilibili.com/video/BV17x411w7KC",
      cache,
      folders,
      CONFIGURED_SETTINGS,
    );
    expect(withThumb.hasThumbnail).toBe(true);

    const missingThumb = lookupUrlLocally(
      "https://github.com/ogas1024/markhub",
      cache,
      folders,
      CONFIGURED_SETTINGS,
    );
    expect(missingThumb.hasThumbnail).toBe(false);

    const marked = markLocalCacheItemThumbnail(cache, "itm_gh", true);
    expect(
      lookupUrlLocally("https://github.com/ogas1024/markhub", marked, folders, CONFIGURED_SETTINGS)
        .hasThumbnail,
    ).toBe(true);

    const upserted = upsertLocalCacheItem(marked, {
      id: "itm_gh",
      canonical_key: "github:repo:ogas1024/markhub",
      platform: "github",
      kind: "repo",
      folder_id: "fld_tech",
    });
    expect(
      lookupUrlLocally("https://github.com/ogas1024/markhub", upserted, folders, CONFIGURED_SETTINGS)
        .hasThumbnail,
    ).toBe(true);
  });
});

describe("cached folder tree reconstruction helpers", () => {
  const flatFolders = [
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
    {
      id: "fld_orphan",
      parentId: "fld_missing",
      name: "孤立目录",
      path: "孤立目录",
      depth: 1,
      isPrivate: false,
      itemCount: 0,
    },
  ];

  it("reconstructs multi-level hierarchy, attaches orphans as roots, and propagates privacy", () => {
    const roots = buildCachedFolderTree(flatFolders);
    expect(roots.map((r) => r.folder.id)).toEqual(["fld_tech", "fld_priv", "fld_orphan"]);
    expect(roots[0].children.map((c) => c.folder.id)).toEqual(["fld_net"]);
    expect(roots[0].children[0].children.map((c) => c.folder.id)).toEqual(["fld_openwrt"]);
    expect(roots[1].isPrivate).toBe(true);
    expect(roots[1].children[0].folder.id).toBe("fld_tax");
    expect(roots[1].children[0].isPrivate).toBe(true);
  });

  it("computes ancestor folder IDs and inherited privacy safely", () => {
    expect(getAncestorFolderIds(flatFolders, "fld_openwrt")).toEqual(["fld_net", "fld_tech"]);
    expect(getAncestorFolderIds(flatFolders, "fld_tech")).toEqual([]);
    expect(getAncestorFolderIds(flatFolders, "")).toEqual([]);

    expect(isCachedFolderPrivate(flatFolders, "fld_priv")).toBe(true);
    expect(isCachedFolderPrivate(flatFolders, "fld_tax")).toBe(true);
    expect(isCachedFolderPrivate(flatFolders, "fld_openwrt")).toBe(false);
    expect(isCachedFolderPrivate(flatFolders, "")).toBe(false);
  });
});
