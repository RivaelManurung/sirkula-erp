"use client";

import { useState } from "react";
import { Printer, ReceiptText } from "lucide-react";
import { Select } from "@/components/select";
import { Header, Table, todayIso, useList } from "@/features/hr-f7/shared";
import { enc, money, runTypeLabels, showPeriod } from "./shared";

type Slip = { id: string; number: string; period: string; runType: string; net: string };

/** Slip milik sendiri; server menolak slip orang lain. */
export function PayslipsScreen() {
  const [year, setYear] = useState(todayIso().slice(0, 4));
  const slips = useList<Slip>("/payroll/my/payslips", 0);
  const years = [...new Set([todayIso().slice(0, 4), ...(slips.rows ?? []).map((s) => s.period.slice(0, 4))])].sort().reverse();

  return <>
    <Header title="Slip Gaji Saya">
      <a className="button" href={`/api/payroll/tax-slip/print?year=${enc(year)}`} target="_blank" rel="noreferrer"><Printer size={15} /> Bukti potong</a>
    </Header>
    <div className="filters">
      <Select aria-label="Tahun bukti potong" value={year} onChange={(e) => setYear(e.target.value)}>
        {years.map((y) => <option key={y} value={y}>{y}</option>)}
      </Select>
    </div>
    <Table list={slips} title="Slip gaji" icon={ReceiptText} columns={[
      { key: "period", label: "Masa", render: (r) => showPeriod(r.period) },
      { key: "runType", label: "Jenis", render: (r) => runTypeLabels[r.runType] ?? r.runType },
      { key: "number", label: "Nomor", render: (r) => r.number },
      { key: "net", label: "Diterima", numeric: true, render: (r) => money(r.net) },
      { key: "actions", label: "Aksi", render: (r) => <a className="button" href={`/api/payroll/payslips/${enc(r.id)}/print`} target="_blank" rel="noreferrer"><Printer size={15} /> Cetak</a> },
    ]} />
  </>;
}
