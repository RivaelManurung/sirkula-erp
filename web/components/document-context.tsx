"use client";

import Link from "next/link";
import { useEffect, useRef, useState } from "react";
import { documentStatuses } from "@/lib/screen-fields";
import { displayDateValue, showDate } from "@/lib/business-date";
import { auditActionLabel } from "@/lib/audit-actions";
import { api, apiAll, has } from "@/lib/api";
import { docTypeLabels } from "@/features/workflow/labels";
import { formatDecimal, formatQty } from "@/lib/decimal";
import { documentHref, documentWritePermissions } from "@/lib/document-links";
import type { DetailIdentity } from "./detail-layout";
import { DocumentForm } from "./document-form";
import { useSession } from "./session";
import { SignaturePanel } from "./signature-panel";

type Tag = { id: string; name: string };
type Attachment = { id: string; fileName: string };
type Assignment = { id: string; assigneeName?: string; assigneeId?: string; dueDate?: string; status: string };
type History = { id: string; action: string; at: string; actorName?: string; actorEmail?: string; reason?: string; changes?: { field: string; from: unknown; to: unknown }[] };
type Related = { groups: { entity: string; label: string; count: number; items: { id: string; number?: string; date?: string }[] }[] };
type Result<T> = { path: string; data?: T; error?: string };

function useDocumentData<T>(path: string, revision: string | number = 0) {
  const [result, setResult] = useState<Result<T>>();
  useEffect(() => {
    const controller = new AbortController();
    api<{ data: T }>(path, { signal: controller.signal })
      .then(({ data }) => { if (!controller.signal.aborted) setResult({ path, data }); })
      .catch((error: Error) => { if (!controller.signal.aborted) setResult({ path, error: error.message }); });
    return () => controller.abort();
  }, [path, revision]);
  return result?.path === path ? result : undefined;
}

export function displayTime(value?: string) {
  if (!value) return "";
  return showDate(value, true);
}

export function RelatedDocuments({ identity }: { identity: DetailIdentity }) {
  const query = new URLSearchParams({ entity: identity.entity, entityId: identity.id });
  const result = useDocumentData<Related>(`/related-documents?${query}`);
  return <section className="detail-context">
    <h2>Dokumen terkait</h2>
    {!result ? <p className="muted">Memuat dokumen terkait…</p> : result.error ? <p role="alert">{result.error}</p>
      : !result.data?.groups?.some((group) => group.count > 0) ? <p className="muted">Belum ada dokumen terkait.</p>
      : result.data.groups.filter((group) => group.count > 0).map((group) => <details key={group.entity} open className="detail-section">
        <summary>{group.label} <span className="filter-count">{group.count}</span></summary>
        <ul>{(group.items ?? []).map((item) => {
          const href = documentHref(group.entity, item.id) ?? (identity.entity === "item" && group.entity === "stock_ledger"
            ? `/inventory/stock-card?itemId=${encodeURIComponent(identity.id)}` : identity.entity === "item" && group.entity === "stock_balance"
              ? `/inventory/stock?itemId=${encodeURIComponent(identity.id)}` : undefined);
          const stock = group.entity === "stock_ledger" && /^([a-z_]+) (-?\d+(?:\.\d+)?)$/i.exec(item.number ?? "");
          const source = stock && stock[1].toLowerCase();
          const label = stock && source ? `${docTypeLabels[source] || group.label} · ${formatQty(stock[2])}` : item.number || group.label;
          return <li key={item.id}>{href ? <Link href={href}>{label}</Link> : label}{item.date && <span className="muted"> · {showDate(item.date)}</span>}</li>;
        })}</ul>
      </details>)}
  </section>;
}

