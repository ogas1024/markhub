import fs from "node:fs";
import path from "node:path";
import zlib from "node:zlib";
import { fileURLToPath } from "node:url";
import * as esbuild from "esbuild";
import { buildManifest, normalizeExtensionVersion } from "./manifest.mjs";

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const rootDir = path.resolve(__dirname, "..");
const distRoot = path.join(rootDir, "dist");
const pkg = JSON.parse(fs.readFileSync(path.join(rootDir, "package.json"), "utf8"));

const ICON_SIZES = [16, 32, 48, 96, 128];

function parseTargetArg() {
  const arg = process.argv.find((a) => a.startsWith("--target="));
  const raw = arg ? arg.slice("--target=".length).trim().toLowerCase() : "all";
  if (raw === "firefox" || raw === "chrome" || raw === "all") {
    return raw;
  }
  throw new Error(`Unsupported --target value: ${raw} (expected firefox | chrome | all)`);
}

function parseVersionArg() {
  const arg = process.argv.find((a) => a.startsWith("--version="));
  const raw = arg ? arg.slice("--version=".length) : process.env.MARKHUB_EXT_VERSION || pkg.version;
  return normalizeExtensionVersion(raw);
}

// ---------- Deterministic Pure-Node PNG Icon Generator ----------

const CRC_TABLE = (() => {
  const table = new Uint32Array(256);
  for (let i = 0; i < 256; i++) {
    let c = i;
    for (let k = 0; k < 8; k++) {
      c = (c & 1) !== 0 ? 0xedb88320 ^ (c >>> 1) : c >>> 1;
    }
    table[i] = c >>> 0;
  }
  return table;
})();

function crc32(buf) {
  let c = 0xffffffff;
  for (let i = 0; i < buf.length; i++) {
    c = CRC_TABLE[(c ^ buf[i]) & 0xff] ^ (c >>> 8);
  }
  return (c ^ 0xffffffff) >>> 0;
}

function pngChunk(type, data) {
  const typeBytes = Buffer.from(type, "ascii");
  const len = Buffer.alloc(4);
  len.writeUInt32BE(data.length, 0);
  const crcBuf = Buffer.alloc(4);
  crcBuf.writeUInt32BE(crc32(Buffer.concat([typeBytes, data])), 0);
  return Buffer.concat([len, typeBytes, data, crcBuf]);
}

function encodeRGBAtoPNG(width, height, rgba) {
  const stride = width * 4;
  const raw = Buffer.alloc((stride + 1) * height);
  for (let y = 0; y < height; y++) {
    raw[y * (stride + 1)] = 0; // filter type: None
    rgba.copy(raw, y * (stride + 1) + 1, y * stride, (y + 1) * stride);
  }
  const ihdr = Buffer.alloc(13);
  ihdr.writeUInt32BE(width, 0);
  ihdr.writeUInt32BE(height, 4);
  ihdr[8] = 8; // bit depth
  ihdr[9] = 6; // RGBA
  ihdr[10] = 0;
  ihdr[11] = 0;
  ihdr[12] = 0;

  const idat = zlib.deflateSync(raw, { level: 9 });
  const signature = Buffer.from([137, 80, 78, 71, 13, 10, 26, 10]);
  return Buffer.concat([
    signature,
    pngChunk("IHDR", ihdr),
    pngChunk("IDAT", idat),
    pngChunk("IEND", Buffer.alloc(0)),
  ]);
}

