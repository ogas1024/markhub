import { afterEach, describe, expect, it, vi } from "vitest";
import {
  computeScaledDimensions,
  dataUrlToBytes,
  downscaleImageDataUrl,
} from "../src/shared/thumbnailCapture";

const TINY_JPEG_DATA_URL = "data:image/jpeg;base64,/9j/4AAQSkZJRgABAQEASABIAAD/2wBDAP//////////////////////////////////////////////////////////////////////////////////////wgALCAABAAEBAREA/8QAFBABAAAAAAAAAAAAAAAAAAAAAP/aAAgBAQABPxA=";

describe("thumbnailCapture client-side downscale helpers (#64)", () => {
  afterEach(() => {
    vi.unstubAllGlobals();
  });

  it("scales large dimensions proportionally without upscaling smaller images", () => {
    expect(computeScaledDimensions(1920, 1080, 640, 640)).toEqual({ width: 640, height: 360 });
    expect(computeScaledDimensions(900, 1800, 640, 640)).toEqual({ width: 320, height: 640 });
    expect(computeScaledDimensions(400, 300, 640, 640)).toEqual({ width: 400, height: 300 });
  });

  it("decodes valid base64 image data URLs and rejects invalid payloads", () => {
    const decoded = dataUrlToBytes(TINY_JPEG_DATA_URL);
    expect(decoded.contentType).toBe("image/jpeg");
    expect(decoded.bytes[0]).toBe(0xff);
    expect(decoded.bytes[1]).toBe(0xd8);

    expect(() => dataUrlToBytes("https://example.com/a.jpg")).toThrow();
    expect(() => dataUrlToBytes("data:text/html;base64,PGh0bWw+")).toThrow();
  });

  it("downscales via OffscreenCanvas + createImageBitmap when available", async () => {
    const closeSpy = vi.fn();
    const drawImageSpy = vi.fn();
    const encodedPayload = new Uint8Array([1, 2, 3, 4]);
    const convertToBlobSpy = vi.fn(async () => ({
      size: encodedPayload.byteLength,
      type: "image/webp",
      arrayBuffer: async () => encodedPayload.buffer,
    }));

    vi.stubGlobal(
      "createImageBitmap",
      vi.fn(async () => ({ width: 1280, height: 720, close: closeSpy })),
    );

    class FakeOffscreenCanvas {
      width: number;
      height: number;
      constructor(width: number, height: number) {
        this.width = width;
        this.height = height;
      }
      getContext() {
        return { drawImage: drawImageSpy };
      }
      convertToBlob = convertToBlobSpy;
    }
    vi.stubGlobal("OffscreenCanvas", FakeOffscreenCanvas);

    const out = await downscaleImageDataUrl(TINY_JPEG_DATA_URL, {
      maxWidth: 640,
      maxHeight: 640,
      quality: 0.8,
    });

    expect(drawImageSpy).toHaveBeenCalledWith(expect.anything(), 0, 0, 640, 360);
    expect(convertToBlobSpy).toHaveBeenCalledWith({ type: "image/webp", quality: 0.8 });
    expect(closeSpy).toHaveBeenCalledTimes(1);
    expect(out.contentType).toBe("image/webp");
    expect(Array.from(out.bytes)).toEqual([1, 2, 3, 4]);
  });

  it("gracefully falls back to raw capture bytes when canvas APIs are unavailable", async () => {
    vi.stubGlobal("createImageBitmap", undefined);
    vi.stubGlobal("OffscreenCanvas", undefined);
    vi.stubGlobal("Image", undefined);

    const out = await downscaleImageDataUrl(TINY_JPEG_DATA_URL);
    expect(out.contentType).toBe("image/jpeg");
    expect(out.bytes.byteLength).toBeGreaterThan(0);
    expect(out.bytes[0]).toBe(0xff);
    expect(out.bytes[1]).toBe(0xd8);
  });
});
