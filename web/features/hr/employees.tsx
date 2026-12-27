"use client";

import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { useEffect } from "react";
import { DetailLayout, DetailSection } from "@/components/detail-layout";

import { useState } from "react";
import { Building2, Plus, Users } from "lucide-react";
import { ExportButton } from "@/components/export-button";
import type { Field } from "@/components/document-form";
import { Status } from "@/components/table";
import { api } from "@/lib/api";
import {
  BranchFilter, Denied, Header, Table, Tabs, employeeOptions, post, religionOptions, showDate, text, todayIso, useHr, useList,
  type Employee, type FormState,
} from "./shared";

type Department = { id: string; code: string; name: string; parentId: string; parentName: string; active: boolean };
type Change = {
  id: string; changeType: string; effectiveDate: string; fromBranchName: string; toBranchName: string;
  fromDepartmentName: string; toDepartmentName: string; fromPosition: string; toPosition: string; reason: string;
};
const changeLabels: Record<string, string> = { hire: "Masuk", transfer: "Mutasi", promotion: "Promosi", demotion: "Demosi", other: "Lainnya" };
const ptkp = ["TK/0", "TK/1", "TK/2", "TK/3", "K/0", "K/1", "K/2", "K/3", "K/I/0", "K/I/1", "K/I/2", "K/I/3"];
const weekdays = ["Senin", "Selasa", "Rabu", "Kamis", "Jumat", "Sabtu"];

