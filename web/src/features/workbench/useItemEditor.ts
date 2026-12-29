import { useEffect, useRef, useState } from "react";
import { api, extractErrorDetail } from "../../api/client";
import type { SelectedTagChip } from "../../components/TagInput";
import type { ItemDTO } from "../../lib/types";

export interface ItemEditorHandle {
  leave: (proceed: () => void) => Promise<boolean>;
}

interface Draft {
  title: string;
  note: string;
  folderId: string;
  selectedTags: SelectedTagChip[];
  url: string;
}

function tagChips(item: ItemDTO): SelectedTagChip[] {
  return (item.tags ?? []).map(({ id, name, status, aliases }) => ({
    id, name, status, aliases: aliases ?? [],
  }));
}

function edits(draft: Draft, saved: Draft) {
  const { title, note, folderId, selectedTags } = draft;
  return {
    ...(title.trim() !== saved.title && title.trim() ? { title: title.trim() } : {}),
    ...(note !== saved.note ? { note } : {}),
    ...(folderId !== saved.folderId ? { folder_id: folderId || null } : {}),
    ...(selectedTags !== saved.selectedTags ? {
      tag_ids: selectedTags.flatMap((tag) => tag.id ? [tag.id] : []),
      tag_names: selectedTags.filter((tag) => !tag.id).map((tag) => tag.name),
    } : {}),
  };
}

function validateUrl(url: string) {
  if (!url) return "链接 URL 不能为空";
  try {
    const parsed = new URL(url);
    if (parsed.protocol !== "http:" && parsed.protocol !== "https:") {
      return "链接必须以 http:// 或 https:// 开头";
    }
  } catch {
    return "请输入有效的 http:// 或 https:// 链接";
  }
  return "";
}

// The drawer is keyed by item.id. Each instance owns one draft and one PATCH at a time.
export function useItemEditor(item: ItemDTO, onSaved: (updated: ItemDTO) => void) {
  const [draft, setDraft] = useState<Draft>(() => ({
    title: item.title,
    note: item.note,
    folderId: item.folder_id ?? "",
    selectedTags: tagChips(item),
    url: item.url,
  }));
  const current = useRef(draft);
  const saved = useRef(draft);
  const transition = useRef(0);
  const timer = useRef<number | undefined>(undefined);
  const inFlight = useRef<Promise<boolean> | null>(null);
  const probe = useRef<Promise<void> | null>(null);
  const [saving, setSaving] = useState(false);
  const [error, setError] = useState("");
  const [urlError, setUrlError] = useState("");
  const [status, setStatus] = useState("");
  const [baseline, setBaseline] = useState(draft);
  const urlDirty = draft.url.trim() !== baseline.url;
  const dirty = Object.keys(edits(draft, baseline)).length > 0;

  function show(next: Draft) {
    current.current = next;
    setDraft(next);
    setError("");
  }

  async function send(snapshot: Draft, url?: string) {
    const body = url ? { url } : edits(snapshot, saved.current);
    if (!Object.keys(body).length) return true;
    setSaving(true);
    try {
      const { data, error } = await api.PATCH("/api/v1/items/{id}", {
        params: { path: { id: item.id } },
        body,
      });
      if (error || !data) throw error ?? new Error("保存失败");

      // Never replace edits made while the request was in flight. A URL commit
      // acknowledges only the URL, and an auto-save cannot acknowledge a URL.
      const latest = { ...current.current };
      if (url) {
        saved.current = { ...saved.current, url: data.url };
        if (latest.url === snapshot.url) latest.url = data.url;
      } else {
        const tags = "tag_ids" in body ? tagChips(data) : snapshot.selectedTags;
        saved.current = {
          ...snapshot,
          title: snapshot.title.trim() || saved.current.title,
          selectedTags: tags,
          url: saved.current.url,
        };
        if (latest.selectedTags === snapshot.selectedTags) latest.selectedTags = tags;
      }
      setBaseline(saved.current);
      show(latest);
      setStatus(url ? "已保存更改" : "已自动保存");
      onSaved(data);
      return true;
    } catch (err) {
      const detail = extractErrorDetail(err, "保存失败");
      if (url) {
        if (current.current.url === snapshot.url) setUrlError(detail);
      } else {
        setError(detail);
      }
      return false;
    } finally {
      setSaving(false);
    }
  }

  // Waiters re-read the latest draft after each write, coalescing rapid edits.
  async function flush(explicit = false) {
    window.clearTimeout(timer.current);
    const url = explicit ? current.current.url : undefined;
    while (inFlight.current) {
      if (!(await inFlight.current) && !explicit) return false;
    }
    const write = async () => {
      if (!(await send(current.current))) return false;
      if (url !== undefined && url === current.current.url && url.trim() !== saved.current.url) {
        const message = validateUrl(url.trim());
        setUrlError(message);
        // A rejected URL must not block queued edits to other fields.
        if (!message) await send(current.current, url.trim());
      }
      return true;
    };
    inFlight.current = write().finally(() => { inFlight.current = null; });
    return inFlight.current;
  }

  function edit(change: Partial<Draft>) {
    show({ ...current.current, ...change });
    setStatus("");
    if ("url" in change) {
      setUrlError("");
      return;
    }
    window.clearTimeout(timer.current);
    if ("title" in change || "note" in change) {
      timer.current = window.setTimeout(() => void flush(), 700);
    } else {
      void flush();
    }
  }

  function refreshTitle(fetchTitle: () => Promise<string | undefined>, onApplied: () => void) {
    const before = current.current;
    probe.current = fetchTitle().then((title) => {
      if (title && current.current.title === before.title && current.current.url === before.url) {
        edit({ title });
        onApplied();
      }
    }).finally(() => { probe.current = null; });
  }

  async function leave(proceed: () => void) {
    const request = ++transition.current;
    if (error && !inFlight.current && !probe.current) {
      if (!window.confirm("保存失败。放弃未保存的更改并离开？")) return false;
      proceed();
      return true;
    }
    while (probe.current || inFlight.current || Object.keys(edits(current.current, saved.current)).length) {
      if (probe.current) await probe.current;
      else if (!(await flush())) return false;
      if (request !== transition.current) return false;
    }
    if (current.current.url.trim() !== saved.current.url &&
      !window.confirm("链接 URL 尚未保存。放弃链接更改并离开？")) return false;
    proceed();
    return true;
  }

  useEffect(() => {
    const warn = (event: BeforeUnloadEvent) => {
      if (inFlight.current || probe.current || current.current.url.trim() !== saved.current.url ||
        Object.keys(edits(current.current, saved.current)).length) event.preventDefault();
    };
    window.addEventListener("beforeunload", warn);
    return () => {
      window.clearTimeout(timer.current);
      window.removeEventListener("beforeunload", warn);
    };
  }, []);

  return {
    draft, edit, flush, leave, refreshTitle, urlDirty, urlError, error,
    status: saving ? "保存中…" : urlDirty ? "链接未保存" : dirty ? "未保存" : status,
  };
}
