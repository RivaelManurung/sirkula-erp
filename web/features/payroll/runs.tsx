"use client";

import { useState } from "react";
import { Banknote, CalendarDays, Plus } from "lucide-react";
import { Status } from "@/components/table";
import { compareDecimal, subDecimal, sumDecimals } from "@/lib/decimal";
import { has } from "@/lib/api";
import { BranchFilter, Denied, Header, Table, Tabs, post, religionOptions, showDate, todayIso, useHr, useList, type FormState } from "@/features/hr/shared";
import { enc, money, runTypeLabels, showPeriod } from "./shared";

type Run = {
  id: string; number: string; branchId: string; branchName: string; runType: string; period: string; postingDate: string;
  holidayName: string; status: string; paidDate: string; employeeCount: number;
  gross: string; tax: string; bpjsEmployee: string; bpjsEmployer: string; deductions: string; net: string;
};
type Line = {
  id: string; employeeId: string; employeeNumber: string; employeeName: string; earnings: string; taxAllowance: string; tax: string;
  bpjsEmployee: string; bpjsEmployer: string; otherDeductions: string; loanDeduction: string; net: string;
  previousNet: string; difference: string; lastPeriod: boolean;
};
type Detail = Run & { lines: Line[]; missing: string[]; latePenalty: string };
type Holiday = { id: string; name: string; holidayDate: string; religions: string[] };
type Reminder = { id: string; name: string; holidayDate: string; dueDate: string; branchName: string; status: string; late: boolean };
type Exit = { id: string; employeeNumber: string; employeeName: string; branchId: string; exitDate: string };
type Component = { id: string; name: string; active: boolean };
type PayrollProfile = { id: string; bpjsHealth: boolean; bpjsJht: boolean; bpjsJp: boolean; bpjsJkk: boolean; bpjsJkm: boolean };
type Loan = { id: string; employeeId: string; outstanding: string };
type BankAccount = { id: string; branchId: string; name: string; active?: boolean };

const statuses: Record<string, [string, ("good" | "bad" | "warn")?]> = {
  draft: ["Draf"], calculated: ["Dihitung", "warn"], approved: ["Disetujui", "warn"], locked: ["Terkunci", "warn"],
  posted: ["Diposting", "good"], paid: ["Dibayar", "good"], reversed: ["Dibalik", "bad"], cancelled: ["Dibatalkan", "bad"], none: ["Belum dibuat", "bad"],
};
const state = (value: string) => <Status tone={statuses[value]?.[1]}>{statuses[value]?.[0] ?? value}</Status>;

