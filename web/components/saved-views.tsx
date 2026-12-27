"use client";

import { useEffect, useState } from "react";
import { Bookmark, Trash2 } from "lucide-react";
import { api, ApiError } from "@/lib/api";

export type SavedView = {
  id: string;
  entity: string;
  name: string;
  filters?: Record<string, unknown>;
  columns?: string[];
  sortBy?: string;
  sortDir?: "asc" | "desc";
  isShared?: boolean;
};

export function SavedViewsBar({
  entity,
  currentFilters,
  onApply, columns, sortBy, sortDir,
}: {
  entity: string;
  currentFilters: Record<string, unknown>;
  columns?: string[]; sortBy?: string; sortDir?: "asc" | "desc";
  onApply: (view: SavedView) => void;
}) {
  const [views, setViews] = useState<SavedView[]>([]);
  const [name, setName] = useState("");
  const [isShared, setIsShared] = useState(false);
  const [problem, setProblem] = useState("");

  async function load() {
    try {
      const r = await api<{ data: SavedView[] }>(`/saved-views?entity=${encodeURIComponent(entity)}`);
      setViews(r.data ?? []);
    } catch {
      setViews([]);
    }
  }

  useEffect(() => {
    void load();
  }, [entity]);

  async function save(e: React.FormEvent) {
    e.preventDefault();
    if (!name.trim()) return;
    setProblem("");
    try {
      await api("/saved-views", {
        method: "POST",
        body: JSON.stringify({ entity, name: name.trim(), filters: currentFilters, columns, sortBy: sortBy || undefined, sortDir: sortBy ? sortDir : undefined, isShared }),
      });
      setName("");
      setIsShared(false);
      await load();
    } catch (err) {
      setProblem(err instanceof ApiError ? err.message : "Gagal menyimpan tampilan.");
    }
  }

  async function remove(id: string) {
    try {
      await api(`/saved-views/${encodeURIComponent(id)}`, { method: "DELETE" });
      await load();
    } catch (err) {
      setProblem(err instanceof ApiError ? err.message : "Gagal menghapus tampilan.");
    }
  }

  return (
    <div style={{ display: "flex", flexWrap: "wrap", gap: 8, alignItems: "center", marginBottom: 12 }}>
      <Bookmark size={14} className="muted" />
      {views.map((v) => (
        <span key={v.id} className="inline-actions" style={{ gap: 2 }}>
          <button type="button" className="button" onClick={() => onApply(v)}>{v.name}</button>
          <button type="button" className="button icon-button" aria-label={`Hapus tampilan ${v.name}`} onClick={() => void remove(v.id)}>
            <Trash2 size={12} />
          </button>
        </span>
      ))}
      <form onSubmit={save} className="inline-actions" style={{ gap: 6 }}>
        <input value={name} onChange={(e) => setName(e.target.value)} placeholder="Simpan filter…" style={{ width: 140 }} />
        <label style={{ display: "flex", alignItems: "center", gap: 4, fontSize: 12 }}>
          <input type="checkbox" checked={isShared} onChange={(e) => setIsShared(e.target.checked)} /> Bagikan
        </label>
        <button type="submit" className="button" disabled={!name.trim()}>Simpan</button>
      </form>
      {problem && <span className="form-message">{problem}</span>}
    </div>
  );
}
