import { describe, expect, it } from "vitest";
import { parseShareTarget } from "./shareTarget";

describe("parseShareTarget", () => {
  it("parses explicit url, title, and text commentary into note", () => {
    const res = parseShareTarget(
      "?url=https%3A%2F%2Fgithub.com%2Fogas1024%2Fmarkhub&title=MarkHub&text=%E9%87%8D%E7%82%B9%E7%9C%8B%20README",
    );
    expect(res).toEqual({
      url: "https://github.com/ogas1024/markhub",
      title: "MarkHub",
      note: "重点看 README",
      hasParams: true,
      missingUrl: false,
    });
  });

  it("extracts URL embedded inside mobile share text and preserves surrounding note", () => {
    const res = parseShareTarget(
      "?title=%E8%BD%AF%E8%B7%AF%E7%94%B1%E6%95%99%E7%A8%8B&text=%E5%BF%AB%E6%9D%A5%E7%9C%8B%20https%3A%2F%2Fb23.tv%2Fabc1234%EF%BC%8C%E9%87%8D%E7%82%B9%E7%9C%8B%20P2",
    );
    expect(res.url).toBe("https://b23.tv/abc1234");
    expect(res.title).toBe("软路由教程");
    expect(res.note).toBe("快来看 ，重点看 P2");
    expect(res.missingUrl).toBe(false);
  });

  it("strips unbalanced trailing brackets without damaging balanced Wikipedia URLs", () => {
    const wiki = parseShareTarget(
      "?text=%E5%8F%82%E8%80%83(https%3A%2F%2Fen.wikipedia.org%2Fwiki%2FGo_(programming_language))",
    );
    expect(wiki.url).toBe("https://en.wikipedia.org/wiki/Go_(programming_language)");
    expect(wiki.missingUrl).toBe(false);
  });

  it("avoids duplicating URL into title/note when share params repeat the link", () => {
    const res = parseShareTarget(
      "?url=https%3A%2F%2Fexample.com%2Fpost&title=https%3A%2F%2Fexample.com%2Fpost&text=https%3A%2F%2Fexample.com%2Fpost",
    );
    expect(res.url).toBe("https://example.com/post");
    expect(res.title).toBe("");
    expect(res.note).toBe("");
  });

  it("rejects non-http schemes and reports missingUrl for plain-text shares", () => {
    const js = parseShareTarget("?url=javascript:alert(1)&text=%E7%BA%AF%E6%96%87%E6%9C%AC%E7%89%87%E6%AE%B5");
    expect(js.url).toBe("");
    expect(js.note).toBe("纯文本片段");
    expect(js.hasParams).toBe(true);
    expect(js.missingUrl).toBe(true);
  });

  it("returns empty non-payload result when opened directly at /share", () => {
    expect(parseShareTarget("")).toEqual({
      url: "",
      title: "",
      note: "",
      hasParams: false,
      missingUrl: false,
    });
  });
});