export function PayrollRunsScreen({ path }: { path: string }) {
  const hr = useHr(path);
  const [tab, setTab] = useState<"runs" | "thr">("runs");
  const [branchId, setBranchId] = useState("");
  const [selected, setSelected] = useState("");
  const viewer = has(hr.user, ["hr_payroll:view", "hr_payroll:create", "hr_payroll:approve", "hr_payroll:post"]);
  const runs = useList<Run>(viewer ? `/payroll/runs${branchId ? `?branchId=${enc(branchId)}` : ""}` : null, hr.revision);
  const holidays = useList<Holiday>(hr.allowed ? "/payroll/thr/holidays" : null, hr.revision);
  const reminders = useList<Reminder>(hr.allowed ? "/payroll/thr/reminders" : null, hr.revision);
  const exits = useList<Exit>(hr.allowed ? "/payroll/exits" : null, hr.revision);
  // Rincian satu run berupa objek, bukan daftar.
  const detail = useList<Detail>(selected ? `/payroll/runs/${enc(selected)}` : null, hr.revision).rows as unknown as Detail | undefined;
  const current = detail && !Array.isArray(detail) && detail.id === selected ? detail : undefined;

  const profiles = useList<PayrollProfile>(hr.allowed && current?.lines?.length ? `/payroll/employees?branchId=${enc(current.branchId)}` : null, hr.revision);
  const loans = useList<Loan>(hr.allowed && current?.runType === "final" ? `/payroll/loans?branchId=${enc(current.branchId)}` : null, hr.revision);
  if (!hr.screen || !viewer) return <Denied />;
  const withoutBpjs = (current?.lines ?? []).filter((line) => {
    const profile = profiles.rows?.find((entry) => entry.id === line.employeeId);
    return profile && ![profile.bpjsHealth, profile.bpjsJht, profile.bpjsJp, profile.bpjsJkk, profile.bpjsJkm].some(Boolean);
  });
  const finalLoanBalances = current?.runType === "final" ? (current.lines ?? []).flatMap((line) => {
    const balance = sumDecimals((loans.rows ?? []).filter((loan) => loan.employeeId === line.employeeId).map((loan) => loan.outstanding));
    const remaining = ["calculated", "approved", "locked"].includes(current.status) ? subDecimal(balance, line.loanDeduction) : balance;
    return compareDecimal(remaining, "0") > 0 ? [`${line.employeeName}: Rp${money(remaining)}`] : [];
  }) : [];
  const branchOptions = hr.user.branches.map((b) => ({ value: b.id, label: b.name }));

  const runForm = (): FormState => ({
    title: "Buat payroll",
    fields: [
      { name: "runType", label: "Jenis", kind: "select", required: true, value: "regular", options: Object.entries(runTypeLabels).map(([value, label]) => ({ value, label })) },
      { name: "branchId", label: "Cabang", kind: "select", required: true, options: branchOptions },
      { name: "period", label: "Masa payroll", kind: "month", required: true, value: todayIso().slice(0, 7) },
      { name: "postingDate", label: "Tanggal jurnal", kind: "date", hint: "Kosongkan untuk akhir bulan." },
      { name: "thrHolidayId", label: "Hari raya THR", kind: "select", options: (holidays.rows ?? []).map((h) => ({ value: h.id, label: `${h.name} · ${showDate(h.holidayDate)}` })) },
      { name: "exitId", label: "Karyawan keluar", hint: "Khusus penyelesaian akhir.", kind: "select", options: (exits.rows ?? []).map((x) => ({ value: x.id, label: `${x.employeeNumber} · ${x.employeeName}` })) },
    ],
    save: async (v) => { const made = await post<{ id: string }>("/payroll/runs", v); setSelected(made.id); return "Payroll dibuat."; },
  });

  const holidayForm = (): FormState => ({
    title: "Tambah jadwal THR",
    fields: [
      { name: "name", label: "Hari raya", required: true },
      { name: "holidayDate", label: "Tanggal", kind: "date", required: true },
      { name: "religions", label: "Agama penerima", kind: "multi", options: religionOptions },
    ],
    save: async (v) => { if (!Array.isArray(v.religions) || !v.religions.length) throw new Error("Pilih setidaknya satu agama penerima."); await post("/payroll/thr/holidays", v); return "Jadwal THR disimpan."; },
  });

  const act = (run: Run, action: string, message: string, body?: unknown) => hr.run(() => post(`/payroll/runs/${enc(run.id)}/${action}`, body), message);

  const reasonForm = (run: Run, action: "reopen" | "cancel" | "reverse", title: string): FormState => ({
    title: `${title} ${run.number}`,
    fields: [
      { name: "reason", label: "Alasan", kind: "textarea", required: true },
      ...(action === "reverse" ? [{ name: "date", label: "Tanggal jurnal balik", kind: "date" as const, required: true, value: todayIso() }] : []),
    ],
    save: async (v) => { await post(`/payroll/runs/${enc(run.id)}/${action}`, v); return "Tersimpan."; },
  });

  const payForm = (run: Run): Promise<FormState> => post<BankAccount[]>("/bank-accounts", undefined, "GET").then((accounts) => ({
    title: `Bayar ${run.number}`,
    description: `Total dibayar Rp${money(run.net)}.`,
    fields: [
      { name: "bankAccountId", label: "Rekening kas/bank", kind: "select", required: true, options: accounts.filter((a) => a.branchId === run.branchId && a.active !== false).map((a) => ({ value: a.id, label: a.name })) },
      { name: "date", label: "Tanggal bayar", kind: "date", required: true, value: todayIso() },
    ],
    save: async (v) => { await post(`/payroll/runs/${enc(run.id)}/pay`, v); return "Pembayaran dibukukan."; },
  }));

  const adjustmentForm = (run: Detail): Promise<FormState> => Promise.all([
    post<Component[]>("/payroll/components", undefined, "GET"),
    post<{ id: string; employeeNumber: string; employeeName: string; branchId: string }[]>(`/payroll/employees?branchId=${enc(run.branchId)}`, undefined, "GET"),
  ]).then(([components, employees]) => ({
    title: "Tambah komponen sekali bayar",
    fields: [
      { name: "employeeId", label: "Karyawan", kind: "select", required: true, options: employees.map((e) => ({ value: e.id, label: `${e.employeeNumber} · ${e.employeeName}` })) },
      { name: "componentId", label: "Komponen", kind: "select", required: true, options: components.filter((c) => c.active).map((c) => ({ value: c.id, label: c.name })) },
      { name: "amount", label: "Nilai", kind: "decimal", required: true },
    ],
    save: async (v) => { await post(`/payroll/runs/${enc(run.id)}/adjustments`, v); return "Komponen ditambahkan; hitung ulang."; },
  }));

  return <>
    <Header title={hr.screen.title}>
      {hr.allowed && hr.can("create") && <button type="button" className="button primary" onClick={() => hr.setForm(tab === "runs" ? runForm() : holidayForm())}>
        <Plus size={15} /> {tab === "runs" ? "Buat payroll" : "Tambah jadwal THR"}
      </button>}
    </Header>
    {hr.allowed && <Tabs tabs={[["runs", "Payroll"], ["thr", "Jadwal THR"]]} value={tab} onChange={setTab} />}
    {hr.messages}
    {tab === "thr" ? <>
      <Table list={reminders} title="Pengingat THR" icon={CalendarDays} columns={[
        { key: "name", label: "Hari raya", render: (r) => r.name },
        { key: "branchName", label: "Cabang", render: (r) => r.branchName },
        { key: "holidayDate", label: "Tanggal", render: (r) => showDate(r.holidayDate) },
        { key: "dueDate", label: "Batas bayar", render: (r) => showDate(r.dueDate) },
        { key: "status", label: "Status", render: (r) => state(r.status) },
        { key: "late", label: "Tenggat", render: (r) => r.late ? <Status tone="bad">Terlambat</Status> : <Status tone="warn">Menjelang</Status> },
      ]} />
      <Table list={holidays} title="Jadwal THR" icon={CalendarDays} columns={[
        { key: "name", label: "Hari raya", render: (r) => r.name },
        { key: "holidayDate", label: "Tanggal", render: (r) => showDate(r.holidayDate) },
        { key: "religions", label: "Agama", render: (r) => r.religions.join(", ") },
      ]} />
    </> : <>
      <div className="filters"><BranchFilter user={hr.user} value={branchId} onChange={setBranchId} /></div>
      <Table list={runs} title="Payroll" icon={Banknote} columns={[
        { key: "number", label: "Nomor", render: (r) => r.number },
        { key: "period", label: "Masa", render: (r) => showPeriod(r.period) },
        { key: "runType", label: "Jenis", render: (r) => runTypeLabels[r.runType] ?? r.runType },
        { key: "branchName", label: "Cabang", render: (r) => r.branchName },
        { key: "employeeCount", label: "Karyawan", numeric: true, render: (r) => r.employeeCount },
        { key: "gross", label: "Bruto", numeric: true, render: (r) => money(r.gross) },
        { key: "tax", label: "PPh 21", numeric: true, render: (r) => money(r.tax) },
        { key: "bpjsEmployer", label: "BPJS perusahaan", numeric: true, render: (r) => money(r.bpjsEmployer) },
        { key: "net", label: "Gaji bersih", numeric: true, render: (r) => money(r.net) },
        { key: "status", label: "Status", render: (r) => state(r.status) },
        { key: "actions", label: "Aksi", render: (r) => <button type="button" className="button" onClick={() => setSelected(r.id)}>Buka</button> },
      ]} />
      {current && <>
        <div className="page-section"><h2>{current.number} · {showPeriod(current.period)}</h2>
          <span className="inline-actions">
            {["draft", "calculated"].includes(current.status) && hr.can("create") && <>
              <button type="button" className="button" onClick={() => act(current, "calculate", "Payroll dihitung.")}>Hitung</button>
              <button type="button" className="button" onClick={() => hr.open(() => adjustmentForm(current))}>Tambah komponen</button>
            </>}
            {current.status === "calculated" && hr.can("approve") && <button type="button" className="button primary" onClick={() => act(current, "approve", "Payroll disetujui.")}>Setujui</button>}
            {current.status === "approved" && hr.can("post") && <button type="button" className="button" onClick={() => act(current, "lock", "Payroll dikunci.")}>Kunci</button>}
            {current.status === "locked" && hr.can("post") && <button type="button" className="button primary" onClick={() => act(current, "post", "Jurnal payroll diposting.")}>Posting</button>}
            {current.status === "posted" && has(hr.user, "invoices_payments:post") && <button type="button" className="button primary" onClick={() => hr.open(() => payForm(current))}>Bayar</button>}
            {["approved", "locked"].includes(current.status) && hr.can("create") && <button type="button" className="button" onClick={() => hr.setForm(reasonForm(current, "reopen", "Buka kembali"))}>Buka kembali</button>}
            {["draft", "calculated", "approved", "locked"].includes(current.status) && hr.can("create") && <button type="button" className="button" onClick={() => hr.setForm(reasonForm(current, "cancel", "Batalkan"))}>Batalkan</button>}
            {current.status === "posted" && hr.can("cancel") && <button type="button" className="button" onClick={() => hr.setForm(reasonForm(current, "reverse", "Balik jurnal"))}>Balik jurnal</button>}
            <button type="button" className="button" onClick={() => setSelected("")}>Tutup</button>
          </span>
        </div>
        {!!withoutBpjs.length && <p className="notice">Periksa pengaturan BPJS untuk {withoutBpjs.map((line) => line.employeeName).join(", ")}.</p>}
        {!!finalLoanBalances.length && <p className="notice">Sisa kasbon setelah penyelesaian: {finalLoanBalances.join(" · ")}.</p>}
        {current.runType === "final" && loans.problem && <p className="form-message" role="alert">{loans.problem}</p>}
        {current.latePenalty !== "0.00" && <div className="form-message" role="alert"><p>THR melewati batas bayar. Denda Rp{money(current.latePenalty)} belum dijurnal.</p></div>}
        {current.missing.length > 0 && <p className="notice">Ada di payroll bulan lalu tetapi tidak di sini: {current.missing.join("; ")}</p>}
        {hr.allowed ? <Table list={{ rows: current.lines, problem: "" }} title="Rincian karyawan" hint="Tekan Hitung." columns={[
          { key: "employeeNumber", label: "Nomor induk", render: (r) => r.employeeNumber },
          { key: "employeeName", label: "Nama", render: (r) => r.employeeName },
          { key: "earnings", label: "Penghasilan", numeric: true, render: (r) => money(r.earnings) },
          { key: "taxAllowance", label: "Tunjangan PPh", numeric: true, render: (r) => money(r.taxAllowance) },
          { key: "tax", label: "PPh 21", numeric: true, render: (r) => money(r.tax) },
          { key: "bpjsEmployee", label: "BPJS karyawan", numeric: true, render: (r) => money(r.bpjsEmployee) },
          { key: "otherDeductions", label: "Potongan lain", numeric: true, render: (r) => money(r.otherDeductions) },
          { key: "loanDeduction", label: "Kasbon", numeric: true, render: (r) => money(r.loanDeduction) },
          { key: "net", label: "Diterima", numeric: true, render: (r) => money(r.net) },
          { key: "previousNet", label: "Bulan lalu", numeric: true, render: (r) => money(r.previousNet) },
          { key: "difference", label: "Selisih", numeric: true, render: (r) => money(r.difference) },
        ]} /> : <p className="muted">Hanya total yang tersedia untuk peran Anda.</p>}
      </>}
    </>}
  </>;
}
