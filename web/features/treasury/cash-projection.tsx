"use client";

import { useEffect, useState } from "react";
import { CircleAlert, ShieldAlert, TrendingUp } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState } from "@/components/table";
import { Select } from "@/components/select";
import { DateInput } from "@/components/date-input";
import { api } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { formatDecimal } from "@/lib/decimal";
import { text, useOptions, type Row } from "./common";

type Projection = { openingCash: string; totalInflow: string; totalOutflow: string; closingCash: string; rows: Row[] };

const types: Record<string, string> = { receivable: "Piutang", payable: "Utang", cheque_in: "Giro masuk", cheque_out: "Giro keluar" };

export function CashProjectionScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const branches = useOptions("/branches");
  const [branch, setBranch] = useState("");
  const [asOf, setAsOf] = useState("");
  const [horizon, setHorizon] = useState("90");
  const [data, setData] = useState<Projection>();
  const [problem, setProblem] = useState("");

  useEffect(() => {
    const query = new URLSearchParams({ horizonDays: horizon, ...(branch && { branchId: branch }), ...(asOf && { asOf }) });
    api<{ data: Projection }>(`/reports/cash-projection?${query}`)
      .then((r) => { setData(r.data); setProblem(""); })
      .catch((e: Error) => { setData(undefined); setProblem(e.message); });
  }, [branch, asOf, horizon]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  return <>
    <PageHeader title={screen.title} />
    <div className="filters">
      <label className="filter-field"><Select aria-label="Cabang" value={branch} onChange={(e) => setBranch(e.target.value)}>
        <option value="">Semua cabang</option>
        {branches.map((b) => <option key={b.id} value={b.id}>{String(b.name)}</option>)}
      </Select></label>
      <label className="filter-field"><DateInput aria-label="Per tanggal" value={asOf} onChange={(e) => setAsOf(e.target.value)} /></label>
      <label className="filter-field"><Select aria-label="Rentang" value={horizon} onChange={(e) => setHorizon(e.target.value)}>
        {["30", "60", "90", "180", "365"].map((d) => <option key={d} value={d}>{d} hari</option>)}
      </Select></label>
    </div>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {data && <p className="muted">Saldo awal {formatDecimal(data.openingCash)} · Masuk {formatDecimal(data.totalInflow)} · Keluar {formatDecimal(data.totalOutflow)} · Saldo akhir {formatDecimal(data.closingCash)}</p>}
    {!data ? !problem && <EmptyState icon={CircleAlert} title="Memuat proyeksi…" />
      : data.rows.length === 0 ? <EmptyState icon={TrendingUp} title="Tidak ada arus kas terjadwal" />
        : <DataTable rows={data.rows.map((r, i) => ({ ...r, id: String(i) }) as Row)} title="Proyeksi kas" columns={[
          { key: "date", label: "Tanggal", render: (r) => text(r.date) },
          { key: "type", label: "Jenis", render: (r) => types[String(r.type)] ?? text(r.type) },
          { key: "partyName", label: "Pihak", render: (r) => text(r.partyName) },
          { key: "documentNumber", label: "Dokumen", render: (r) => text(r.documentNumber) },
          { key: "dueDate", label: "Jatuh tempo", render: (r) => text(r.dueDate) },
          { key: "inflow", label: "Masuk", numeric: true, render: (r) => formatDecimal(String(r.inflow)) },
          { key: "outflow", label: "Keluar", numeric: true, render: (r) => formatDecimal(String(r.outflow)) },
          { key: "balance", label: "Saldo", numeric: true, render: (r) => formatDecimal(String(r.balance)) },
        ]} />}
  </>;
}
