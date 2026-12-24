import { describe, expect, it } from "vitest";
import { extractWbiKeyFromUrl, getMixinKey, md5Hex, signWbiParams } from "../src/shared/wbi";

describe("Bilibili WBI signer & RFC 1321 MD5", () => {
  it("matches RFC 1321 MD5 test vectors", () => {
    expect(md5Hex("")).toBe("d41d8cd98f00b204e9800998ecf8427e");
    expect(md5Hex("a")).toBe("0cc175b9c0f1b6a831c399e269772661");
    expect(md5Hex("abc")).toBe("900150983cd24fb0d6963f7d28e17f72");
    expect(md5Hex("message digest")).toBe("f96b697d7cb7938d525a2f31aaf161d0");
    expect(md5Hex("abcdefghijklmnopqrstuvwxyz")).toBe("c3fcd3d76192e4007dfb496cca67e13b");
  });

  it("extracts WBI image keys and derives the canonical 32-char mixin key", () => {
    const imgKey = extractWbiKeyFromUrl(
      "https://i0.hdslb.com/bfs/wbi/7cd084941338484aae1ad9425b84077c.png",
    );
    const subKey = extractWbiKeyFromUrl(
      "https://i0.hdslb.com/bfs/wbi/4932caff0ff746eab6f01bf08b70ac45.png",
    );
    expect(imgKey).toBe("7cd084941338484aae1ad9425b84077c");
    expect(subKey).toBe("4932caff0ff746eab6f01bf08b70ac45");
    expect(getMixinKey(imgKey, subKey)).toBe("ea1db124af3c7062474693fa704f4ff8");
  });

  it("sorts params, strips disallowed characters, and computes deterministic w_rid", () => {
    const signed = signWbiParams(
      { vmid: 539418077, pn: 1, ps: 50, note: "hello!*(world)'" },
      {
        imgKey: "7cd084941338484aae1ad9425b84077c",
        subKey: "4932caff0ff746eab6f01bf08b70ac45",
      },
      1700000000,
    );
    expect(signed).toContain("note=helloworld");
    expect(signed).toContain("pn=1&ps=50&vmid=539418077&wts=1700000000&w_rid=");
    const match = /w_rid=([0-9a-f]{32})$/.exec(signed);
    expect(match).not.toBeNull();
  });
});