const fieldLabels: Record<string, string> = {
  name: "Nama", code: "Kode", sku: "SKU", status: "Status", active: "Aktif", email: "Email", phone: "Telepon",
  docdate: "Tanggal dokumen", duedate: "Jatuh tempo", grandtotal: "Total", qty: "Jumlah", notes: "Catatan",
  number: "Nomor", docnumber: "Nomor dokumen", description: "Keterangan", unitprice: "Harga satuan",
};
function safeChanges(changes: History["changes"]) {
  return (changes ?? []).flatMap(({ field, from, to }) => {
    const label = fieldLabels[field.toLowerCase().replaceAll("_", "")];
    if (!label || [from, to].some((value) => value != null && typeof value === "object")) return [];
    const key = field.toLowerCase().replaceAll("_", "");
    const text = (value: unknown) => {
      if (value == null || value === "") return "";
      if (typeof value === "boolean") return value ? "Ya" : "Tidak";
      if (key === "status") return documentStatuses[String(value) as keyof typeof documentStatuses] ?? "";
      if (key === "qty") return formatQty(String(value));
      if (key === "grandtotal" || key === "unitprice") return formatDecimal(String(value));
      return displayDateValue(String(value));
    };
    return [{ field, label, from: text(from), to: text(to) }];
  });
}

function initials(name: string) {
  return name.replace(/\(.*?\)/g, "").trim().split(/\s+/).slice(0, 2).map((part) => part[0]?.toUpperCase() ?? "").join("");
}

function Stamp({ label, at, name }: { label: string; at: string; name?: string }) {
  return <div className="stamp">
    <span className="avatar" aria-hidden="true">{name ? initials(name) : "·"}</span>
    <p><span>{label}{name ? <> oleh <strong>{name}</strong></> : null}</span><time className="muted">{displayTime(at)}</time></p>
  </div>;
}

function useHistory(entity: string, id: string) {
  return useDocumentData<History[]>(`/history/${encodeURIComponent(entity)}/${encodeURIComponent(id)}`);
}

export function DocumentHistory({ entity, id, postedAt, updatedAt }: { entity: string; id: string; postedAt?: string; updatedAt?: string }) {
  const result = useDocumentData<History[]>(`/history/${encodeURIComponent(entity)}/${encodeURIComponent(id)}`, updatedAt);
  const entries = result?.data ?? [];
  const addPosting = !!postedAt && !!result && !result.error && !entries.some((entry) => /(^|[_.])post$/.test(entry.action));
  const posting: History | undefined = addPosting ? { id: "posting", at: postedAt!, action: "doc_post" } : undefined;
  const timeline = posting ? [...entries, posting].sort((a, b) => Date.parse(b.at) - Date.parse(a.at)) : entries;
  return <section className="detail-context">
    <h2>Riwayat</h2>
    {!result ? <p className="muted">Memuat riwayat…</p> : result.error ? <p role="alert">{result.error}</p>
      : !timeline.length ? <p className="muted">Belum ada riwayat.</p>
      : <ol className="timeline">{timeline.map((entry) => {
        const changes = safeChanges(entry.changes).filter((change) => change.from || change.to);
        const actor = entry.id === "posting" ? "" : entry.actorName || entry.actorEmail || "Sistem";
        return <li key={entry.id} data-action={/cancel|void|reverse|delete|reject/.test(entry.action) ? "danger" : /post|approve|submit/.test(entry.action) ? "done" : undefined}>
          <header><strong>{auditActionLabel(entry.action)}</strong>{actor && <span>{actor}</span>}<time>{displayTime(entry.at)}</time></header>
          {entry.reason && <p className="timeline-reason">{entry.reason.replace(/\bdraft\b/g, "draf")}</p>}
          {changes.length > 0 && <dl>{changes.map((change) => <div key={change.field}>
            <dt>{change.label}</dt>
            <dd>{change.from && <><del>{change.from}</del><span aria-label="menjadi">→</span></>}<ins>{change.to || "dikosongkan"}</ins></dd>
          </div>)}</dl>}
        </li>;
      })}</ol>}
  </section>;
}

