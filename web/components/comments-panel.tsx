"use client";

import { useEffect, useState } from "react";
import { MessageSquare, Send } from "lucide-react";
import { api, ApiError } from "@/lib/api";

import { displayTime, DocumentHistory } from "./document-context";

type CommentItem = {
  id: string;
  authorName?: string;
  actorName?: string;
  actorEmail?: string;
  body?: string;
  message?: string;
  action?: string;
  kind?: string;
  createdAt?: string;
  at?: string;
};

export function CommentsPanel({ entity, entityId, branchId, postedAt, updatedAt }: { entity: string; entityId: string; branchId?: string; postedAt?: string; updatedAt?: string }) {
  const [items, setItems] = useState<CommentItem[]>([]);
  const [body, setBody] = useState("");
  const [problem, setProblem] = useState("");
  const [sending, setSending] = useState(false);

  async function load(signal?: AbortSignal) {
    if (!entity || !entityId) return;
    try {
      const qs = new URLSearchParams({ entity, entityId });
      const r = await api<{ data: CommentItem[] }>(`/comments?${qs}`, { signal });
      if (signal?.aborted) return;
      setItems((r.data ?? []).filter((item) => item.kind === "comment"));
      setProblem("");
    } catch (e) {
      if (signal?.aborted) return;
      setProblem(e instanceof ApiError ? e.message : "Gagal memuat komentar.");
    }
  }

  useEffect(() => {
    const controller = new AbortController();
    void load(controller.signal);
    return () => controller.abort();
  }, [entity, entityId]);

  async function send(e: React.FormEvent) {
    e.preventDefault();
    if (!body.trim()) return;
    setSending(true);
    setProblem("");
    try {
      await api("/comments", {
        method: "POST",
        body: JSON.stringify({ entity, entityId, branchId: branchId || undefined, body: body.trim() }),
      });
      setBody("");
      await load();
    } catch (err) {
      setProblem(err instanceof ApiError ? err.message : "Gagal mengirim komentar.");
    } finally {
      setSending(false);
    }
  }

  return (
    <section style={{ marginTop: 24, borderTop: "1px solid var(--border)", paddingTop: 16 }}>
      <h3 style={{ display: "flex", alignItems: "center", gap: 6, marginBottom: 12 }}>
        <MessageSquare size={16} /> Komentar
      </h3>
      {problem && <p className="form-message" role="alert">{problem}</p>}
      <form onSubmit={send} className="inline-actions" style={{ marginBottom: 12 }}>
        <input value={body} onChange={(e) => setBody(e.target.value)} placeholder="Tulis komentar…" style={{ flex: 1, minWidth: 220 }} />
        <button type="submit" className="button primary" disabled={sending || !body.trim()}>
          <Send size={14} /> Kirim
        </button>
      </form>
      {items.length === 0 ? <p className="muted">Belum ada komentar.</p> : (
        <ul style={{ listStyle: "none", padding: 0, display: "grid", gap: 8 }}>
          {items.map((item, idx) => (
            <li key={item.id || idx} style={{ borderBottom: "1px solid var(--border)", paddingBottom: 8 }}>
              <div style={{ display: "flex", justifyContent: "space-between", fontSize: 12 }} className="muted">
                <strong>{item.authorName ?? item.actorName ?? item.actorEmail ?? "Pengguna"}</strong>
                <span>{displayTime(item.createdAt ?? item.at)}</span>
              </div>
              <p style={{ marginTop: 2 }}>{item.body ?? item.message ?? item.action ?? ""}</p>
            </li>
          ))}
        </ul>
      )}
      <DocumentHistory entity={entity} id={entityId} postedAt={postedAt} updatedAt={updatedAt} />
    </section>
  );
}
