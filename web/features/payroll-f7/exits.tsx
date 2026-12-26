"use client";

import { useState } from "react";
import { DoorOpen, Plus } from "lucide-react";
import { Status } from "@/components/table";
import { Denied, Header, Table, Tabs, post, showDate, todayIso, useHr, useList, type FormState } from "@/features/hr-f7/shared";
import { enc, money, showPeriod } from "./shared";

type Exit = {
  id: string; employeeNumber: string; employeeName: string; branchName: string; exitType: string; exitDate: string; reason: string;
  handoverDone: boolean; assets: string; loanOutstanding: string; leaveBalance: string;
};
type Accrual = { id: string; branchName: string; period: string; amount: string };
type Severance = { serviceYears: number; severanceMonths: number; serviceMonths: number; severance: string; servicePay: string; total: string; note: string };
const types: Record<string, string> = { resign: "Mengundurkan diri", phk: "PHK", retire: "Pensiun", contract_end: "Kontrak berakhir" };

export function ExitsScreen({ path }: { path: string }) {
  const hr = useHr(path);
  const [tab, setTab] = useState<"exits" | "accruals">("exits");
  const [result, setResult] = useState<Severance | null>(null);
  const exits = useList<Exit>(hr.allowed ? "/payroll/exits" : null, hr.revision);
  const accruals = useList<Accrual>(hr.allowed ? "/payroll/severance/accruals" : null, hr.revision);
  const employees = useList<{ id: string; employeeNumber: string; employeeName: string }>(hr.allowed ? "/payroll/employees" : null, hr.revision);

  if (!hr.screen || !hr.allowed) return <Denied />;
  const employeeOptions = (employees.rows ?? []).map((e) => ({ value: e.id, label: `${e.employeeNumber} · ${e.employeeName}` }));

  const exitForm = (): FormState => ({
    title: "Catat karyawan keluar", description: "Isi tanggal keluar di data karyawan lebih dulu.",
    fields: [
      { name: "employeeId", label: "Karyawan", kind: "select", required: true, options: employeeOptions },
      { name: "exitType", label: "Jenis", kind: "select", required: true, options: Object.entries(types).map(([value, label]) => ({ value, label })) },
      { name: "reason", label: "Alasan", kind: "textarea", required: true },
    ],
    save: async (v) => { await post("/payroll/exits", v); return "Data keluar dicatat."; },
  });

  const handoverForm = (x: Exit): FormState => ({
    title: `Serah terima ${x.employeeName}`, description: x.assets ? `Aset atas nama karyawan: ${x.assets}` : "Tidak ada aset tercatat atas nama karyawan.",
    fields: [{ name: "note", label: "Catatan serah terima", kind: "textarea", required: true }],
    save: async (v) => { await post(`/payroll/exits/${enc(x.id)}/handover`, v); return "Serah terima dikonfirmasi."; },
  });

  const severanceForm = (): FormState => ({
    title: "Hitung pesangon", description: "Simulasi; tidak membukukan apa pun.", submitLabel: "Hitung",
    fields: [
      { name: "employeeId", label: "Karyawan", kind: "select", required: true, options: employeeOptions },
      { name: "date", label: "Tanggal keluar", kind: "date", required: true, value: todayIso() },
      { name: "wage", label: "Upah sebulan", kind: "decimal", required: true },
      { name: "multiplier", label: "Pengali pesangon", required: true, hint: "Sesuai alasan PHK dan dasar hukumnya, mis. 1 atau 0.5" },
      { name: "serviceMultiplier", label: "Pengali penghargaan masa kerja", required: true },
    ],
    save: async (v) => { setResult(await post<Severance>("/payroll/severance/calculate", v)); return "Pesangon dihitung."; },
  });

  const accrualForm = (): FormState => ({
    title: "Bukukan cadangan pesangon",
    fields: [
      { name: "branchId", label: "Cabang", kind: "select", required: true, options: hr.user.branches.map((b) => ({ value: b.id, label: b.name })) },
      { name: "period", label: "Masa (tahun-bulan)", required: true, value: todayIso().slice(0, 7) },
      { name: "amount", label: "Nilai akrual", kind: "decimal", required: true },
    ],
    save: async (v) => { await post("/payroll/severance/accruals", v); return "Jurnal cadangan diposting."; },
  });

  return <>
    <Header title={hr.screen.title}>
      <button type="button" className="button" onClick={() => hr.setForm(severanceForm())}>Hitung pesangon</button>
      {tab === "exits" && hr.can("create") && <button type="button" className="button primary" onClick={() => hr.setForm(exitForm())}><Plus size={15} /> Catat keluar</button>}
      {tab === "accruals" && hr.can("post") && <button type="button" className="button primary" onClick={() => hr.setForm(accrualForm())}><Plus size={15} /> Cadangan pesangon</button>}
    </Header>
    <Tabs tabs={[["exits", "Karyawan keluar"], ["accruals", "Cadangan pesangon"]]} value={tab} onChange={setTab} />
    {hr.messages}
    {result && <p className="notice">Masa kerja {result.serviceYears} tahun. Pesangon {result.severanceMonths} bulan Rp{money(result.severance)}; penghargaan {result.serviceMonths} bulan Rp{money(result.servicePay)}; total Rp{money(result.total)}. {result.note}</p>}
    {tab === "exits" ? <Table list={exits} title="Karyawan keluar" icon={DoorOpen} columns={[
      { key: "employeeNumber", label: "Nomor induk", render: (r) => r.employeeNumber },
      { key: "employeeName", label: "Nama", render: (r) => r.employeeName },
      { key: "branchName", label: "Cabang", render: (r) => r.branchName },
      { key: "exitType", label: "Jenis", render: (r) => types[r.exitType] ?? r.exitType },
      { key: "exitDate", label: "Tanggal", render: (r) => showDate(r.exitDate) },
      { key: "reason", label: "Alasan", render: (r) => r.reason },
      { key: "assets", label: "Aset", render: (r) => r.assets || "—" },
      { key: "loanOutstanding", label: "Sisa kasbon", numeric: true, render: (r) => money(r.loanOutstanding) },
      { key: "leaveBalance", label: "Sisa cuti", numeric: true, render: (r) => money(r.leaveBalance) },
      { key: "handoverDone", label: "Serah terima", render: (r) => r.handoverDone ? <Status tone="good">Selesai</Status> : <Status tone="warn">Belum</Status> },
      { key: "actions", label: "Aksi", render: (r) => !r.handoverDone && hr.can("create") ? <button type="button" className="button" onClick={() => hr.setForm(handoverForm(r))}>Konfirmasi</button> : "—" },
    ]} /> : <Table list={accruals} title="Cadangan pesangon" columns={[
      { key: "period", label: "Masa", render: (r) => showPeriod(r.period) },
      { key: "branchName", label: "Cabang", render: (r) => r.branchName },
      { key: "amount", label: "Nilai", numeric: true, render: (r) => money(r.amount) },
    ]} />}
  </>;
}
