"use client";

import { useEffect, useState } from "react";
import { Plus, ShieldAlert, Webhook as WebhookIcon } from "lucide-react";
import { api, has } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { useSession } from "@/components/session";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm, type Field } from "@/components/document-form";
import { Select } from "@/components/select";
import { SecretDialog } from "./secret-dialog";

type Hook = { id: string; name: string; url: string; events: string[]; active: boolean };
type Delivery = {
  id: string; eventType: string; status: "pending" | "delivered" | "failed" | "skipped"; attempts: number;
  httpStatus: number | null; lastError: string; nextRetryAt: string | null; deliveredAt: string | null; createdAt: string;
};
const statuses = {
  pending: { label: "Menunggu", tone: "warn" }, delivered: { label: "Terkirim", tone: "good" },
  failed: { label: "Gagal", tone: "bad" }, skipped: { label: "Dilewati", tone: undefined },
} as const;
const when = (value: string | null) => value ? new Date(value).toLocaleString("id-ID", { dateStyle: "medium", timeStyle: "medium" }) : "—";

export function WebhooksScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [rows, setRows] = useState<Hook[]>();
  const [events, setEvents] = useState<{ name: string; label: string }[]>([]);
  const [editing, setEditing] = useState<Hook | "new">();
  const [selected, setSelected] = useState("");
  const [secret, setSecret] = useState("");
  const [problem, setProblem] = useState("");
  const [revision, setRevision] = useState(0);
  const canEdit = has(user, "admin_settings:create");

  useEffect(() => {
    api<{ data: Hook[] }>("/webhooks")
      .then((result) => { setRows(result.data ?? []); setProblem(""); })
      .catch((failure: unknown) => { setRows([]); setProblem((failure as Error).message); });
  }, [revision]);
  useEffect(() => {
    api<{ data: { name: string; label: string }[] }>("/webhooks/events").then((result) => setEvents(result.data ?? [])).catch(() => undefined);
  }, []);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const reload = () => setRevision((current) => current + 1);
  const eventLabel = (name: string) => name === "webhook.test" ? "Uji kirim" : events.find((entry) => entry.name === name)?.label ?? name;

  async function run(action: () => Promise<unknown>) {
    setProblem("");
    try { await action(); reload(); }
    catch (failure) { setProblem((failure as Error).message); }
  }

  const fields = (hook?: Hook): Field[] => [
    { name: "name", label: "Nama", required: true, value: hook?.name },
    { name: "url", label: "URL tujuan", kind: "url", required: true, value: hook?.url, hint: "Alamat publik. Alamat lokal dan jaringan internal ditolak." },
    ...(hook ? [] : [{ name: "secret", label: "Rahasia tanda tangan", hint: "Kosongkan agar dibuat otomatis (minimal 16 karakter)." } satisfies Field]),
    { name: "events", label: "Event", kind: "multi", value: hook?.events, options: events.map((entry) => ({ value: entry.name, label: entry.label })) },
  ];

  return <>
    <PageHeader title={screen.title}>
      {canEdit && <button type="button" className="button primary" onClick={() => setEditing("new")}><Plus /> Tambah webhook</button>}
    </PageHeader>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {!rows ? <EmptyState icon={WebhookIcon} title="Memuat webhook…" />
      : rows.length === 0 ? <EmptyState icon={WebhookIcon} title="Belum ada webhook" description="Kirim pemberitahuan ke aplikasi lain saat data dibuat atau diposting." />
        : <DataTable rows={rows} title="Webhook" columns={[
          { key: "name", label: "Nama", render: (row) => <button type="button" className="cell-action" onClick={() => setSelected(row.id)}>{row.name}</button> },
          { key: "url", label: "URL", render: (row) => row.url },
          { key: "events", label: "Event", render: (row) => <span title={row.events.map(eventLabel).join("\n")}>{row.events.length} event</span> },
          { key: "active", label: "Status", render: (row) => <Status tone={row.active ? "good" : undefined}>{row.active ? "Aktif" : "Nonaktif"}</Status> },
          { key: "actions", label: "Aksi", render: (row) => <div className="inline-actions">
            <button type="button" className="button" onClick={() => setSelected(row.id)}>Log</button>
            {canEdit && <button type="button" className="button" onClick={() => setEditing(row)}>Ubah</button>}
            {canEdit && row.active && <button type="button" className="button" onClick={() => void run(async () => {
              await api("/webhooks/dispatch-test", { method: "POST", body: JSON.stringify({ webhookId: row.id }) });
              setSelected(row.id);
            })}>Uji kirim</button>}
            {canEdit && <button type="button" className="button" onClick={() => void run(() => api(`/webhooks/${encodeURIComponent(row.id)}`, { method: "PUT", body: JSON.stringify({ active: !row.active }) }))}>{row.active ? "Nonaktifkan" : "Aktifkan"}</button>}
          </div> },
        ]} />}
    {rows && rows.length > 0 && <section className="page-section">
      <div className="filters">
        <h2>Log pengiriman</h2>
        <Select aria-label="Webhook" value={selected} onChange={(event) => setSelected(event.target.value)}>
          <option value="">Pilih webhook</option>
          {rows.map((row) => <option key={row.id} value={row.id}>{row.name}</option>)}
        </Select>
        {selected && <button type="button" className="button" onClick={reload}>Segarkan</button>}
      </div>
      {selected && <Deliveries key={selected} hookId={selected} revision={revision} eventLabel={eventLabel} />}
    </section>}
    {editing && <DocumentForm title={editing === "new" ? "Tambah webhook" : "Ubah webhook"}
      fields={fields(editing === "new" ? undefined : editing)} onClose={() => setEditing(undefined)}
      onSave={async (values) => {
        const { data } = await api<{ data: { secret?: string } }>(editing === "new" ? "/webhooks" : `/webhooks/${encodeURIComponent(editing.id)}`,
          { method: editing === "new" ? "POST" : "PUT", body: JSON.stringify(values) });
        setEditing(undefined);
        if (data.secret) setSecret(data.secret);
        reload();
      }} />}
    {secret && <SecretDialog title="Rahasia webhook" secret={secret} onClose={() => setSecret("")} />}
  </>;
}

