"use client";

import { showDate } from "@/lib/business-date";
import { useEffect, useState } from "react";
import { Contact, Plus, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState } from "@/components/table";
import { Select } from "@/components/select";
import { useSession } from "@/components/session";
import { api, has } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { formatDecimal } from "@/lib/decimal";
import { ActivityForm } from "./activity-form";
import { activityTypeLabels, useList, type Activity, type Named, type Opportunity } from "./shared";

type Customer360 = {
  id: string; code: string; name: string; outstanding: string;
  contacts: { id: string; name: string; phone: string; email: string }[];
  documents: { id: string; docType: string; docNumber: string; docDate: string; amount: string; status: string }[];
  invoices: { id: string; docNumber: string; docDate: string; dueDate: string; grandTotal: string; outstanding: string; status: string }[];
  opportunities: Opportunity[];
  activities: Activity[];
  communications: { id: string; kind: string; date: string; subject: string }[];
};

const docTypeLabels: Record<string, string> = {
  quotation: "Penawaran", sales_order: "Pesanan", delivery_note: "Surat jalan", sales_invoice: "Faktur",
  customer_receipt: "Penerimaan", sales_return: "Retur", credit_note: "Nota kredit",
};
const statusLabels: Record<string, string> = {
  draft: "Draft", pending_approval: "Menunggu persetujuan", approved: "Disetujui", posted: "Terposting", cancelled: "Dibatalkan",
};
const communicationLabels: Record<string, string> = { reminder: "Pengingat tagihan", promise: "Janji bayar", email: "Email" };
const tabs = [
  ["documents", "Dokumen"], ["invoices", "Tagihan"], ["opportunities", "Peluang"],
  ["activities", "Aktivitas"], ["communications", "Komunikasi"],
] as const;

export function Customer360Screen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [partyId, setPartyId] = useState("");
  const [data, setData] = useState<Customer360>();
  const [problem, setProblem] = useState("");
  const [tab, setTab] = useState<(typeof tabs)[number][0]>("documents");
  const [adding, setAdding] = useState(false);
  const [revision, setRevision] = useState(0);
  const { rows: customers = [] } = useList<Named>("/parties?kind=customer&limit=200");
  const { rows: branches = [] } = useList<Named>("/branches");
  const { rows: owners = [] } = useList<Named>(has(user, "sales_orders:view") ? "/crm/owners" : null);

  useEffect(() => {
    setData((old) => old?.id === partyId ? old : undefined);
    setProblem("");
    if (!partyId) return;
    let stale = false;
    api<{ data: Customer360 }>(`/crm/customers/${encodeURIComponent(partyId)}`)
      .then((r) => { if (!stale) setData(r.data); })
      .catch((e: Error) => { if (!stale) setProblem(e.message); });
    return () => { stale = true; };
  }, [partyId, revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const money = (value: string) => value ? formatDecimal(value) : "—";

  return <>
    <PageHeader title={screen.title}>
      {data && has(user, "sales_orders:create") && <button type="button" className="button primary" onClick={() => setAdding(true)}><Plus size={15} /> Catat aktivitas</button>}
    </PageHeader>
    <div className="filters">
      <Select aria-label="Pelanggan" value={partyId} onChange={(e) => setPartyId(e.target.value)}>
        <option value="">Pilih pelanggan</option>
        {customers.map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
      </Select>
    </div>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}

    {!data ? <EmptyState icon={Contact} title={partyId && !problem ? "Memuat riwayat…" : "Pilih pelanggan"} description="Dokumen, tagihan, dan komunikasi tampil di sini." />
      : <>
        <section className="page-section" aria-label="Ringkasan pelanggan">
          <h2>{data.name} <span className="muted">{data.code}</span></h2>
          {has(user, "invoices_payments:view") && <p>Sisa piutang: <strong>Rp {formatDecimal(data.outstanding)}</strong></p>}
          {data.contacts.map((c) => <p key={c.id} className="muted">{[c.name, c.phone, c.email].filter(Boolean).join(" · ")}</p>)}
        </section>
        <div className="tabs" role="tablist" aria-label="Riwayat pelanggan">
          {tabs.map(([key, label]) => <button key={key} type="button" role="tab" aria-selected={tab === key} onClick={() => setTab(key)}>{label} ({data[key].length})</button>)}
        </div>
        {data[tab].length === 0 ? <EmptyState icon={Contact} title="Belum ada data" />
          : tab === "documents" ? <DataTable rows={data.documents} title="Dokumen" columns={[
            { key: "docDate", label: "Tanggal", render: (r) => showDate(r.docDate) },
            { key: "docType", label: "Jenis", render: (r) => docTypeLabels[r.docType] ?? r.docType },
            { key: "docNumber", label: "Nomor", render: (r) => r.docNumber || "Draft" },
            { key: "amount", label: "Nilai", numeric: true, render: (r) => money(r.amount) },
            { key: "status", label: "Status", render: (r) => statusLabels[r.status] ?? r.status },
          ]} />
          : tab === "invoices" ? <DataTable rows={data.invoices} title="Tagihan" columns={[
            { key: "docNumber", label: "Nomor", render: (r) => r.docNumber },
            { key: "docDate", label: "Tanggal", render: (r) => showDate(r.docDate) },
            { key: "dueDate", label: "Jatuh tempo", render: (r) => showDate(r.dueDate) },
            { key: "grandTotal", label: "Total", numeric: true, render: (r) => money(r.grandTotal) },
            { key: "outstanding", label: "Sisa", numeric: true, sum: true, render: (r) => money(r.outstanding) },
          ]} />
          : tab === "opportunities" ? <DataTable rows={data.opportunities} title="Peluang" columns={[
            { key: "title", label: "Judul", render: (r) => r.title },
            { key: "stageName", label: "Tahap", render: (r) => r.stageName },
            { key: "value", label: "Nilai", numeric: true, render: (r) => money(r.value) },
            { key: "ownerName", label: "Sales", render: (r) => r.ownerName },
          ]} />
          : tab === "activities" ? <DataTable rows={data.activities} title="Aktivitas" columns={[
            { key: "dueDate", label: "Tenggat", render: (r) => showDate(r.dueDate) },
            { key: "type", label: "Jenis", render: (r) => activityTypeLabels[r.type] ?? r.type },
            { key: "subject", label: "Judul", render: (r) => r.subject },
            { key: "notes", label: "Catatan", render: (r) => r.notes || "—" },
            { key: "done", label: "Status", render: (r) => r.done ? "Selesai" : "Terbuka" },
          ]} />
          : <DataTable rows={data.communications} title="Komunikasi" columns={[
            { key: "date", label: "Tanggal", render: (r) => showDate(r.date) },
            { key: "kind", label: "Jenis", render: (r) => communicationLabels[r.kind] ?? r.kind },
            { key: "subject", label: "Keterangan", render: (r) => r.subject },
          ]} />}
      </>}

    {adding && data && <ActivityForm link={{ partyId: data.id }} linkName={data.name} branches={branches} owners={owners}
      onClose={() => setAdding(false)} onSaved={() => { setAdding(false); setRevision((x) => x + 1); }} />}
  </>;
}
