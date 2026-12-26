"use client";

import { useEffect, useState } from "react";
import { api, has, type SessionUser } from "@/lib/api";
import { useActorName } from "@/lib/use-actor-name";
import { displayDate, type FoundationDocument } from "./model";

type AuditEvent = {
  id: string;
  at: string;
  action: string;
  actorId: string | null;
  actorEmail: string | null;
  reason: string | null;
};

type ActivityEntry = { key: string; title: string; at: string; actor?: string | null; reason?: string | null };

const actions: Record<string, string> = {
  doc_create: "Draft dibuat",
  doc_update: "Draft diubah",
  doc_submit: "Diajukan untuk persetujuan",
  doc_approve: "Disetujui",
  doc_reject: "Ditolak",
  doc_post: "Diposting",
  doc_cancel: "Dibatalkan",
  doc_amend: "Draft revisi dibuat",
};

export function DocumentActivity({ doc, user }: { doc: FoundationDocument; user: SessionUser }) {
  const canReadAudit = has(user, "audit_log:view");
  const actorName = useActorName();
  const [limit, setLimit] = useState(20);
  const [attempt, setAttempt] = useState(0);
  const [response, setResponse] = useState<{ key: string; events: AuditEvent[]; total: number; error?: string }>();
  const key = `${doc.id}:${doc.version}:${limit}:${attempt}`;

  useEffect(() => {
    if (!canReadAudit) return;
    const controller = new AbortController();
    const filter = new URLSearchParams({
      entity: "doc_record", entityId: doc.id, branchId: doc.branchId, limit: String(limit),
    });
    api<{ data: AuditEvent[]; total: number }>(`/audit?${filter}`, { signal: controller.signal })
      .then(({ data, total }) => {
        if (!controller.signal.aborted) setResponse({ key, events: data ?? [], total });
      })
      .catch((error: Error) => {
        if (!controller.signal.aborted) setResponse({ key, events: [], total: 0, error: error.message });
      });
    return () => controller.abort();
  }, [canReadAudit, doc.id, doc.branchId, key, limit]);

  function nameFor(id?: string | null) {
    return id ? actorName(id) : undefined;
  }

  const audit = canReadAudit && response?.key === key ? response : undefined;
  const fallback: ActivityEntry[] = [];
  if (doc.cancelledAt) fallback.push({ key: "cancel", title: "Dibatalkan", at: doc.cancelledAt, actor: nameFor(doc.cancelledBy), reason: doc.cancelReason });
  if (doc.postedAt) fallback.push({ key: "post", title: "Diposting", at: doc.postedAt, actor: nameFor(doc.postedBy) });
  if (doc.approvedAt) fallback.push({ key: "approve", title: "Disetujui", at: doc.approvedAt, actor: nameFor(doc.approvedBy) });
  if (doc.updatedAt && doc.version > 1 && !fallback.some(({ at }) => at === doc.updatedAt)) {
    fallback.unshift({ key: "update", title: doc.status === "pending_approval" ? "Diajukan untuk persetujuan" : "Dokumen diperbarui", at: doc.updatedAt });
  }
  if (doc.createdAt) fallback.push({ key: "create", title: doc.amendedFromId ? "Draft revisi dibuat" : "Draft dibuat", at: doc.createdAt, actor: nameFor(doc.createdBy) });
  const entries = audit?.events.length ? audit.events.map((event) => ({
    key: event.id, title: actions[event.action] ?? "Dokumen diperbarui", at: event.at,
    actor: event.actorId || event.actorEmail ? actorName(event.actorId, event.actorEmail) : undefined, reason: event.reason,
  })) : fallback;
  const moreAvailable = !!audit && audit.total > audit.events.length;

  return <section className="document-section" aria-labelledby="aktivitas-dokumen">
    <h2 id="aktivitas-dokumen">Aktivitas</h2>
    {canReadAudit && !audit && <p className="muted" role="status">Memuat riwayat audit…</p>}
    {audit?.error && <div className="document-activity-error">
      <p role="alert">{audit.error}</p>
      <button className="button" onClick={() => setAttempt((value) => value + 1)}>Muat ulang riwayat</button>
    </div>}
    {entries.length ? <ol className="document-timeline">{entries.map(({ key, title, at, actor, reason }) => <li key={key}>
      <strong>{title}</strong>
      <p className="muted">{actor && <>{actor} · </>}<time dateTime={at}>{displayDate(at, true)}</time></p>
      {reason && <p>{reason}</p>}
    </li>)}</ol> : !canReadAudit || audit ? <p className="muted">Belum ada aktivitas.</p> : null}
    {moreAvailable && limit < 200 && <button className="button" onClick={() => setLimit((value) => Math.min(value + 20, 200))}>Tampilkan aktivitas terdahulu</button>}
    {moreAvailable && limit === 200 && <p><a className="document-link" href={`/pengaturan/audit?entity=doc_record&entityId=${encodeURIComponent(doc.id)}&branchId=${encodeURIComponent(doc.branchId)}`}>Lihat riwayat lengkap di Audit</a></p>}
  </section>;
}