function Deliveries({ hookId, revision, eventLabel }: { hookId: string; revision: number; eventLabel: (name: string) => string }) {
  const [rows, setRows] = useState<Delivery[]>();
  const [total, setTotal] = useState(0);
  const [offset, setOffset] = useState(0);
  const [size, setSize] = useState(20);
  const [problem, setProblem] = useState("");

  useEffect(() => {
    api<{ data: Delivery[]; total: number }>(`/webhooks/${encodeURIComponent(hookId)}/deliveries?limit=${size}&offset=${offset}`)
      .then((result) => { setRows(result.data ?? []); setTotal(result.total); setProblem(""); })
      .catch((failure: unknown) => { setRows([]); setProblem((failure as Error).message); });
  }, [hookId, revision, offset, size]);

  if (problem) return <p className="form-message" role="alert">{problem}</p>;
  if (!rows) return <p className="muted">Memuat log…</p>;
  if (!total) return <p className="muted">Belum ada pengiriman.</p>;
  return <DataTable rows={rows} title="Log pengiriman" total={total} offset={offset} pageSize={size} onPage={setOffset}
    onPageSizeChange={(next) => { setSize(next); setOffset(0); }}
    columns={[
      { key: "createdAt", label: "Waktu", render: (row) => when(row.createdAt) },
      { key: "eventType", label: "Event", render: (row) => eventLabel(row.eventType) },
      { key: "status", label: "Status", render: (row) => <Status tone={statuses[row.status].tone}>{statuses[row.status].label}</Status> },
      { key: "attempts", label: "Percobaan", numeric: true, render: (row) => row.attempts },
      { key: "httpStatus", label: "HTTP", numeric: true, render: (row) => row.httpStatus ?? "—" },
      { key: "lastError", label: "Galat terakhir", render: (row) => row.lastError || "—" },
      { key: "nextRetryAt", label: "Coba lagi", render: (row) => row.status === "pending" ? when(row.nextRetryAt) : "—" },
      { key: "deliveredAt", label: "Terkirim pada", render: (row) => when(row.deliveredAt) },
    ]} />;
}
