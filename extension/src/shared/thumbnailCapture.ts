export const DEFAULT_THUMBNAIL_MAX_WIDTH = 640;
export const DEFAULT_THUMBNAIL_MAX_HEIGHT = 640;
export const DEFAULT_THUMBNAIL_QUALITY = 0.82;

export interface DownscaleOptions {
  maxWidth?: number;
  maxHeight?: number;
  quality?: number;
}

export interface CapturedThumbnailBytes {
  bytes: Uint8Array;
  contentType: string;
}

export type ThumbnailDownscaler = (
  dataUrl: string,
  options?: DownscaleOptions,
) => Promise<CapturedThumbnailBytes>;

/**
 * Computes proportional target dimensions bounded by maxWidth x maxHeight without upscaling.
 */
export function computeScaledDimensions(
  width: number,
  height: number,
  maxWidth = DEFAULT_THUMBNAIL_MAX_WIDTH,
  maxHeight = DEFAULT_THUMBNAIL_MAX_HEIGHT,
): { width: number; height: number } {
  const safeW = Math.max(1, Math.round(width));
  const safeH = Math.max(1, Math.round(height));
  if (safeW <= maxWidth && safeH <= maxHeight) {
    return { width: safeW, height: safeH };
  }
  const scale = Math.min(maxWidth / safeW, maxHeight / safeH);
  return {
    width: Math.max(1, Math.round(safeW * scale)),
    height: Math.max(1, Math.round(safeH * scale)),
  };
}

/**
 * Decodes a base64 image data URL (`data:image/...;base64,...`) into raw bytes.
 */
export function dataUrlToBytes(dataUrl: string): CapturedThumbnailBytes {
  const match = /^data:(image\/[a-zA-Z0-9.+-]+);base64,([A-Za-z0-9+/=\s]+)$/.exec(dataUrl.trim());
  if (!match) {
    throw new Error("无效的页面截图数据格式");
  }
  const contentType = match[1]!;
  const base64 = match[2]!.replace(/\s+/g, "");
  const binary = atob(base64);
  const bytes = new Uint8Array(binary.length);
  for (let i = 0; i < binary.length; i++) {
    bytes[i] = binary.charCodeAt(i);
  }
  if (bytes.byteLength === 0) {
    throw new Error("页面截图为空");
  }
  return { bytes, contentType };
}

/**
 * Downscales a captured viewport data URL client-side to a compact WebP/JPEG payload before upload.
 * Uses OffscreenCanvas + createImageBitmap in MV3 background scripts / service workers, falls back
 * to HTMLCanvasElement when DOM is present, and safely degrades to the raw JPEG bytes if canvas
 * APIs are unavailable.
 */
export async function downscaleImageDataUrl(
  dataUrl: string,
  options: DownscaleOptions = {},
): Promise<CapturedThumbnailBytes> {
  const maxWidth = options.maxWidth ?? DEFAULT_THUMBNAIL_MAX_WIDTH;
  const maxHeight = options.maxHeight ?? DEFAULT_THUMBNAIL_MAX_HEIGHT;
  const quality = options.quality ?? DEFAULT_THUMBNAIL_QUALITY;
  const raw = dataUrlToBytes(dataUrl);

  // Path 1: Modern Firefox/Zen MV3 & Chrome MV3 Service Worker (OffscreenCanvas + createImageBitmap)
  if (
    typeof globalThis.createImageBitmap === "function" &&
    typeof globalThis.OffscreenCanvas === "function"
  ) {
    try {
      const sourceBytes = new Uint8Array(raw.bytes.byteLength);
      sourceBytes.set(raw.bytes);
      const sourceBlob = new Blob([sourceBytes], { type: raw.contentType });
      const bitmap = await globalThis.createImageBitmap(sourceBlob);
      try {
        const target = computeScaledDimensions(bitmap.width, bitmap.height, maxWidth, maxHeight);
        const canvas = new globalThis.OffscreenCanvas(target.width, target.height);
        const ctx = canvas.getContext("2d");
        if (ctx) {
          ctx.drawImage(bitmap, 0, 0, target.width, target.height);
          const encoded = await encodeOffscreenCanvas(canvas, quality);
          if (encoded && encoded.bytes.byteLength > 0) {
            return encoded;
          }
        }
      } finally {
        if (typeof bitmap.close === "function") {
          bitmap.close();
        }
      }
    } catch {
      // Fall through to HTMLCanvasElement or raw JPEG fallback.
    }
  }

  // Path 2: DOM HTMLCanvasElement fallback (e.g. Firefox background page without OffscreenCanvas)
  if (typeof document !== "undefined" && typeof Image !== "undefined") {
    try {
      const encoded = await downscaleWithHtmlCanvas(dataUrl, maxWidth, maxHeight, quality);
      if (encoded && encoded.bytes.byteLength > 0) {
        return encoded;
      }
    } catch {
      // Fall through to raw capture bytes.
    }
  }

  // Path 3: Raw captureVisibleTab JPEG bytes (already compactly JPEG-encoded by the browser)
  return raw;
}

async function encodeOffscreenCanvas(
  canvas: OffscreenCanvas,
  quality: number,
): Promise<CapturedThumbnailBytes | null> {
  for (const type of ["image/webp", "image/jpeg"] as const) {
    try {
      const blob = await canvas.convertToBlob({ type, quality });
      if (blob && blob.size > 0) {
        const buf =
          typeof blob.arrayBuffer === "function"
            ? await blob.arrayBuffer()
            : await new Response(blob).arrayBuffer();
        return {
          bytes: new Uint8Array(buf),
          contentType: blob.type || type,
        };
      }
    } catch {
      // Try next format.
    }
  }
  return null;
}

async function downscaleWithHtmlCanvas(
  dataUrl: string,
  maxWidth: number,
  maxHeight: number,
  quality: number,
): Promise<CapturedThumbnailBytes | null> {
  const img = await new Promise<HTMLImageElement>((resolve, reject) => {
    const el = new Image();
    const timer = setTimeout(() => reject(new Error("image load timeout")), 2000);
    el.onload = () => {
      clearTimeout(timer);
      resolve(el);
    };
    el.onerror = () => {
      clearTimeout(timer);
      reject(new Error("image load failed"));
    };
    el.src = dataUrl;
  });

  const width = img.naturalWidth || img.width;
  const height = img.naturalHeight || img.height;
  if (!width || !height) return null;

  const target = computeScaledDimensions(width, height, maxWidth, maxHeight);
  const canvas = document.createElement("canvas");
  canvas.width = target.width;
  canvas.height = target.height;
  const ctx = canvas.getContext("2d");
  if (!ctx) return null;
  ctx.drawImage(img, 0, 0, target.width, target.height);

  const encodedDataUrl = canvas.toDataURL("image/jpeg", quality);
  if (!encodedDataUrl || !encodedDataUrl.startsWith("data:image/")) {
    return null;
  }
  return dataUrlToBytes(encodedDataUrl);
}
