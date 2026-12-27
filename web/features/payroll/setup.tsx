"use client";

import { useState } from "react";
import { Plus, Settings2, Users } from "lucide-react";
import { Status } from "@/components/table";
import { BranchFilter, Denied, Header, Table, Tabs, post, showDate, todayIso, useHr, useList, type FormState } from "@/features/hr/shared";
import { enc, money } from "./shared";

type Setup = {
  id: string; employeeNumber: string; employeeName: string; branchName: string; ptkpStatus: string; taxMethod: string;
  bpjsHealth: boolean; bpjsJht: boolean; bpjsJp: boolean; bpjsJkk: boolean; bpjsJkm: boolean; fixedSalary: string;
};
type Component = {
  id: string; code: string; name: string; kind: string; isBase: boolean; fixed: boolean; taxable: boolean;
  bpjsHealth: boolean; bpjsEmployment: boolean; overtimeBase: boolean; thrBase: boolean; active: boolean;
};
type Salary = { id: string; componentName: string; effectiveFrom: string; amount: string };
type BranchSetting = { id: string; branchName: string; jkkRiskClass: string; prorationMethod: string };
type Config = { id: string; code: string; effectiveFrom: string; basis: string; params: unknown; verified: boolean };

const kinds: Record<string, string> = { earning: "Penghasilan", deduction: "Potongan", pension: "Iuran pensiun" };
const methods: Record<string, string> = { gross: "Gross", gross_up: "Gross-up", net: "Net (ditanggung perusahaan)" };
const risks: Record<string, string> = { very_low: "Sangat rendah", low: "Rendah", medium: "Sedang", high: "Tinggi", very_high: "Sangat tinggi" };
const prorations: Record<string, string> = { working_days: "Hari kerja", calendar_days: "Hari kalender" };
const configNames: Record<string, string> = { pph21: "PPh 21", ter: "Tarif efektif (TER)", bpjs: "BPJS", thr: "THR", severance: "Pesangon" };
const flags = [["isBase", "Gaji pokok"], ["fixed", "Tetap"], ["taxable", "Kena pajak"], ["bpjsHealth", "Dasar BPJS Kesehatan"],
  ["bpjsEmployment", "Dasar BPJS Ketenagakerjaan"], ["overtimeBase", "Dasar lembur"], ["thrBase", "Dasar THR"]] as const;
const options = (map: Record<string, string>) => Object.entries(map).map(([value, label]) => ({ value, label }));

