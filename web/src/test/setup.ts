import "@testing-library/jest-dom/vitest";

// Node 26 exposes an unbacked global localStorage proxy unless --localstorage-file is passed;
// provide a deterministic in-memory Storage in jsdom when the native methods are unavailable.
if (typeof window !== "undefined" && typeof window.localStorage?.getItem !== "function") {
  const backing = new Map<string, string>();
  const memoryStorage: Storage = {
    get length() {
      return backing.size;
    },
    clear() {
      backing.clear();
    },
    getItem(key: string) {
      return backing.has(key) ? (backing.get(key) ?? null) : null;
    },
    key(index: number) {
      return Array.from(backing.keys())[index] ?? null;
    },
    removeItem(key: string) {
      backing.delete(key);
    },
    setItem(key: string, value: string) {
      backing.set(String(key), String(value));
    },
  };
  Object.defineProperty(window, "localStorage", {
    value: memoryStorage,
    configurable: true,
    writable: true,
  });
}
