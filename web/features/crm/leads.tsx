"use client";

import { today } from "@/lib/business-date";
import { useState } from "react";
import { CircleAlert, Plus, ShieldAlert, Users } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { Select } from "@/components/select";
import { useSession } from "@/components/session";
import { has } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { ActivityForm } from "./activity-form";
import { leadStatusLabels, options, post, useList, type Lead, type Named } from "./shared";

export function LeadsScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [status, setStatus] = useState("");
  const [search, setSearch] = useState("");
  const [revision, setRevision] = useState(0);
  const [notice, setNotice] = useState("");
  const [form, setForm] = useState<{ kind: "edit" | "opportunity" | "customer" | "activity"; lead?: Lead } | null>(null);
  const query = new URLSearchParams({ ...(status && { status }), ...(search.trim() && { search: search.trim() }) }).toString();
  const { rows, problem } = useList<Lead>(`/crm/leads${query ? `?${query}` : ""}`, revision);
  const { rows: branches = [] } = useList<Named>("/branches");
  const { rows: owners = [] } = useList<Named>("/crm/owners");
  const { rows: customers = [] } = useList<Named>("/parties?kind=customer&limit=200");

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canEdit = has(user, "contacts:create") && has(user, "sales_orders:create");
  const done = (message: string) => { setForm(null); setNotice(message); setRevision((x) => x + 1); };
  const lead = form?.lead;

  return <>
    <PageHeader title={screen.title}>
      {canEdit && <button type="button" className="button primary" onClick={() => setForm({ kind: "edit" })}><Plus size={15} /> Tambah lead</button>}
    </PageHeader>
    <div className="filters">
      <input type="search" aria-label="Cari lead" placeholder="Cari nama, telepon, email" value={search} onChange={(e) => setSearch(e.target.value)} />
      <Select aria-label="Status" value={status} onChange={(e) => setStatus(e.target.value)}>
        <option value="">Semua status</option>
        {Object.entries(leadStatusLabels).map(([value, s]) => <option key={value} value={value}>{s.label}</option>)}
      </Select>
    </div>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {notice && <p className="notice" role="status">{notice}</p>}

    {!rows ? <EmptyState icon={CircleAlert} title="Memuat lead…" />
      : rows.length === 0 ? <EmptyState icon={Users} title="Belum ada lead" description="Catat calon pelanggan di sini." />
      : <DataTable rows={rows} title="Daftar lead" columns={[
        { key: "name", label: "Nama", render: (r) => r.name },
        { key: "companyName", label: "Perusahaan", render: (r) => r.companyName || "—" },
        { key: "phone", label: "Telepon", render: (r) => r.phone || "—" },
        { key: "email", label: "Email", render: (r) => r.email || "—" },
        { key: "source", label: "Sumber", render: (r) => r.source || "—" },
        { key: "ownerName", label: "Pemilik", render: (r) => r.ownerName },
        { key: "branchName", label: "Cabang", render: (r) => r.branchName },
        { key: "status", label: "Status", render: (r) => <Status tone={leadStatusLabels[r.status]?.tone}>{leadStatusLabels[r.status]?.label ?? r.status}</Status> },
        { key: "actions", label: "Aksi", render: (r) => canEdit && <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
          <button type="button" className="button" onClick={() => setForm({ kind: "edit", lead: r })}>Ubah</button>
          {r.status !== "disqualified" && <button type="button" className="button" onClick={() => setForm({ kind: "opportunity", lead: r })}>Buat peluang</button>}
          {!r.partyId && r.status !== "disqualified" && <button type="button" className="button" onClick={() => setForm({ kind: "customer", lead: r })}>Jadikan pelanggan</button>}
          <button type="button" className="button" onClick={() => setForm({ kind: "activity", lead: r })}>Aktivitas</button>
        </div> },
      ]} />}

    {form?.kind === "edit" && <DocumentForm
      title={lead ? "Ubah lead" : "Tambah lead"}
      fields={[
        ...(lead ? [] : [{ name: "branchId", label: "Cabang", kind: "select" as const, required: true, options: options(branches) }]),
        { name: "name", label: "Nama kontak", required: true, value: lead?.name },
        { name: "companyName", label: "Perusahaan", value: lead?.companyName },
        { name: "phone", label: "Telepon", value: lead?.phone },
        { name: "email", label: "Email", kind: "email", value: lead?.email },
        { name: "npwp", label: "NPWP", value: lead?.npwp },
        { name: "source", label: "Sumber", value: lead?.source, hint: "Mis. pameran, referensi, situs web." },
        { name: "ownerId", label: "Pemilik", kind: "select", value: lead?.ownerId, options: options(owners), hint: "Kosongkan untuk diri sendiri." },
        ...(lead && lead.status !== "converted" ? [
          { name: "status", label: "Status", kind: "select" as const, required: true, value: lead.status, options: Object.entries(leadStatusLabels).filter(([v]) => v !== "converted").map(([value, s]) => ({ value, label: s.label })) },
          { name: "disqualifyReason", label: "Alasan tidak lolos", value: lead.disqualifyReason },
        ] : []),
        { name: "notes", label: "Catatan", kind: "textarea", value: lead?.notes },
        { name: "allowDuplicate", label: "Tetap simpan walau mirip data lain", kind: "check" },
      ]}
      onClose={() => setForm(null)}
      onSave={async (values) => {
        const phone = String(values.phone ?? "").trim();
        if (phone && phone.replace(/[^0-9]/g, "").length < 6) throw new Error("Telepon harus memuat setidaknya 6 digit angka.");
        await post(lead ? `/crm/leads/${encodeURIComponent(lead.id)}` : "/crm/leads",
          { status: lead?.status, ...values, version: lead?.version }, lead ? "PUT" : "POST");
        done("Lead disimpan.");
      }}
    />}

    {form?.kind === "opportunity" && lead && <DocumentForm
      title="Buat peluang"
      description={`${lead.companyName || lead.name}. Pelanggan, cabang, dan pemilik mengikuti lead.`}
      fields={[
        { name: "title", label: "Judul", required: true, value: lead.companyName || lead.name },
        { name: "value", label: "Nilai", kind: "decimal", required: true },
        { name: "expectedCloseDate", label: "Perkiraan tutup", kind: "date" },
      ]}
      onClose={() => setForm(null)}
      onSave={async (values) => {
        const closeDate = String(values.expectedCloseDate ?? "");
        if (closeDate && closeDate < today()) throw new Error("Perkiraan tutup harus hari ini atau sesudahnya.");
        await post("/crm/opportunities", { ...values, leadId: lead.id });
        done("Peluang dibuat di pipeline.");
      }}
    />}

    {form?.kind === "customer" && lead && <DocumentForm
      title="Jadikan pelanggan"
      description={`Data ${lead.companyName || lead.name} disalin ke pelanggan baru.`}
      submitLabel="Jadikan pelanggan"
      fields={[{ name: "partyId", label: "Tautkan ke pelanggan yang sudah ada", kind: "select", options: options(customers), hint: "Kosongkan untuk membuat pelanggan baru." }]}
      onClose={() => setForm(null)}
      onSave={async (values) => {
        await post(`/crm/leads/${encodeURIComponent(lead.id)}/customer`, values);
        done("Lead sudah menjadi pelanggan.");
      }}
    />}

    {form?.kind === "activity" && lead && <ActivityForm
      link={{ leadId: lead.id }} linkName={lead.companyName || lead.name} branches={branches} owners={owners}
      onClose={() => setForm(null)} onSaved={() => done("Aktivitas dicatat.")}
    />}
  </>;
}