export function PayrollSetupScreen({ path }: { path: string }) {
  const hr = useHr(path);
  const [tab, setTab] = useState<"employees" | "components" | "branches" | "configs">("employees");
  const [branchId, setBranchId] = useState("");
  const [history, setHistory] = useState<Setup | null>(null);
  const employees = useList<Setup>(hr.allowed ? `/payroll/employees${branchId ? `?branchId=${enc(branchId)}` : ""}` : null, hr.revision);
  const components = useList<Component>(hr.allowed ? "/payroll/components" : null, hr.revision);
  const branches = useList<BranchSetting>(hr.allowed ? "/payroll/branch-settings" : null, hr.revision);
  const configs = useList<Config>(hr.allowed ? "/payroll/configs" : null, hr.revision);
  const salaries = useList<Salary>(history ? `/payroll/employees/${enc(history.id)}/salaries` : null, hr.revision);

  if (!hr.screen || !hr.allowed) return <Denied />;

  const componentForm = (c?: Component): FormState => ({
    title: c ? `Ubah ${c.name}` : "Tambah komponen gaji",
    fields: [
      { name: "code", label: "Kode", required: true, value: c?.code },
      { name: "name", label: "Nama", required: true, value: c?.name },
      ...(c ? [] : [{ name: "kind", label: "Jenis", kind: "select" as const, required: true, value: "earning", options: options(kinds) }]),
      ...flags.map(([name, label]) => ({ name, label, kind: "check" as const, value: c?.[name] ?? (name === "fixed" || name === "taxable") })),
      ...(c ? [{ name: "active", label: "Aktif", kind: "check" as const, value: c.active }] : []),
    ],
    save: async (v) => {
      await post(c ? `/payroll/components/${enc(c.id)}` : "/payroll/components", { kind: c?.kind, ...v }, c ? "PUT" : "POST");
      return "Komponen disimpan.";
    },
  });

  const salaryForm = (e: Setup): FormState => ({
    title: `Nilai komponen ${e.employeeName}`, description: "Isi 0 untuk menghentikan komponen. Riwayat tidak bisa diubah.",
    fields: [
      { name: "componentId", label: "Komponen", kind: "select", required: true, options: (components.rows ?? []).filter((c) => c.active).map((c) => ({ value: c.id, label: c.name })) },
      { name: "effectiveFrom", label: "Berlaku sejak", kind: "date", required: true, value: `${todayIso().slice(0, 7)}-01` },
      { name: "amount", label: "Nilai per bulan", kind: "decimal", required: true },
    ],
    save: async (v) => { await post(`/payroll/employees/${enc(e.id)}/salaries`, v); return "Nilai disimpan."; },
  });

  const profileForm = (e: Setup): FormState => ({
    title: `PPh 21 dan BPJS ${e.employeeName}`,
    fields: [
      { name: "taxMethod", label: "Metode PPh 21", kind: "select", required: true, value: e.taxMethod, options: options(methods) },
      { name: "bpjsHealth", label: "BPJS Kesehatan", kind: "check", value: e.bpjsHealth },
      { name: "bpjsJht", label: "Jaminan Hari Tua", kind: "check", value: e.bpjsJht },
      { name: "bpjsJp", label: "Jaminan Pensiun", kind: "check", value: e.bpjsJp },
      { name: "bpjsJkk", label: "Jaminan Kecelakaan Kerja", kind: "check", value: e.bpjsJkk },
      { name: "bpjsJkm", label: "Jaminan Kematian", kind: "check", value: e.bpjsJkm },
    ],
    save: async (v) => { await post(`/payroll/employees/${enc(e.id)}/profile`, v, "PUT"); return "Pengaturan disimpan."; },
  });

  const openingForm = (e: Setup): FormState => ({
    title: `Saldo awal pajak ${e.employeeName}`, description: "Penghasilan dan PPh 21 tahun berjalan yang dibayar sebelum memakai sistem ini.",
    fields: [
      { name: "taxYear", label: "Tahun pajak", kind: "integer", required: true, value: Number(todayIso().slice(0, 4)) },
      { name: "throughMonth", label: "Sampai bulan ke-", kind: "integer", required: true, min: 1, max: 11 },
      { name: "gross", label: "Penghasilan bruto", kind: "decimal", required: true },
      { name: "pension", label: "Iuran pensiun dan JHT karyawan", kind: "decimal", required: true },
      { name: "tax", label: "PPh 21 dipotong", kind: "decimal", required: true },
    ],
    save: async (v) => { await post(`/payroll/employees/${enc(e.id)}/opening`, v, "PUT"); return "Saldo awal disimpan."; },
  });

  const branchForm = (b: BranchSetting): FormState => ({
    title: `Pengaturan ${b.branchName}`,
    fields: [
      { name: "jkkRiskClass", label: "Tingkat risiko JKK", kind: "select", value: b.jkkRiskClass, options: options(risks) },
      { name: "prorationMethod", label: "Metode prorata", kind: "select", value: b.prorationMethod, options: options(prorations) },
    ],
    save: async (v) => { await post(`/payroll/branch-settings/${enc(b.id)}`, v, "PUT"); return "Pengaturan cabang disimpan."; },
  });

  // Versi baru disalin dari yang lama, lalu angkanya disesuaikan dengan dasar hukum terbaru.
  const configForm = (c: Config): FormState => ({
    title: `Versi baru ${configNames[c.code] ?? c.code}`,
    fields: [
      { name: "effectiveFrom", label: "Berlaku sejak", kind: "date", required: true },
      { name: "basis", label: "Dasar hukum dan sumber angka", kind: "textarea", required: true },
      { name: "params", label: "Parameter (JSON)", kind: "textarea", required: true, value: JSON.stringify(c.params, null, 1) },
    ],
    save: async (v) => {
      let params: unknown;
      try { params = JSON.parse(String(v.params)); } catch { throw new Error("Parameter bukan JSON yang valid."); }
      await post("/payroll/configs", { ...v, code: c.code, params });
      return "Versi konfigurasi disimpan.";
    },
  });

  const yes = (on: boolean) => (on ? "Ya" : "—");

  return <>
    <Header title={hr.screen.title}>
      {tab === "components" && hr.can("create") && <button type="button" className="button primary" onClick={() => hr.setForm(componentForm())}><Plus size={15} /> Tambah komponen</button>}
    </Header>
    <Tabs tabs={[["employees", "Karyawan"], ["components", "Komponen"], ["branches", "Cabang"], ["configs", "Tarif"]]} value={tab} onChange={setTab} />
    {hr.messages}
    {tab === "employees" && <>
      <div className="filters"><BranchFilter user={hr.user} value={branchId} onChange={setBranchId} /></div>
      <Table list={employees} title="Karyawan" icon={Users} columns={[
        { key: "employeeNumber", label: "Nomor induk", render: (r) => r.employeeNumber },
        { key: "employeeName", label: "Nama", render: (r) => r.employeeName },
        { key: "branchName", label: "Cabang", render: (r) => r.branchName },
        { key: "ptkpStatus", label: "PTKP", render: (r) => r.ptkpStatus || "—" },
        { key: "taxMethod", label: "PPh 21", render: (r) => methods[r.taxMethod] ?? r.taxMethod },
        { key: "bpjsHealth", label: "BPJS", render: (r) => [r.bpjsHealth, r.bpjsJht, r.bpjsJp, r.bpjsJkk, r.bpjsJkm].some(Boolean)
          ? <Status tone="good">Aktif</Status> : <Status tone="warn">Periksa pengaturan BPJS</Status> },
        { key: "fixedSalary", label: "Penghasilan tetap", numeric: true, render: (r) => money(r.fixedSalary) },
        { key: "actions", label: "Aksi", render: (r) => <span className="inline-actions">
          {hr.can("create") && <>
            <button type="button" className="button" onClick={() => hr.setForm(salaryForm(r))}>Gaji</button>
            <button type="button" className="button" onClick={() => hr.setForm(profileForm(r))}>PPh/BPJS</button>
            <button type="button" className="button" onClick={() => hr.setForm(openingForm(r))}>Saldo awal</button>
          </>}
          <button type="button" className="button" onClick={() => setHistory(r)}>Riwayat</button>
        </span> },
      ]} />
      {history && <>
        <div className="page-section"><h2>Riwayat gaji {history.employeeName}</h2>
          <button type="button" className="button" onClick={() => setHistory(null)}>Tutup riwayat</button></div>
        <Table list={salaries} title="Riwayat gaji" columns={[
          { key: "effectiveFrom", label: "Berlaku", render: (r) => showDate(r.effectiveFrom) },
          { key: "componentName", label: "Komponen", render: (r) => r.componentName },
          { key: "amount", label: "Nilai", numeric: true, render: (r) => money(r.amount) },
        ]} />
      </>}
    </>}
    {tab === "components" && <Table list={components} title="Komponen" icon={Settings2} columns={[
      { key: "code", label: "Kode", render: (r) => r.code },
      { key: "name", label: "Nama", render: (r) => r.name },
      { key: "kind", label: "Jenis", render: (r) => kinds[r.kind] ?? r.kind },
      ...flags.map(([key, label]) => ({ key, label, render: (r: Component) => yes(r[key]) })),
      { key: "active", label: "Status", render: (r) => r.active ? <Status tone="good">Aktif</Status> : <Status tone="bad">Nonaktif</Status> },
      { key: "actions", label: "Aksi", render: (r) => hr.can("create") ? <button type="button" className="button" onClick={() => hr.setForm(componentForm(r))}>Ubah</button> : "—" },
    ]} />}
    {tab === "branches" && <Table list={branches} title="Cabang" columns={[
      { key: "branchName", label: "Cabang", render: (r) => r.branchName },
      { key: "jkkRiskClass", label: "Risiko JKK", render: (r) => risks[r.jkkRiskClass] ?? "Belum diatur" },
      { key: "prorationMethod", label: "Prorata", render: (r) => prorations[r.prorationMethod] ?? "Belum diatur" },
      { key: "actions", label: "Aksi", render: (r) => hr.can("create") ? <button type="button" className="button" onClick={() => hr.setForm(branchForm(r))}>Atur</button> : "—" },
    ]} />}
    {tab === "configs" && <Table list={configs} title="Tarif" columns={[
      { key: "code", label: "Jenis", render: (r) => configNames[r.code] ?? r.code },
      { key: "effectiveFrom", label: "Berlaku", render: (r) => showDate(r.effectiveFrom) },
      { key: "basis", label: "Sumber", render: (r) => r.basis },
      { key: "verified", label: "Verifikasi", render: (r) => r.verified ? <Status tone="good">Terverifikasi</Status> : <Status tone="warn">Belum</Status> },
      { key: "actions", label: "Aksi", render: (r) => hr.can("approve") ? <button type="button" className="button" onClick={() => hr.setForm(configForm(r))}>Versi baru</button> : "—" },
    ]} />}
  </>;
}
