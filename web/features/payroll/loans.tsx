"use client";

import { useState } from "react";
import { HandCoins, Plus } from "lucide-react";
import { Status } from "@/components/table";
import { sumDecimals } from "@/lib/decimal";
import { has } from "@/lib/api";
import { BranchFilter, Denied, Header, Table, post, todayIso, useHr, useList, type FormState } from "@/features/hr/shared";
import { enc, money, showPeriod } from "./shared";

type Loan = {
  id: string; number: string; employeeNumber: string; employeeName: string; branchId: string; branchName: string;
  amount: string; installment: string; startPeriod: string; outstanding: string; status: string;
};
const statuses: Record<string, [string, ("good" | "bad" | "warn")?]> = {
  requested: ["Diajukan", "warn"], approved: ["Menunggu pencairan", "warn"], disbursing: ["Menunggu posting kas", "warn"],
  active: ["Berjalan", "good"], settled: ["Lunas", "good"], rejected: ["Ditolak", "bad"], cancelled: ["Dibatalkan", "bad"],
};

export function LoansScreen({ path }: { path: string }) {
  const hr = useHr(path);
  const [branchId, setBranchId] = useState("");
  const finance = has(hr.user, ["invoices_payments:create", "invoices_payments:post"]);
  const loans = useList<Loan>(hr.allowed || finance ? `/payroll/loans${branchId ? `?branchId=${enc(branchId)}` : ""}` : null, hr.revision);
  const employees = useList<{ id: string; employeeNumber: string; employeeName: string }>(hr.allowed ? "/payroll/employees" : null, hr.revision);

  if (!hr.screen || (!hr.allowed && !finance)) return <Denied />;

  const loanForm = (): FormState => ({
    title: "Ajukan kasbon",
    fields: [
      { name: "employeeId", label: "Karyawan", kind: "select", required: true, options: (employees.rows ?? []).map((e) => ({ value: e.id, label: `${e.employeeNumber} · ${e.employeeName}` })) },
      { name: "amount", label: "Nilai kasbon", kind: "decimal", required: true },
      { name: "installment", label: "Cicilan per bulan", kind: "decimal", required: true },
      { name: "startPeriod", label: "Mulai dipotong", kind: "month", required: true, value: todayIso().slice(0, 7) },
    ],
    save: async (v) => { await post("/payroll/loans", v); return "Kasbon diajukan."; },
  });

  const disburseForm = (l: Loan): Promise<FormState> => post<{ id: string; branchId: string; name: string; active?: boolean }[]>("/bank-accounts", undefined, "GET").then((accounts) => ({
    title: `Cairkan ${l.number}`,
    description: `Membuat draf kas keluar Rp${money(l.amount)}. Posting di Kas & Bank.`,
    fields: [
      { name: "bankAccountId", label: "Rekening kas/bank", kind: "select", required: true, options: accounts.filter((a) => a.branchId === l.branchId && a.active !== false).map((a) => ({ value: a.id, label: a.name })) },
      { name: "date", label: "Tanggal", kind: "date", required: true, value: todayIso() },
    ],
    save: async (v) => { await post(`/payroll/loans/${enc(l.id)}/disburse`, v); return "Draf kas keluar dibuat."; },
  }));

  const decide = (l: Loan, action: string, message: string) => hr.run(() => post(`/payroll/loans/${enc(l.id)}/${action}`), message);

  return <>
    <Header title={hr.screen.title}>
      {hr.allowed && hr.can("create") && <button type="button" className="button primary" onClick={() => hr.setForm(loanForm())}><Plus size={15} /> Ajukan kasbon</button>}
    </Header>
    {hr.messages}
    <div className="filters"><BranchFilter user={hr.user} value={branchId} onChange={setBranchId} /></div>
    <Table list={loans} title="Kasbon" icon={HandCoins} columns={[
      { key: "number", label: "Nomor", render: (r) => r.number },
      // Finance hanya melihat antrean pencairan tanpa nama.
      ...(hr.allowed ? [{ key: "employeeName", label: "Karyawan", render: (r: Loan) => `${r.employeeNumber} · ${r.employeeName}` }] : []),
      { key: "branchName", label: "Cabang", render: (r) => r.branchName },
      { key: "amount", label: "Nilai", numeric: true, render: (r) => money(r.amount) },
      ...(hr.allowed ? [
        { key: "installment", label: "Cicilan", numeric: true, render: (r: Loan) => money(r.installment) },
        { key: "startPeriod", label: "Mulai", render: (r: Loan) => ["requested", "approved", "disbursing"].includes(r.status) && r.startPeriod < todayIso().slice(0, 7)
          ? <Status tone="warn">{showPeriod(r.startPeriod)} · Lewat</Status> : showPeriod(r.startPeriod) },
        { key: "outstanding", label: "Sisa", numeric: true, render: (r: Loan) => money(sumDecimals([r.outstanding])) },
      ] : []),
      { key: "status", label: "Status", render: (r) => <Status tone={statuses[r.status]?.[1]}>{statuses[r.status]?.[0] ?? r.status}</Status> },
      { key: "actions", label: "Aksi", render: (r) => <span className="inline-actions">
        {r.status === "requested" && hr.can("approve") && <>
          <button type="button" className="button" onClick={() => decide(r, "approve", "Kasbon disetujui.")}>Setujui</button>
          <button type="button" className="button" onClick={() => decide(r, "reject", "Kasbon ditolak.")}>Tolak</button>
        </>}
        {r.status === "requested" && hr.can("create") && <button type="button" className="button" onClick={() => decide(r, "cancel", "Kasbon dibatalkan.")}>Batalkan</button>}
        {r.status === "approved" && has(hr.user, "invoices_payments:create") && <button type="button" className="button" onClick={() => hr.open(() => disburseForm(r))}>Cairkan</button>}
      </span> },
    ]} />
  </>;
}
