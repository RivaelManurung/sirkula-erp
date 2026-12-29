"use client";

import { useState } from "react";
import { CalendarDays, Plus } from "lucide-react";
import { formatQty } from "@/lib/decimal";
import { confirmDialog } from "@/lib/confirm";
import {
  BranchFilter, Denied, Header, StatusText, Table, Tabs, decimalValue, employeeOptions, post, showDate, todayIso, useHr, useList,
  type Employee, type FormState,
} from "./shared";

type LeaveType = { id: string; code: string; label: string; ledger: boolean };
type Request = { id: string; employeeId: string; employeeName: string; leaveType: string; startDate: string; endDate: string; days: string; note: string; status: string };
type Balance = { id: string; employeeId: string; employeeNumber: string; employeeName: string; leaveType: string; balance: string };
type Entry = { id: string; leaveType: string; entryType: string; days: string; reason: string; createdAt: string };
const entryLabels: Record<string, string> = { grant: "Hak", use: "Dipakai", reversal: "Dikembalikan", adjust: "Penyesuaian" };

export function LeaveScreen({ path }: { path: string }) {
  const hr = useHr(path);
  const [tab, setTab] = useState<"requests" | "balances">("requests");
  const [branchId, setBranchId] = useState("");
  const [ledgerOf, setLedgerOf] = useState<Balance | null>(null);
  const branch = branchId ? `branchId=${encodeURIComponent(branchId)}` : "";
  const requests = useList<Request>(hr.allowed ? `/hr/leave/requests?${branch}` : null, hr.revision);
  const balances = useList<Balance>(hr.allowed ? `/hr/leave/balances?${branch}` : null, hr.revision);
  const ledger = useList<Entry>(ledgerOf ? `/hr/leave/ledger?employeeId=${encodeURIComponent(ledgerOf.employeeId)}` : null, hr.revision);
  const types = useList<LeaveType>(hr.allowed ? "/hr/leave/types" : null, 0);
  const employees = useList<Employee>(hr.allowed ? "/hr/employees" : null, hr.revision);

  if (!hr.screen || !hr.allowed) return <Denied />;
  const label = (code: string) => types.rows?.find((t) => t.code === code)?.label ?? code;
  const employeeField = { name: "employeeId", label: "Karyawan", kind: "select" as const, required: true, options: employeeOptions(employees.rows) };

  const requestForm: FormState = {
    title: "Ajukan cuti atau izin", submitLabel: "Ajukan",
    fields: [
      employeeField,
      { name: "leaveType", label: "Jenis", kind: "select", required: true, options: (types.rows ?? []).map((t) => ({ value: t.code, label: t.label })) },
      { name: "startDate", label: "Dari", kind: "date", required: true },
      { name: "endDate", label: "Sampai", kind: "date", required: true },
      { name: "note", label: "Keterangan", kind: "textarea", hint: "Disimpan terenkripsi." },
    ],
    save: async (v) => { await post("/hr/leave/requests", v); return "Pengajuan disimpan."; },
  };
  const accrueForm: FormState = {
    title: "Berikan hak cuti", submitLabel: "Berikan",
    description: "Hak tahunan atau istirahat panjang menurut ulang tahun masa kerja terakhir. Aman dijalankan ulang.",
    fields: [{ name: "asOf", label: "Per tanggal", kind: "date", required: true, value: todayIso() }],
    save: async (v) => {
      const out = await post<{ granted: number }>("/hr/leave/accrue", v);
      return `${out.granted} hak cuti diberikan.`;
    },
  };
  const adjustForm: FormState = {
    title: "Penyesuaian saldo",
    fields: [
      employeeField,
      { name: "leaveType", label: "Jenis", kind: "select", required: true, options: (types.rows ?? []).filter((t) => t.ledger).map((t) => ({ value: t.code, label: t.label })) },
      { name: "days", label: "Hari (negatif untuk mengurangi)", required: true },
      { name: "reason", label: "Alasan", kind: "textarea", required: true },
    ],
    save: async (v) => { await post("/hr/leave/adjustments", { ...v, days: decimalValue(v.days, "Hari") }); return "Saldo disesuaikan."; },
  };
  const decide = (id: string, action: "approve" | "reject" | "cancel", message: string) =>
    hr.run(() => post(`/hr/leave/requests/${encodeURIComponent(id)}/${action}`), message);

  return <>
    <Header title={hr.screen.title}>
      {tab === "balances" && <>
        {hr.canDecide && <button type="button" className="button" onClick={() => hr.setForm(adjustForm)}>Penyesuaian</button>}
        {hr.can("post") && <button type="button" className="button primary" onClick={() => hr.setForm(accrueForm)}>Berikan hak cuti</button>}
      </>}
      {tab === "requests" && hr.can("create") && <button type="button" className="button primary" onClick={() => hr.setForm(requestForm)}><Plus size={15} /> Ajukan</button>}
    </Header>
    <Tabs tabs={[["requests", "Pengajuan"], ["balances", "Saldo"]]} value={tab} onChange={setTab} />
    {hr.messages}
    <div className="filters"><BranchFilter user={hr.user} value={branchId} onChange={setBranchId} /></div>
    {tab === "requests" ? <Table list={requests} title="Cuti dan izin" icon={CalendarDays} columns={[
      { key: "employeeName", label: "Karyawan", render: (r) => r.employeeName },
      { key: "leaveType", label: "Jenis", render: (r) => label(r.leaveType) },
      { key: "startDate", label: "Dari", render: (r) => showDate(r.startDate) },
      { key: "endDate", label: "Sampai", render: (r) => showDate(r.endDate) },
      { key: "days", label: "Hari", numeric: true, render: (r) => formatQty(r.days) },
      { key: "note", label: "Keterangan", render: (r) => r.note || "—" },
      { key: "status", label: "Status", render: (r) => <StatusText value={r.status} /> },
      { key: "actions", label: "Aksi", render: (r) => <span className="inline-actions">
        {r.status === "pending" && hr.canDecide && <>
          <button type="button" className="button" onClick={() => decide(r.id, "approve", "Pengajuan disetujui.")}>Setujui</button>
          <button type="button" className="button" onClick={() => decide(r.id, "reject", "Pengajuan ditolak.")}>Tolak</button>
        </>}
        {(r.status === "pending" || r.status === "approved") && hr.can("cancel") &&
          <button type="button" className="button" onClick={async () => await confirmDialog("Batalkan pengajuan ini?", "Batalkan pengajuan") && decide(r.id, "cancel", "Pengajuan dibatalkan.")}>Batalkan</button>}
      </span> },
    ]} /> : <>
      <Table list={balances} title="Saldo cuti" hint="Gunakan Berikan hak cuti atau Penyesuaian." columns={[
        { key: "employeeNumber", label: "Nomor induk", render: (r) => r.employeeNumber },
        { key: "employeeName", label: "Karyawan", render: (r) => r.employeeName },
        { key: "leaveType", label: "Jenis", render: (r) => label(r.leaveType) },
        { key: "balance", label: "Saldo (hari)", numeric: true, render: (r) => formatQty(r.balance) },
        { key: "actions", label: "Aksi", render: (r) => <button type="button" className="button" onClick={() => setLedgerOf(r)}>Riwayat</button> },
      ]} />
      {ledgerOf && <>
        <div className="page-section"><h2>Riwayat saldo {ledgerOf.employeeName}</h2>
          <button type="button" className="button" onClick={() => setLedgerOf(null)}>Tutup riwayat</button></div>
        <Table list={ledger} title="Ledger cuti" columns={[
          { key: "createdAt", label: "Tanggal", render: (r) => showDate(r.createdAt) },
          { key: "leaveType", label: "Jenis", render: (r) => label(r.leaveType) },
          { key: "entryType", label: "Entri", render: (r) => entryLabels[r.entryType] ?? r.entryType },
          { key: "days", label: "Hari", numeric: true, render: (r) => formatQty(r.days) },
          { key: "reason", label: "Alasan", render: (r) => r.reason || "—" },
        ]} />
      </>}
    </>}
  </>;
}
