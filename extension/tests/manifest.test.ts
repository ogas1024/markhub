import { describe, expect, it } from "vitest";
// @ts-expect-error -- plain ESM build helper
import { buildManifest, CONTENT_SCRIPT_MATCHES } from "../scripts/manifest.mjs";

interface ManifestShape {
  manifest_version: number;
  permissions: string[];
  host_permissions: string[];
  optional_host_permissions: string[];
  background: { scripts?: string[]; service_worker?: string };
  browser_specific_settings?: { gecko?: { id?: string; strict_min_version?: string } };
  content_scripts: Array<{ matches: string[]; js: string[] }>;
}

describe("WebExtension manifest security & cross-browser invariants (A11)", () => {
  it("never requests cookies permission or newtab hijacking (D23 & A11)", () => {
    for (const target of ["firefox", "chrome"] as const) {
      const m = buildManifest(target, "0.1.0") as ManifestShape & Record<string, unknown>;
      expect(m.manifest_version).toBe(3);
      expect(m.permissions).toContain("activeTab");
      expect(m.permissions).not.toContain("cookies");
      expect(m.permissions).not.toContain("history");
      expect(m.chrome_url_overrides).toBeUndefined();
      expect(m.host_permissions).toEqual(["https://api.bilibili.com/*"]);
      expect(m.optional_host_permissions).toEqual(["https://*/*", "http://*/*"]);
    }
  });

  it("targets Zen / Firefox MV3 with gecko ID and background scripts, and Chrome with service_worker", () => {
    const ff = buildManifest("firefox", "0.1.0") as ManifestShape;
    expect(ff.browser_specific_settings?.gecko?.id).toBe("markhub@ogas1024.github.io");
    expect(ff.background.scripts).toEqual(["background.js"]);
    expect(ff.content_scripts[0]?.matches).toEqual(CONTENT_SCRIPT_MATCHES);

    const ch = buildManifest("chrome", "0.1.0") as ManifestShape;
    expect(ch.browser_specific_settings).toBeUndefined();
    expect(ch.background.service_worker).toBe("background.js");
  });
});
