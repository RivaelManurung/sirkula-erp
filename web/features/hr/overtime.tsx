"use client";

import { useState } from "react";
import { Plus, Timer } from "lucide-react";
import { formatDecimal } from "@/lib/decimal";
import { confirmDialog } from "@/lib/confirm";
import {
  BranchFilter, Header, StatusText, Table, decimalValue, employeeOptions, post, showDate, useHr, useList,
  type Employee, type FormState,
} from "./shared";

type Overtime = {
  id: string; employeeId: string; employeeName: string; workDate: string; hours: string; dayType: string;
  multiplierUnits: string; instruction: string; consentMethod: string; status: string;
};
const dayLabels: Record<string, string> = { workday: "Hari kerja", holiday: "Libur", holiday_short: "Libur (hari terpendek)" };
const consentLabels: Record<string, string> = { self: "Oleh pekerja", written: "Tertulis" };

export function OvertimeScreen({ path }: { path: string }) {
  const hr = useHr(path);
  const [branchId, setBranchId] = useState("");
  // Pengguna tanpa izin SDM hanya melihat lemburnya sendiri untuk memberi persetujuan.
  const overtime = useList<Overtime>(hr.allowed ? `/hr/overtime${branchId ? `?branchId=${encodeURIComponent(branchId)}` : ""}` : "/hr/my/overtime", hr.revision);
  const employees = useList<Employee>(hr.allowed ? "/hr/employees" : null, hr.revision);
  if (!hr.screen) return null;

  const createForm: FormState = {
    title: "Perintah lembur", submitLabel: "Simpan",
    fields: [
      { name: "employeeId", label: "Karyawan", kind: "select", required: true, options: employeeOptions(employees.rows) },
      { name: "workDate", label: "Tanggal", kind: "date", required: true },
      { name: "hours", label: "Jam", required: true, hint: "Contoh: 2 atau 2,5" },
      { name: "instruction", label: "Perintah tertulis", kind: "textarea", required: true },
    ],
    save: async (v) => { await post("/hr/overtime", { ...v, hours: decimalValue(v.hours, "Jam") }); return "Perintah lembur disimpan; menunggu persetujuan pekerja."; },
  };
  const act = (id: string, action: "consent" | "approve" | "reject" | "cancel", message: string) =>
    hr.run(() => post(`/hr/overtime/${encodeURIComponent(id)}/${action}`), message);
  const writtenConsent = (r: Overtime): FormState => ({
    title: `Persetujuan tertulis ${r.employeeName}`,
    fields: [{ name: "evidence", label: "Rujukan bukti persetujuan", required: true }],
    save: async (v) => { await post(`/hr/overtime/${encodeURIComponent(r.id)}/consent`, v); return "Persetujuan pekerja dicatat."; },
  });

  return <>
    <Header title={hr.screen.title}>
      {hr.allowed && hr.can("create") && <button type="button" className="button primary" onClick={() => hr.setForm(createForm)}><Plus size={15} /> Perintah lembur</button>}
    </Header>
    {hr.messages}
    {hr.allowed && <div className="filters"><BranchFilter user={hr.user} value={branchId} onChange={setBranchId} /></div>}
    <Table list={overtime} title="Lembur" icon={Timer} columns={[
      { key: "workDate", label: "Tanggal", render: (r) => showDate(r.workDate) },
      { key: "employeeName", label: "Karyawan", render: (r) => r.employeeName },
      { key: "dayType", label: "Jenis hari", render: (r) => dayLabels[r.dayType] ?? r.dayType },
      { key: "hours", label: "Jam", numeric: true, render: (r) => formatDecimal(r.hours) },
      { key: "multiplierUnits", label: "Jam upah", numeric: true, render: (r) => formatDecimal(r.multiplierUnits) },
      { key: "instruction", label: "Perintah", render: (r) => <span>{r.instruction}</span> },
      { key: "consentMethod", label: "Persetujuan pekerja", render: (r) => consentLabels[r.consentMethod] ?? "Belum" },
      { key: "status", label: "Status", render: (r) => <StatusText value={r.status} /> },
      { key: "actions", label: "Aksi", render: (r) => <span className="inline-actions">
        {r.status === "pending" && !r.consentMethod && (hr.allowed
          ? hr.can("create") && <button type="button" className="button" onClick={() => hr.setForm(writtenConsent(r))}>Catat persetujuan</button>
          : <button type="button" className="button" onClick={() => act(r.id, "consent", "Persetujuan Anda dicatat.")}>Saya setuju</button>)}
        {r.status === "pending" && hr.canDecide && <>
          {r.consentMethod && <button type="button" className="button" onClick={() => act(r.id, "approve", "Lembur disetujui.")}>Setujui</button>}
          <button type="button" className="button" onClick={() => act(r.id, "reject", "Lembur ditolak.")}>Tolak</button>
        </>}
        {(r.status === "pending" || r.status === "approved") && hr.can("cancel") &&
          <button type="button" className="button" onClick={async () => await confirmDialog("Batalkan lembur ini?", "Batalkan lembur") && act(r.id, "cancel", "Lembur dibatalkan.")}>Batalkan</button>}
      </span> },
    ]} />
  </>;
}
