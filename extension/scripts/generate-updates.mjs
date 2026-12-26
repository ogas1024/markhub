import crypto from "node:crypto";
import fs from "node:fs";
import path from "node:path";
import { buildUpdateManifest, GECKO_ADDON_ID } from "./manifest.mjs";

function readFlag(name) {
  const prefix = `--${name}=`;
  const arg = process.argv.find((a) => a.startsWith(prefix));
  return arg ? arg.slice(prefix.length).trim() : "";
}

const version = readFlag("version");
const updateLink = readFlag("link");
const xpiPath = readFlag("xpi");
const outPath = readFlag("out");

if (!version) {
  throw new Error("Missing required flag --version=<semver>");
}
if (!updateLink) {
  throw new Error("Missing required flag --link=<https://.../extension.xpi>");
}
if (!outPath) {
  throw new Error("Missing required flag --out=<path/to/updates.json>");
}

let updateHash;
if (xpiPath) {
  const resolvedXpi = path.resolve(process.cwd(), xpiPath);
  const hash = crypto.createHash("sha256").update(fs.readFileSync(resolvedXpi)).digest("hex");
  updateHash = `sha256:${hash}`;
}

const manifest = buildUpdateManifest({
  version,
  updateLink,
  updateHash,
});

const resolvedOut = path.resolve(process.cwd(), outPath);
fs.mkdirSync(path.dirname(resolvedOut), { recursive: true });
fs.writeFileSync(resolvedOut, `${JSON.stringify(manifest, null, 2)}\n`, "utf8");

console.log(
  `[markhub-extension] Generated update manifest (${manifest.addons[GECKO_ADDON_ID].updates[0].version}) -> ${resolvedOut}`,
);