export function EmployeesScreen({ path }: { path: string }) {
  const hr = useHr(path);
  const documentId = useSearchParams().get("document");
  const [employeeDetail, setEmployeeDetail] = useState<{ id: string; data?: Employee; error?: string }>();
  useEffect(() => {
    if (!documentId || !hr.allowed) return;
    const controller = new AbortController();
    api<{ data: Employee }>(`/hr/employees/${encodeURIComponent(documentId)}`, { signal: controller.signal })
      .then(({ data }) => { if (!controller.signal.aborted) setEmployeeDetail({ id: documentId, data }); })
      .catch((error: Error) => { if (!controller.signal.aborted) setEmployeeDetail({ id: documentId, error: error.message }); });
    return () => controller.abort();
  }, [documentId, hr.allowed, hr.revision]);
  const [tab, setTab] = useState<"employees" | "departments">("employees");
  const [branchId, setBranchId] = useState("");
  const [history, setHistory] = useState<Employee | null>(null);
  const employees = useList<Employee>(hr.allowed ? `/hr/employees${branchId ? `?branchId=${encodeURIComponent(branchId)}` : ""}` : null, hr.revision);
  const departments = useList<Department>(hr.allowed ? "/hr/departments" : null, hr.revision);
  const selectedId = documentId || history?.id;
  const changes = useList<Change>(selectedId && hr.allowed ? `/hr/employees/${encodeURIComponent(selectedId)}/changes` : null, hr.revision);

  if (!hr.screen || !hr.allowed) return <Denied />;
  const departmentOptions = (departments.rows ?? []).filter((d) => d.active).map((d) => ({ value: d.id, label: d.name }));
  const branchOptions = hr.user.branches.map((b) => ({ value: b.id, label: b.name }));

  function employeeForm(e?: Employee): FormState {
    const s = e?.sensitive;
    const fields: Field[] = [
      { name: "employeeNumber", label: "Nomor induk", required: true, value: e?.employeeNumber },
      { name: "fullName", label: "Nama lengkap", required: true, value: e?.fullName },
      ...(e ? [] : [
        { name: "branchId", label: "Cabang", kind: "select" as const, required: true, options: branchOptions },
        { name: "departmentId", label: "Departemen", kind: "select" as const, options: departmentOptions },
        { name: "position", label: "Jabatan" },
      ]),
      { name: "managerId", label: "Atasan", kind: "select", value: e?.managerId, options: employeeOptions(employees.rows).filter((o) => o.value !== e?.id) },
      { name: "joinDate", label: "Tanggal masuk", kind: "date", required: true, value: e?.joinDate },
      { name: "endDate", label: "Tanggal keluar", kind: "date", value: e?.endDate },
      { name: "workDaysPerWeek", label: "Hari kerja per minggu", kind: "select", required: true, value: String(e?.workDaysPerWeek ?? 5), options: [{ value: "5", label: "5 hari" }, { value: "6", label: "6 hari" }] },
      { name: "shortestWeekday", label: "Hari kerja terpendek (6 hari)", kind: "select", value: e?.shortestWeekday ? String(e.shortestWeekday) : "", options: weekdays.map((label, i) => ({ value: String(i + 1), label })) },
      { name: "ptkpStatus", label: "Status PTKP", kind: "select", value: e?.ptkpStatus, options: ptkp.map((v) => ({ value: v, label: v })) },
      { name: "userEmail", label: "Email akun pengguna", kind: "email", value: e?.userEmail, hint: "Agar karyawan bisa menyetujui lemburnya sendiri." },
      { name: "nik", label: "NIK", value: s?.nik },
      { name: "npwp", label: "NPWP", value: s?.npwp },
      { name: "bankName", label: "Bank", value: s?.bankName },
      { name: "bankAccount", label: "Nomor rekening", value: s?.bankAccount },
      { name: "bankHolder", label: "Nama pemilik rekening", value: s?.bankHolder },
      { name: "religion", label: "Agama", kind: "select", options: religionOptions, value: s?.religion?.toLocaleLowerCase("id"), hint: "Untuk jadwal THR." },
    ];
    return {
      title: e ? `Ubah ${e.fullName}` : "Tambah karyawan", fields,
      save: async (v) => {
        const { nik, npwp, bankName, bankAccount, bankHolder, religion, ...rest } = v;
        await post(e ? `/hr/employees/${encodeURIComponent(e.id)}` : "/hr/employees", {
          ...rest, workDaysPerWeek: Number(v.workDaysPerWeek), shortestWeekday: Number(v.shortestWeekday || 0), version: e?.version,
          sensitive: { nik, npwp, bankName, bankAccount, bankHolder, religion },
        }, e ? "PUT" : "POST");
        return "Data karyawan disimpan.";
      },
    };
  }

  const changeForm = (e: Employee): FormState => ({
    title: `Mutasi atau promosi ${e.fullName}`,
    fields: [
      { name: "changeType", label: "Jenis", kind: "select", required: true, options: Object.entries(changeLabels).filter(([k]) => k !== "hire").map(([value, label]) => ({ value, label })) },
      { name: "effectiveDate", label: "Berlaku", kind: "date", required: true, value: todayIso() },
      { name: "branchId", label: "Cabang baru", kind: "select", value: e.branchId, options: branchOptions },
      { name: "departmentId", label: "Departemen baru", kind: "select", value: e.departmentId, options: departmentOptions },
      { name: "position", label: "Jabatan baru", value: e.position },
      { name: "reason", label: "Alasan", kind: "textarea" },
    ],
    save: async (v) => { await post(`/hr/employees/${encodeURIComponent(e.id)}/changes`, v); return "Perubahan dicatat."; },
  });

  const departmentForm = (d?: Department): FormState => ({
    title: d ? `Ubah ${d.name}` : "Tambah departemen",
    fields: [
      { name: "code", label: "Kode", required: true, value: d?.code },
      { name: "name", label: "Nama", required: true, value: d?.name },
      { name: "parentId", label: "Induk", kind: "select", value: d?.parentId, options: (departments.rows ?? []).filter((x) => x.id !== d?.id).map((x) => ({ value: x.id, label: x.name })) },
      { name: "active", label: "Aktif", kind: "check", value: d?.active ?? true },
    ],
    save: async (v) => {
      await post(d ? `/hr/departments/${encodeURIComponent(d.id)}` : "/hr/departments", { ...v, code: text(v.code) }, d ? "PUT" : "POST");
      return "Departemen disimpan.";
    },
  });

  const detail = (id: string) => api<{ data: Employee }>(`/hr/employees/${encodeURIComponent(id)}`).then((r) => r.data);

  if (documentId) {
    const result = employeeDetail?.id === documentId ? employeeDetail : undefined;
    const employee = result?.data;
    if (!employee) return <><Header title="Karyawan"><Link className="button" href={path}>Kembali</Link></Header>
      <p className="notice" role={result?.error ? "alert" : "status"}>{result?.error || "Memuat karyawan…"}</p></>;
    return <DetailLayout list={{ label: "Karyawan", href: path }} title={employee.fullName}
      identity={{ entity: "hr_employee", id: employee.id, branchId: employee.branchId }}
      status={<Status tone={employee.active ? "good" : "bad"}>{employee.active ? "Aktif" : "Keluar"}</Status>}
      reload={() => void detail(employee.id).then((data) => setEmployeeDetail({ id: employee.id, data }),
        (error: Error) => setEmployeeDetail({ id: employee.id, error: error.message }))}
      actions={hr.can("create") && <button type="button" onClick={() => hr.setForm(changeForm(employee))}>Mutasi</button>}
      primary={hr.can("create") && <button type="button" className="button primary" onClick={() => hr.setForm(employeeForm(employee))}>Ubah</button>}
      tabs={[{ label: "Mutasi", content: <Table list={changes} title="Riwayat jabatan" columns={[
          { key: "effectiveDate", label: "Berlaku", render: (r) => showDate(r.effectiveDate) },
          { key: "changeType", label: "Jenis", render: (r) => changeLabels[r.changeType] ?? r.changeType },
          { key: "toBranchName", label: "Cabang", render: (r) => r.toBranchName },
          { key: "toDepartmentName", label: "Departemen", render: (r) => r.toDepartmentName || "—" },
          { key: "toPosition", label: "Jabatan", render: (r) => r.toPosition || "—" },
          { key: "reason", label: "Alasan", render: (r) => r.reason || "—" },
        ]} /> }]}>
      {hr.messages}
      <DetailSection title="Identitas"><dl className="detail-grid">
        <div><dt>Nomor induk</dt><dd>{employee.employeeNumber}</dd></div>
        <div><dt>Nama</dt><dd>{employee.fullName}</dd></div>
        <div><dt>Masuk</dt><dd>{showDate(employee.joinDate)}</dd></div>
        <div><dt>Keluar</dt><dd>{showDate(employee.endDate)}</dd></div>
      </dl></DetailSection>
      <DetailSection title="Penempatan"><dl className="detail-grid">
        <div><dt>Cabang</dt><dd>{employee.branchName}</dd></div>
        <div><dt>Departemen</dt><dd>{employee.departmentName || "—"}</dd></div>
        <div><dt>Jabatan</dt><dd>{employee.position || "—"}</dd></div>
        <div><dt>Atasan</dt><dd>{employee.managerName || "—"}</dd></div>
      </dl></DetailSection>
    </DetailLayout>;
  }

  return <>
    <Header title={hr.screen.title}>
      {tab === "employees" && <ExportButton entity="employees" filters={branchId ? new URLSearchParams({ branchId }) : undefined} />}
      {hr.can("create") && <button type="button" className="button primary" onClick={() => hr.setForm(tab === "employees" ? employeeForm() : departmentForm())}>
        <Plus size={15} /> {tab === "employees" ? "Tambah karyawan" : "Tambah departemen"}
      </button>}
    </Header>
    <Tabs tabs={[["employees", "Karyawan"], ["departments", "Departemen"]]} value={tab} onChange={setTab} />
    {hr.messages}
    {tab === "employees" ? <>
      <div className="filters"><BranchFilter user={hr.user} value={branchId} onChange={setBranchId} /></div>
      <Table list={employees} title="Karyawan" icon={Users} columns={[
        { key: "employeeNumber", label: "Nomor induk", render: (r) => <Link className="cell-action" href={`${path}?document=${encodeURIComponent(r.id)}`}>{r.employeeNumber}</Link> },
        { key: "fullName", label: "Nama", render: (r) => r.fullName },
        { key: "branchName", label: "Cabang", render: (r) => r.branchName },
        { key: "departmentName", label: "Departemen", render: (r) => r.departmentName || "—" },
        { key: "position", label: "Jabatan", render: (r) => r.position || "—" },
        { key: "managerName", label: "Atasan", render: (r) => r.managerName || "—" },
        { key: "joinDate", label: "Masuk", render: (r) => showDate(r.joinDate) },
        { key: "active", label: "Status", render: (r) => r.active ? <Status tone="good">Aktif</Status> : <Status tone="bad">Keluar</Status> },
        { key: "actions", label: "Aksi", render: (r) => <span className="inline-actions">
          {hr.can("create") && <>
            <button type="button" className="button" onClick={() => hr.open(async () => employeeForm(await detail(r.id)))}>Ubah</button>
            <button type="button" className="button" onClick={() => hr.setForm(changeForm(r))}>Mutasi</button>
          </>}
          <button type="button" className="button" onClick={() => setHistory(r)}>Riwayat</button>
        </span> },
      ]} />
      {history && <>
        <div className="page-section"><h2>Riwayat {history.fullName}</h2>
          <button type="button" className="button" onClick={() => setHistory(null)}>Tutup riwayat</button></div>
        <Table list={changes} title="Riwayat jabatan" columns={[
          { key: "effectiveDate", label: "Berlaku", render: (r) => showDate(r.effectiveDate) },
          { key: "changeType", label: "Jenis", render: (r) => changeLabels[r.changeType] ?? r.changeType },
          { key: "toBranchName", label: "Cabang", render: (r) => r.toBranchName },
          { key: "toDepartmentName", label: "Departemen", render: (r) => r.toDepartmentName || "—" },
          { key: "toPosition", label: "Jabatan", render: (r) => r.toPosition || "—" },
          { key: "reason", label: "Alasan", render: (r) => r.reason || "—" },
        ]} />
      </>}
    </> : <Table list={departments} title="Departemen" icon={Building2} columns={[
      { key: "code", label: "Kode", render: (r) => r.code },
      { key: "name", label: "Nama", render: (r) => r.name },
      { key: "parentName", label: "Induk", render: (r) => r.parentName || "—" },
      { key: "active", label: "Status", render: (r) => r.active ? <Status tone="good">Aktif</Status> : <Status tone="bad">Nonaktif</Status> },
      { key: "actions", label: "Aksi", render: (r) => hr.can("create") ? <button type="button" className="button" onClick={() => hr.setForm(departmentForm(r))}>Ubah</button> : "—" },
    ]} />}
  </>;
}
