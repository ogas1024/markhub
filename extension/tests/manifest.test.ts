import { describe, expect, it } from "vitest";
import {
  buildManifest,
  buildUpdateManifest,
  CONTENT_SCRIPT_MATCHES,
  GECKO_ADDON_ID,
  GECKO_STRICT_MIN_VERSION,
  GECKO_UPDATE_URL,
  normalizeExtensionVersion,
  // @ts-expect-error -- plain ESM build helper
} from "../scripts/manifest.mjs";

interface ManifestShape {
  manifest_version: number;
  version: string;
  permissions: string[];
  host_permissions: string[];
  optional_host_permissions: string[];
  background: { scripts?: string[]; service_worker?: string };
  browser_specific_settings?: {
    gecko?: { id?: string; strict_min_version?: string; update_url?: string };
  };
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

  it("targets Zen / Firefox MV3 with gecko ID, update_url, and background scripts, and Chrome with service_worker", () => {
    const ff = buildManifest("firefox", "v0.5.0") as ManifestShape;
    expect(ff.version).toBe("0.5.0");
    expect(ff.browser_specific_settings?.gecko?.id).toBe(GECKO_ADDON_ID);
    expect(ff.browser_specific_settings?.gecko?.strict_min_version).toBe(GECKO_STRICT_MIN_VERSION);
    expect(ff.browser_specific_settings?.gecko?.update_url).toBe(GECKO_UPDATE_URL);
    expect(ff.background.scripts).toEqual(["background.js"]);
    expect(ff.content_scripts[0]?.matches).toEqual(CONTENT_SCRIPT_MATCHES);

    const ch = buildManifest("chrome", "v0.5.0") as ManifestShape;
    expect(ch.version).toBe("0.5.0");
    expect(ch.browser_specific_settings).toBeUndefined();
    expect(ch.background.service_worker).toBe("background.js");
  });

  it("normalizes release semver tags into valid Firefox manifest versions", () => {
    expect(normalizeExtensionVersion("v0.5.0")).toBe("0.5.0");
    expect(normalizeExtensionVersion("V1.2.3")).toBe("1.2.3");
    expect(normalizeExtensionVersion(" 0.12.34.5 ")).toBe("0.12.34.5");
    expect(() => normalizeExtensionVersion("")).toThrow(/Invalid extension version/);
    expect(() => normalizeExtensionVersion("v0.5.0-rc.1")).toThrow(/Invalid extension version/);
    expect(() => normalizeExtensionVersion("latest")).toThrow(/Invalid extension version/);
  });

  it("builds a valid Gecko updates.json manifest for self-hosted auto-update", () => {
    const updateLink =
      "https://github.com/ogas1024/markhub/releases/download/v0.5.0/markhub_v0.5.0_firefox.xpi";
    const updateHash = "sha256:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef";

    const manifest = buildUpdateManifest({
      version: "v0.5.0",
      updateLink,
      updateHash,
    });

    expect(manifest).toEqual({
      addons: {
        [GECKO_ADDON_ID]: {
          updates: [
            {
              version: "0.5.0",
              update_link: updateLink,
              update_hash: updateHash,
              applications: {
                gecko: {
                  strict_min_version: GECKO_STRICT_MIN_VERSION,
                },
              },
            },
          ],
        },
      },
    });

    expect(() =>
      buildUpdateManifest({
        version: "0.5.0",
        updateLink: "http://example.com/markhub.xpi",
      }),
    ).toThrow(/https:\/\//);
  });
});
