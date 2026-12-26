"use client";

import { useState } from "react";
import { Clock, Lock, Plus, Upload } from "lucide-react";
import { DateInput } from "@/components/date-input";
import { Status } from "@/components/table";
import {
  BranchFilter, Denied, Header, StatusText, Table, Tabs, employeeOptions, post, showDate, text, todayIso, useHr, useList,
  type Employee, type FormState,
} from "./shared";

type Attendance = {
  id: string; employeeId: string; employeeNumber: string; employeeName: string; workDate: string; shiftName: string;
  clockIn: string; clockOut: string; status: string; source: string;
};
type Correction = {
  id: string; employeeName: string; workDate: string; oldClockIn: string; oldClockOut: string; oldStatus: string;
  newClockIn: string; newClockOut: string; newStatus: string; reason: string; status: string;
};
type Period = { id: string; branchName: string; startDate: string; endDate: string; status: string; reopenReason: string };
type Shift = { id: string; branchId: string; branchName: string; code: string; name: string; startTime: string; endTime: string; breakMinutes: number; active: boolean };

const attendanceLabels: Record<string, string> = { present: "Hadir", absent: "Tidak hadir", leave: "Cuti", rest_day: "Libur" };
const sourceLabels: Record<string, string> = { manual: "Manual", import: "Impor", correction: "Koreksi" };
const statusOptions = Object.entries(attendanceLabels).map(([value, label]) => ({ value, label }));
const range = (start: string, end: string) => `${start || "—"}–${end || "—"}`;

// Baris CSV: nomor induk, tanggal (YYYY-MM-DD), jam masuk, jam keluar. Pemisah koma atau titik koma.
function parseRows(raw: string) {
  const rows = raw.split(/\r?\n/).map((line) => line.split(/[;,\t]/).map((cell) => cell.trim()))
    .filter((cells) => cells.some(Boolean) && /^\d{4}-\d{2}-\d{2}$/.test(cells[1] ?? ""))
    .map(([employeeNumber, workDate, clockIn = "", clockOut = ""]) => ({ employeeNumber, workDate, clockIn, clockOut }));
  if (!rows.length) throw new Error("Tidak ada baris yang terbaca. Format: nomor induk, YYYY-MM-DD, JJ:MM, JJ:MM.");
  return rows;
}