export function TagForm({ entity, ids, onClose, onSaved }: { entity: string; ids: string[]; onClose: () => void; onSaved: () => void }) {
  return <DocumentForm title="Tambah tag" fields={[{ name: "tagName", label: "Nama tag", required: true, max: 40 }]}
    onClose={onClose} onSave={async ({ tagName }) => {
      await api("/tags/assign", { method: "POST", body: JSON.stringify({ entity, entityIds: ids, tagName }) });
      onSaved();
      onClose();
    }} />;
}

export function AssignmentForm({ entity, rows, onClose, onSaved }: {
  entity: string; rows: { id: string; branchId?: string }[]; onClose: () => void; onSaved: () => void;
}) {
  const [users, setUsers] = useState<{ value: string; label: string }[]>();
  const [problem, setProblem] = useState("");
  const [pendingRows, setPendingRows] = useState(rows);
  useEffect(() => {
    const controller = new AbortController();
    apiAll<{ id: string; name: string; active?: boolean }>("/users", { signal: controller.signal })
      .then(({ data }) => { if (!controller.signal.aborted) setUsers(data.filter((user) => user.active !== false && user.name).map(({ id, name }) => ({ value: id, label: name }))); })
      .catch((error: Error) => { if (!controller.signal.aborted) setProblem(error.message); });
    return () => controller.abort();
  }, []);
  return <DocumentForm title="Tugaskan dokumen" description={problem || (!users ? "Memuat pengguna…" : undefined)}
    fields={[{ name: "assigneeId", label: "Petugas", kind: "select", options: users, required: true },
      { name: "dueDate", label: "Tenggat", kind: "date" }, { name: "notes", label: "Catatan", kind: "textarea" }]}
    onClose={onClose} onSave={async (values) => {
      let completed = 0;
      try {
        for (const row of pendingRows) {
          await api("/assignments", { method: "POST", body: JSON.stringify({ ...values, entity, entityId: row.id, branchId: row.branchId }) });
          completed++;
          setPendingRows(pendingRows.slice(completed));
        }
      } catch (error) {
        throw new Error(`${rows.length - pendingRows.length + completed} dari ${rows.length} penugasan tersimpan. ${(error as Error).message}`);
      }
      onSaved();
      onClose();
    }} />;
}