function renderMarkHubIcon(size, variant) {
  const rgba = Buffer.alloc(size * size * 4);
  const bg = variant === "saved" ? [5, 150, 105] : [39, 39, 42]; // emerald-600 vs zinc-800
  const border = variant === "saved" ? [16, 185, 129] : [82, 82, 91];
  const fg = [250, 250, 250];
  const accent = [167, 243, 208];

  const radius = size * 0.24;
  const pad = size * 0.06;

  // 4x4 supersampling for crisp edges at every toolbar size (16px..128px)
  const samples = 4;

  function samplePixel(nx, ny) {
    // Rounded-square SDF in pixel space
    const half = size / 2 - pad;
    const cx = nx - size / 2;
    const cy = ny - size / 2;
    const qx = Math.abs(cx) - (half - radius);
    const qy = Math.abs(cy) - (half - radius);
    const dist =
      Math.hypot(Math.max(qx, 0), Math.max(qy, 0)) + Math.min(Math.max(qx, qy), 0) - radius;

    if (dist > 0) {
      return [0, 0, 0, 0];
    }

    const u = nx / size;
    const v = ny / size;

    // Centered bookmark ribbon silhouette
    const inRibbonBox = u >= 0.29 && u <= 0.71 && v >= 0.21 && v <= 0.79;
    const notchY = 0.79 - (0.21 - Math.abs(u - 0.5)) * 0.78;
    const inRibbon = inRibbonBox && v <= notchY;

    if (inRibbon) {
      // Subtle check mark cut/accent inside saved icon
      if (variant === "saved") {
        // Checkmark segments in normalized coords: (0.39, 0.46) -> (0.47, 0.54) -> (0.62, 0.37)
        const d1 = distToSegment(u, v, 0.39, 0.46, 0.47, 0.54);
        const d2 = distToSegment(u, v, 0.47, 0.54, 0.62, 0.37);
        if (Math.min(d1, d2) < 0.042) {
          return [...bg, 255];
        }
      }
      return [...fg, 255];
    }

    // Subtle saved corner dot or border highlight
    if (dist > -Math.max(1, size * 0.05)) {
      return [...(variant === "saved" ? accent : border), 255];
    }
    return [...bg, 255];
  }

  for (let y = 0; y < size; y++) {
    for (let x = 0; x < size; x++) {
      let r = 0;
      let g = 0;
      let b = 0;
      let a = 0;
      for (let sy = 0; sy < samples; sy++) {
        for (let sx = 0; sx < samples; sx++) {
          const [sr, sg, sb, sa] = samplePixel(
            x + (sx + 0.5) / samples,
            y + (sy + 0.5) / samples,
          );
          r += sr * (sa / 255);
          g += sg * (sa / 255);
          b += sb * (sa / 255);
          a += sa;
        }
      }
      const total = samples * samples;
      const alpha = Math.round(a / total);
      const idx = (y * size + x) * 4;
      if (alpha > 0) {
        const weight = a / 255;
        rgba[idx] = Math.min(255, Math.round(r / weight));
        rgba[idx + 1] = Math.min(255, Math.round(g / weight));
        rgba[idx + 2] = Math.min(255, Math.round(b / weight));
        rgba[idx + 3] = alpha;
      }
    }
  }
  return encodeRGBAtoPNG(size, size, rgba);
}

function distToSegment(px, py, x1, y1, x2, y2) {
  const dx = x2 - x1;
  const dy = y2 - y1;
  const lenSq = dx * dx + dy * dy;
  const t = lenSq === 0 ? 0 : Math.max(0, Math.min(1, ((px - x1) * dx + (py - y1) * dy) / lenSq));
  return Math.hypot(px - (x1 + t * dx), py - (y1 + t * dy));
}

function writeIcons(outDir) {
  const iconDir = path.join(outDir, "icons");
  fs.mkdirSync(iconDir, { recursive: true });
  for (const size of ICON_SIZES) {
    fs.writeFileSync(path.join(iconDir, `default-${size}.png`), renderMarkHubIcon(size, "default"));
    fs.writeFileSync(path.join(iconDir, `saved-${size}.png`), renderMarkHubIcon(size, "saved"));
  }
}

function copyHtml(srcRel, outDir, outName) {
  const content = fs.readFileSync(path.join(rootDir, srcRel), "utf8");
  fs.writeFileSync(path.join(outDir, outName), content, "utf8");
}

async function buildTarget(target, version) {
  const outDir = path.join(distRoot, target);
  fs.rmSync(outDir, { recursive: true, force: true });
  fs.mkdirSync(outDir, { recursive: true });

  const common = {
    bundle: true,
    minify: true,
    sourcemap: false,
    target: ["firefox121", "chrome120"],
    define: {
      "process.env.NODE_ENV": '"production"',
      __MARKHUB_EXT_TARGET__: JSON.stringify(target),
      __MARKHUB_EXT_VERSION__: JSON.stringify(version),
    },
    logLevel: "silent",
  };

  await Promise.all([
    esbuild.build({
      ...common,
      entryPoints: [path.join(rootDir, "src/background/index.ts")],
      outfile: path.join(outDir, "background.js"),
      format: "iife",
    }),
    esbuild.build({
      ...common,
      entryPoints: [path.join(rootDir, "src/content/index.ts")],
      outfile: path.join(outDir, "content.js"),
      format: "iife",
    }),
    esbuild.build({
      ...common,
      entryPoints: [path.join(rootDir, "src/popup/main.tsx")],
      outfile: path.join(outDir, "popup.js"),
      format: "iife",
      jsx: "automatic",
    }),
    esbuild.build({
      ...common,
      entryPoints: [path.join(rootDir, "src/options/main.tsx")],
      outfile: path.join(outDir, "options.js"),
      format: "iife",
      jsx: "automatic",
    }),
  ]);

  copyHtml("src/popup/index.html", outDir, "popup.html");
  copyHtml("src/options/index.html", outDir, "options.html");
  writeIcons(outDir);

  const manifest = buildManifest(target, version);
  fs.writeFileSync(
    path.join(outDir, "manifest.json"),
    `${JSON.stringify(manifest, null, 2)}\n`,
    "utf8",
  );

  console.log(
    `[markhub-extension] Built ${target} target (v${version}) -> ${path.relative(rootDir, outDir)}`,
  );
}

const targetArg = parseTargetArg();
const version = parseVersionArg();
const targets = targetArg === "all" ? ["firefox", "chrome"] : [targetArg];
for (const t of targets) {
  await buildTarget(t, version);
}