export function AttendanceScreen({ path }: { path: string }) {
  const hr = useHr(path);
  const [tab, setTab] = useState<"records" | "corrections" | "periods" | "shifts">("records");
  const [branchId, setBranchId] = useState("");
  const [from, setFrom] = useState(() => `${todayIso().slice(0, 8)}01`);
  const [to, setTo] = useState(todayIso);
  const branch = branchId ? `branchId=${encodeURIComponent(branchId)}` : "";
  const on = (name: typeof tab, url: string) => hr.allowed && tab === name ? url : null;
  const records = useList<Attendance>(on("records", `/hr/attendance?from=${from}&to=${to}&${branch}`), hr.revision);
  const corrections = useList<Correction>(on("corrections", `/hr/attendance/corrections?${branch}`), hr.revision);
  const periods = useList<Period>(on("periods", `/hr/attendance/periods?${branch}`), hr.revision);
  const shifts = useList<Shift>(hr.allowed ? "/hr/shifts" : null, hr.revision);
  const employees = useList<Employee>(hr.allowed ? "/hr/employees" : null, hr.revision);

  if (!hr.screen || !hr.allowed) return <Denied />;
  const branchOptions = hr.user.branches.map((b) => ({ value: b.id, label: b.name }));

  const recordForm: FormState = {
    title: "Catat absensi",
    fields: [
      { name: "employeeId", label: "Karyawan", kind: "select", required: true, options: employeeOptions(employees.rows) },
      { name: "workDate", label: "Tanggal", kind: "date", required: true, value: todayIso() },
      { name: "shiftId", label: "Shift", kind: "select", options: (shifts.rows ?? []).filter((s) => s.active).map((s) => ({ value: s.id, label: `${s.name} · ${s.branchName}` })) },
      { name: "status", label: "Status", kind: "select", required: true, value: "present", options: statusOptions },
      { name: "clockIn", label: "Jam masuk (JJ:MM)" },
      { name: "clockOut", label: "Jam keluar (JJ:MM)" },
    ],
    save: async (v) => { await post("/hr/attendance", v); return "Absensi dicatat."; },
  };
  const importForm: FormState = {
    title: "Impor absensi",
    description: "Tempel isi berkas mesin absen: nomor induk, tanggal YYYY-MM-DD, jam masuk, jam keluar. Semua baris masuk atau tidak sama sekali.",
    submitLabel: "Impor",
    fields: [{ name: "csv", label: "Data CSV", kind: "textarea", required: true }],
    save: async (v) => {
      const out = await post<{ imported: number; skipped: number }>("/hr/attendance/import", { rows: parseRows(text(v.csv)) });
      return `${out.imported} baris diimpor, ${out.skipped} sudah ada.`;
    },
  };
  const correctionForm = (r: Attendance): FormState => ({
    title: `Koreksi absensi ${r.employeeName}, ${showDate(r.workDate)}`,
    description: "Berlaku setelah disetujui pengguna lain.",
    submitLabel: "Ajukan",
    fields: [
      { name: "status", label: "Status", kind: "select", required: true, value: r.status, options: statusOptions },
      { name: "clockIn", label: "Jam masuk (JJ:MM)", value: r.clockIn },
      { name: "clockOut", label: "Jam keluar (JJ:MM)", value: r.clockOut },
      { name: "reason", label: "Alasan", kind: "textarea", required: true },
    ],
    save: async (v) => { await post("/hr/attendance/corrections", { ...v, attendanceId: r.id }); return "Koreksi diajukan."; },
  });
  const lockForm: FormState = {
    title: "Kunci periode absensi", submitLabel: "Kunci",
    fields: [
      { name: "branchId", label: "Cabang", kind: "select", required: true, options: branchOptions },
      { name: "startDate", label: "Dari", kind: "date", required: true },
      { name: "endDate", label: "Sampai", kind: "date", required: true },
    ],
    save: async (v) => { await post("/hr/attendance/periods", v); return "Periode dikunci."; },
  };
  const reopenForm = (p: Period): FormState => ({
    title: `Buka periode ${showDate(p.startDate)} – ${showDate(p.endDate)}`, submitLabel: "Buka",
    fields: [{ name: "reason", label: "Alasan", kind: "textarea", required: true }],
    save: async (v) => { await post(`/hr/attendance/periods/${encodeURIComponent(p.id)}/reopen`, v); return "Periode dibuka."; },
  });
  const shiftForm = (s?: Shift): FormState => ({
    title: s ? `Ubah shift ${s.name}` : "Tambah shift",
    fields: [
      ...(s ? [] : [{ name: "branchId", label: "Cabang", kind: "select" as const, required: true, options: branchOptions }]),
      { name: "code", label: "Kode", required: true, value: s?.code },
      { name: "name", label: "Nama", required: true, value: s?.name },
      { name: "startTime", label: "Mulai (JJ:MM)", required: true, value: s?.startTime },
      { name: "endTime", label: "Selesai (JJ:MM)", required: true, value: s?.endTime },
      { name: "breakMinutes", label: "Istirahat (menit)", kind: "integer", value: s?.breakMinutes ?? 60, min: 0 },
      { name: "active", label: "Aktif", kind: "check", value: s?.active ?? true },
    ],
    save: async (v) => {
      await post(s ? `/hr/shifts/${encodeURIComponent(s.id)}` : "/hr/shifts", { ...v, breakMinutes: v.breakMinutes ?? 0 }, s ? "PUT" : "POST");
      return "Shift disimpan.";
    },
  });
  const decide = (id: string, action: "approve" | "reject") =>
    hr.run(() => post(`/hr/attendance/corrections/${encodeURIComponent(id)}/${action}`), action === "approve" ? "Koreksi disetujui." : "Koreksi ditolak.");

  return <>
    <Header title={hr.screen.title}>
      {tab === "records" && hr.can("create") && <>
        <button type="button" className="button" onClick={() => hr.setForm(importForm)}><Upload size={15} /> Impor</button>
        <button type="button" className="button primary" onClick={() => hr.setForm(recordForm)}><Plus size={15} /> Catat absensi</button>
      </>}
      {tab === "periods" && hr.can("post") && <button type="button" className="button primary" onClick={() => hr.setForm(lockForm)}><Lock size={15} /> Kunci periode</button>}
      {tab === "shifts" && hr.can("create") && <button type="button" className="button primary" onClick={() => hr.setForm(shiftForm())}><Plus size={15} /> Tambah shift</button>}
    </Header>
    <Tabs tabs={[["records", "Absensi"], ["corrections", "Koreksi"], ["periods", "Periode"], ["shifts", "Shift"]]} value={tab} onChange={setTab} />
    {hr.messages}
    {tab !== "shifts" && <div className="filters">
      <BranchFilter user={hr.user} value={branchId} onChange={setBranchId} />
      {tab === "records" && <>
        <DateInput aria-label="Dari tanggal" required value={from} onChange={(e) => setFrom(e.target.value)} />
        <DateInput aria-label="Sampai tanggal" required value={to} onChange={(e) => setTo(e.target.value)} />
      </>}
    </div>}
    {tab === "records" && <Table list={records} title="Absensi" icon={Clock} columns={[
      { key: "workDate", label: "Tanggal", render: (r) => showDate(r.workDate) },
      { key: "employeeNumber", label: "Nomor induk", render: (r) => r.employeeNumber },
      { key: "employeeName", label: "Karyawan", render: (r) => r.employeeName },
      { key: "shiftName", label: "Shift", render: (r) => r.shiftName || "—" },
      { key: "clockIn", label: "Masuk", render: (r) => r.clockIn || "—" },
      { key: "clockOut", label: "Keluar", render: (r) => r.clockOut || "—" },
      { key: "status", label: "Status", render: (r) => attendanceLabels[r.status] ?? r.status },
      { key: "source", label: "Sumber", render: (r) => sourceLabels[r.source] ?? r.source },
      { key: "actions", label: "Aksi", render: (r) => hr.can("create") ? <button type="button" className="button" onClick={() => hr.setForm(correctionForm(r))}>Koreksi</button> : "—" },
    ]} />}
    {tab === "corrections" && <Table list={corrections} title="Koreksi absensi" columns={[
      { key: "workDate", label: "Tanggal", render: (r) => showDate(r.workDate) },
      { key: "employeeName", label: "Karyawan", render: (r) => r.employeeName },
      { key: "oldClockIn", label: "Semula", render: (r) => `${attendanceLabels[r.oldStatus]} ${range(r.oldClockIn, r.oldClockOut)}` },
      { key: "newClockIn", label: "Menjadi", render: (r) => `${attendanceLabels[r.newStatus]} ${range(r.newClockIn, r.newClockOut)}` },
      { key: "reason", label: "Alasan", render: (r) => r.reason },
      { key: "status", label: "Status", render: (r) => <StatusText value={r.status} /> },
      { key: "actions", label: "Aksi", render: (r) => r.status === "pending" && hr.canDecide ? <span className="inline-actions">
        <button type="button" className="button" onClick={() => decide(r.id, "approve")}>Setujui</button>
        <button type="button" className="button" onClick={() => decide(r.id, "reject")}>Tolak</button>
      </span> : "—" },
    ]} />}
    {tab === "periods" && <Table list={periods} title="Periode absensi" icon={Lock} hint="Periode yang dikunci tidak bisa diubah dan menjadi dasar payroll." columns={[
      { key: "branchName", label: "Cabang", render: (r) => r.branchName },
      { key: "startDate", label: "Dari", render: (r) => showDate(r.startDate) },
      { key: "endDate", label: "Sampai", render: (r) => showDate(r.endDate) },
      { key: "status", label: "Status", render: (r) => <StatusText value={r.status} /> },
      { key: "reopenReason", label: "Alasan dibuka", render: (r) => r.reopenReason || "—" },
      { key: "actions", label: "Aksi", render: (r) => r.status === "locked" && hr.can("approve") ? <button type="button" className="button" onClick={() => hr.setForm(reopenForm(r))}>Buka</button> : "—" },
    ]} />}
    {tab === "shifts" && <Table list={shifts} title="Shift" columns={[
      { key: "code", label: "Kode", render: (r) => r.code },
      { key: "name", label: "Nama", render: (r) => r.name },
      { key: "branchName", label: "Cabang", render: (r) => r.branchName },
      { key: "startTime", label: "Mulai", render: (r) => r.startTime },
      { key: "endTime", label: "Selesai", render: (r) => r.endTime },
      { key: "breakMinutes", label: "Istirahat (menit)", numeric: true, render: (r) => r.breakMinutes },
      { key: "active", label: "Status", render: (r) => r.active ? <Status tone="good">Aktif</Status> : <Status tone="bad">Nonaktif</Status> },
      { key: "actions", label: "Aksi", render: (r) => hr.can("create") ? <button type="button" className="button" onClick={() => hr.setForm(shiftForm(r))}>Ubah</button> : "—" },
    ]} />}
  </>;
}