export function DocumentContext({ identity }: { identity: DetailIdentity }) {
  const user = useSession();
  const { entity, id, branchId, updatedAt, createdAt, postedAt } = identity;
  const [revision, setRevision] = useState(0);
  const [action, setAction] = useState<"tag" | "assign" | Attachment>();
  const [problem, setProblem] = useState("");
  const [busy, setBusy] = useState(false);
  const fileInput = useRef<HTMLInputElement>(null);
  const [attachment, setAttachment] = useState<File>();
  const changed = () => setRevision((value) => value + 1);
  const query = new URLSearchParams({ entity, entityId: id });
  const admin = has(user, "admin_settings:view");
  const tags = useDocumentData<Tag[]>(`/tags/assignments?${query}`, revision);
  const files = useDocumentData<Attachment[]>(`/attachments?${query}`, revision);
  const assignments = useDocumentData<Assignment[]>(`/assignments?${query}&scope=${admin ? "all" : "mine"}`, revision);
  const history = useHistory(entity, id);
  // Tanda tangan tercatat di riwayat tetapi tidak mengubah dokumen.
  const edited = history?.data?.find((item) => item.action !== "doc_sign");
  const created = history?.data?.find((item) => /(^|[_.])(create|insert)$/.test(item.action));
  const write = !!files && !files.error && has(user, documentWritePermissions(entity)) && (!branchId || user.branchIds.includes(branchId));
  async function run(request: () => Promise<unknown>) {
    setProblem("");
    setBusy(true);
    try { await request(); changed(); }
    catch (error) { setProblem((error as Error).message); }
    finally { setBusy(false); }
  }
  return <>
    {problem && <p className="form-message" role="alert">{problem}</p>}
    <SignaturePanel entity={entity} id={id} posted={!!postedAt} updatedAt={updatedAt} onSigned={changed} />
    <section>
      <h3>Penugasan</h3>
      {assignments?.data?.map((item) => <p key={item.id}>{(item.assigneeName !== item.assigneeId && item.assigneeName) || "Petugas"}{item.dueDate && ` · ${showDate(item.dueDate)}`}</p>)}
      {assignments?.error && <p role="alert">{assignments.error}</p>}
      {assignments?.data?.length === 0 && <p className="muted">{admin ? "Belum ada penugasan." : "Tidak ada tugas untuk Anda."}</p>}
      {admin && branchId && assignments?.data && <button className="button" type="button" onClick={() => setAction("assign")}>Tugaskan</button>}
    </section>
    <section>
      <h3>Lampiran</h3>
      {files?.data?.map((file) => <div className="inline-actions" key={file.id}>
        <a href={`/api/attachments/${encodeURIComponent(file.id)}/download`}>{file.fileName}</a>
        {write && <button type="button" className="button" onClick={() => setAction(file)}>Hapus</button>}
      </div>)}
      {files?.error && <p role="alert">{files.error}</p>}
      {files?.data?.length === 0 && <p className="muted">Belum ada lampiran.</p>}
      {write && <form className="attachment-upload" onSubmit={(event) => {
        event.preventDefault();
        if (!attachment || busy) return;
        const body = new FormData();
        body.set("file", attachment);
        body.set("entity", entity);
        body.set("entityId", id);
        if (branchId) body.set("branchId", branchId);
        void run(async () => { await api("/attachments", { method: "POST", body }); setAttachment(undefined); });
      }}>
        <input ref={fileInput} type="file" hidden onChange={(event) => {
          const file = event.currentTarget.files?.[0];
          if (file) setAttachment(file);
          event.currentTarget.value = "";
        }} />
        <button type="button" className="button" disabled={busy} onClick={() => fileInput.current?.click()}>Pilih berkas</button>
        {attachment && <><p role="status">{attachment.name}</p>
          <button type="submit" className="button" disabled={busy}>{busy ? "Mengunggah…" : "Unggah lampiran"}</button></>}
      </form>}
    </section>
    <section>
      <h3>Tag</h3>
      {tags?.data?.map((tag) => <span key={tag.id} className="badge document-tag">{tag.name}
        <button type="button" className="button icon-button" aria-label={`Lepas tag ${tag.name}`} disabled={busy}
          onClick={() => void run(() => api(`/tags/assign?${query}&tagId=${encodeURIComponent(tag.id)}`, { method: "DELETE" }))}>×</button>
      </span>)}
      {tags?.error && <p role="alert">{tags.error}</p>}
      {tags?.data && <button type="button" className="button" onClick={() => setAction("tag")}>Tambah tag</button>}
    </section>
    <section className="stamps">
      {(updatedAt || edited?.at) && <Stamp label="Diubah" at={(updatedAt || edited?.at)!} name={edited?.actorName || edited?.actorEmail} />}
      {(createdAt || created) && <Stamp label="Dibuat" at={(createdAt || created?.at)!} name={created?.actorName || created?.actorEmail} />}
    </section>
    {action === "tag" && <TagForm entity={entity} ids={[id]} onClose={() => setAction(undefined)} onSaved={changed} />}
    {action === "assign" && <AssignmentForm entity={entity} rows={[{ id, branchId }]} onClose={() => setAction(undefined)} onSaved={changed} />}
    {typeof action === "object" && <DocumentForm title={`Hapus lampiran ${action.fileName}`} submitLabel="Hapus"
      fields={[{ name: "reason", label: "Alasan", required: true }]} onClose={() => setAction(undefined)}
      onSave={async (body) => {
        await api(`/attachments/${encodeURIComponent(action.id)}`, { method: "DELETE", body: JSON.stringify(body) });
        changed();
        setAction(undefined);
      }} />}
  </>;
}
