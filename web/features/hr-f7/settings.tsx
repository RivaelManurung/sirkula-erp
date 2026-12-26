"use client";

import { useState } from "react";
import { Plus } from "lucide-react";
import { Status } from "@/components/table";
import { Denied, Header, Table, Tabs, post, showDate, useHr, useList, type FormState } from "./shared";

type Holiday = { id: string; holidayDate: string; name: string; kind: string };
type Parameter = { id: string; code: string; effectiveFrom: string; params: unknown; basis: string; verified: boolean };
const codeLabels: Record<string, string> = { working_time: "Jam kerja", overtime: "Lembur", pkwt: "PKWT", leave: "Cuti dan izin" };
const kindLabels: Record<string, string> = { national: "Libur nasional", joint_leave: "Cuti bersama" };

export function HrSettingsScreen({ path }: { path: string }) {
  const hr = useHr(path);
  const [tab, setTab] = useState<"holidays" | "parameters">("holidays");
  const holidays = useList<Holiday>(hr.allowed ? "/hr/holidays" : null, hr.revision);
  const parameters = useList<Parameter>(hr.allowed ? "/hr/parameters" : null, hr.revision);
  if (!hr.screen || !hr.allowed) return <Denied />;

  const holidayForm: FormState = {
    title: "Tambah hari libur",
    fields: [
      { name: "holidayDate", label: "Tanggal", kind: "date", required: true },
      { name: "name", label: "Nama", required: true },
      { name: "kind", label: "Jenis", kind: "select", required: true, options: Object.entries(kindLabels).map(([value, label]) => ({ value, label })) },
    ],
    save: async (v) => { await post("/hr/holidays", v); return "Hari libur disimpan."; },
  };
  const parameterForm = (p: Parameter): FormState => ({
    title: `Versi baru aturan ${codeLabels[p.code] ?? p.code}`,
    description: "Versi lama tetap berlaku untuk tanggal sebelumnya.",
    fields: [
      { name: "effectiveFrom", label: "Berlaku sejak", kind: "date", required: true },
      { name: "basis", label: "Dasar aturan", required: true },
      { name: "params", label: "Isi (JSON)", kind: "textarea", required: true, value: JSON.stringify(p.params) },
    ],
    save: async (v) => {
      let params: unknown;
      try { params = JSON.parse(String(v.params)); } catch { throw new Error("JSON tidak valid."); }
      await post("/hr/parameters", { ...v, code: p.code, params });
      return "Versi aturan disimpan.";
    },
  });

  return <>
    <Header title={hr.screen.title}>
      {tab === "holidays" && hr.can("create") && <button type="button" className="button primary" onClick={() => hr.setForm(holidayForm)}><Plus size={15} /> Tambah libur</button>}
    </Header>
    <Tabs tabs={[["holidays", "Hari libur"], ["parameters", "Aturan ketenagakerjaan"]]} value={tab} onChange={setTab} />
    {hr.messages}
    {tab === "holidays" ? <Table list={holidays} title="Hari libur" columns={[
      { key: "holidayDate", label: "Tanggal", render: (r) => showDate(r.holidayDate) },
      { key: "name", label: "Nama", render: (r) => r.name },
      { key: "kind", label: "Jenis", render: (r) => kindLabels[r.kind] ?? r.kind },
    ]} /> : <Table list={parameters} title="Aturan" columns={[
      { key: "code", label: "Aturan", render: (r) => codeLabels[r.code] ?? r.code },
      { key: "effectiveFrom", label: "Berlaku sejak", render: (r) => showDate(r.effectiveFrom) },
      { key: "basis", label: "Dasar", render: (r) => r.basis },
      { key: "verified", label: "Verifikasi", render: (r) => r.verified ? <Status tone="good">Terverifikasi</Status> : <Status tone="warn">Belum diverifikasi</Status> },
      { key: "params", label: "Isi", render: (r) => <details><summary>Lihat</summary><code>{JSON.stringify(r.params)}</code></details> },
      { key: "actions", label: "Aksi", render: (r) => hr.can("approve") ? <button type="button" className="button" onClick={() => hr.setForm(parameterForm(r))}>Versi baru</button> : "—" },
    ]} />}
  </>;
}
