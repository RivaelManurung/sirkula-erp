"use client";

import { useState } from "react";
import { FileSignature, Plus } from "lucide-react";
import { ActionMenu } from "@/components/action-menu";
import { Status } from "@/components/table";
import { Select } from "@/components/select";
import { formatDecimal } from "@/lib/decimal";
import {
  Denied, Header, Table, employeeOptions, post, showDate, todayIso, useHr, useList,
  type Employee, type FormState,
} from "./shared";

type Contract = {
  id: string; employeeId: string; employeeName: string; branchName: string; contractNumber: string; contractType: string;
  startDate: string; endDate: string; probationEndDate: string; registeredAt: string; endedAt: string; extensionCount: number;
  daysLeft: number | null; notifyBy: string; registerDeadline: string;
};

export function ContractsScreen({ path }: { path: string }) {
  const hr = useHr(path);
  const [within, setWithin] = useState("");
  const [estimate, setEstimate] = useState("");
  const contracts = useList<Contract>(hr.allowed ? `/hr/contracts${within ? `?endingWithinDays=${within}` : ""}` : null, hr.revision);
  const employees = useList<Employee>(hr.allowed ? "/hr/employees" : null, hr.revision);

  if (!hr.screen || !hr.allowed) return <Denied />;

  const createForm: FormState = {
    title: "Tambah kontrak",
    description: "PKWT tanpa masa percobaan; PKWTT tanpa tanggal berakhir.",
    fields: [
      { name: "employeeId", label: "Karyawan", kind: "select", required: true, options: employeeOptions(employees.rows) },
      { name: "contractNumber", label: "Nomor kontrak", required: true },
      { name: "contractType", label: "Jenis", kind: "select", required: true, options: [{ value: "pkwt", label: "PKWT" }, { value: "pkwtt", label: "PKWTT" }] },
      { name: "startDate", label: "Mulai", kind: "date", required: true },
      { name: "endDate", label: "Berakhir (PKWT)", kind: "date" },
      { name: "probationEndDate", label: "Akhir masa percobaan (PKWTT)", kind: "date" },
    ],
    save: async (v) => { await post("/hr/contracts", v); return "Kontrak disimpan."; },
  };
  const action = (c: Contract, kind: "extensions" | "register" | "end"): FormState => ({
    title: `${{ extensions: "Perpanjang", register: "Catat pendaftaran", end: "Akhiri" }[kind]} ${c.contractNumber}`,
    fields: kind === "extensions" ? [{ name: "endDate", label: "Tanggal berakhir baru", kind: "date", required: true }]
      : [{ name: "date", label: "Tanggal", kind: "date", required: true, value: todayIso() },
        ...(kind === "end" ? [{ name: "reason", label: "Alasan", kind: "textarea" as const, required: true }] : [])],
    save: async (v) => { await post(`/hr/contracts/${encodeURIComponent(c.id)}/${kind}`, v); return "Kontrak diperbarui."; },
  });
  const compensation = (c: Contract): FormState => ({
    title: `Perkiraan kompensasi ${c.contractNumber}`,
    description: "Upah tidak disimpan. Aturan belum diverifikasi.",
    submitLabel: "Hitung",
    fields: [{ name: "monthlyWage", label: "Upah sebulan", kind: "decimal", required: true }],
    save: async (v) => {
      const out = await post<{ months: number; amount: string }>(`/hr/contracts/${encodeURIComponent(c.id)}/compensation`, { monthlyWage: v.monthlyWage });
      setEstimate(`Kompensasi ${c.employeeName}: Rp${formatDecimal(out.amount)} untuk ${out.months} bulan masa kerja.`);
      return "";
    },
  });

  return <>
    <Header title={hr.screen.title}>
      {hr.can("create") && <button type="button" className="button primary" onClick={() => hr.setForm(createForm)}><Plus size={15} /> Tambah kontrak</button>}
    </Header>
    <div className="filters">
      <Select aria-label="Pengingat" value={within} onChange={(e) => setWithin(e.target.value)}>
        <option value="">Semua kontrak</option>
        <option value="7">Berakhir ≤ 7 hari</option>
        <option value="30">Berakhir ≤ 30 hari</option>
        <option value="90">Berakhir ≤ 90 hari</option>
      </Select>
    </div>
    {hr.messages}
    {estimate && <p className="notice" role="status">{estimate}</p>}
    <Table list={contracts} title="Kontrak" icon={FileSignature} columns={[
      { key: "contractNumber", label: "Nomor", nowrap: true, render: (r) => r.contractNumber },
      { key: "employeeName", label: "Karyawan", render: (r) => r.employeeName },
      { key: "branchName", label: "Cabang", render: (r) => r.branchName },
      { key: "contractType", label: "Jenis", render: (r) => r.contractType.toUpperCase() },
      { key: "startDate", label: "Mulai", render: (r) => showDate(r.startDate) },
      { key: "endDate", label: "Berakhir", render: (r) => showDate(r.endedAt || r.endDate) },
      { key: "extensionCount", label: "Perpj.", numeric: true, render: (r) => r.contractType === "pkwt" ? r.extensionCount : "—" },
      { key: "daysLeft", label: "Sisa hari", numeric: true, render: (r) => r.daysLeft ?? "—" },
      { key: "notifyBy", label: "Batas info", render: (r) => showDate(r.notifyBy) },
      { key: "registeredAt", label: "Dicatat", render: (r) => r.registeredAt ? showDate(r.registeredAt) : r.registerDeadline ? r.registerDeadline < todayIso() ? <Status tone="bad">Terlambat · {showDate(r.registerDeadline)}</Status> : `Batas ${showDate(r.registerDeadline)}` : "—" },
      { key: "actions", label: "Aksi", render: (r) => (r.contractType === "pkwt" || (hr.can("cancel") && !r.endedAt)) && <ActionMenu label="Aksi">
        {hr.can("create") && r.contractType === "pkwt" && !r.endedAt && <button type="button" className="button" onClick={() => hr.setForm(action(r, "extensions"))}>Perpanjang</button>}
        {hr.can("create") && r.contractType === "pkwt" && !r.registeredAt && <button type="button" className="button" onClick={() => hr.setForm(action(r, "register"))}>Catat</button>}
        {r.contractType === "pkwt" && <button type="button" className="button" onClick={() => hr.setForm(compensation(r))}>Kompensasi</button>}
        {hr.can("cancel") && !r.endedAt && <button type="button" className="button" onClick={() => hr.setForm(action(r, "end"))}>Akhiri</button>}
      </ActionMenu> },
    ]} />
  </>;
}
