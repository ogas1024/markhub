import { describe, expect, it } from "vitest";
import fixtures from "../../../shared/url-rules-fixtures.json";
import { avToBv, normalizeUrl } from "./urlnorm";

interface FixtureCase {
  name: string;
  input: string;
  platform?: string;
  kind?: string;
  canonical_key?: string;
  external_id?: string;
  normalized_url?: string;
  hints?: Record<string, string>;
  is_short_link?: boolean;
  expect_error?: boolean;
}

describe("shared url-rules.json cross-language parity", () => {
  const cases = fixtures.cases as FixtureCase[];

  it("loads shared url-rules fixtures", () => {
    expect(cases.length).toBeGreaterThan(0);
  });

  for (const tc of cases) {
    it(tc.name, () => {
      if (tc.expect_error) {
        expect(() => normalizeUrl(tc.input)).toThrow();
        return;
      }
      const res = normalizeUrl(tc.input);
      expect(res.platform).toBe(tc.platform);
      expect(res.kind).toBe(tc.kind);
      expect(res.canonicalKey).toBe(tc.canonical_key);
      expect(res.externalId).toBe(tc.external_id ?? "");
      expect(res.normalizedUrl).toBe(tc.normalized_url);
      expect(res.isShortLink).toBe(Boolean(tc.is_short_link));
      expect(res.hints).toEqual(tc.hints ?? {});
    });
  }

  it("converts known Bilibili av IDs to BV IDs identically to Go", () => {
    expect(avToBv(170001)).toBe("BV17x411w7KC");
    expect(avToBv(455017605)).toBe("BV1Q541167Qg");
    expect(avToBv(2)).toBe("BV1xx411c7mD");
  });
});
