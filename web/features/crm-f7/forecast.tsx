"use client";

import { useEffect, useState } from "react";
import { ShieldAlert, TrendingUp } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState } from "@/components/table";
import { Select } from "@/components/select";
import { DateInput } from "@/components/date-input";
import { api } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { formatDecimal } from "@/lib/decimal";
import { useList, type Named } from "./shared";

type Forecast = {
  count: number; totalValue: string; weightedValue: string;
  stages: { stageId: string; stageName: string; count: number; totalValue: string; weightedValue: string }[];
};

export function ForecastScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const [filter, setFilter] = useState({ branchId: "", ownerId: "", from: "", to: "" });
  const [data, setData] = useState<Forecast>();
  const [problem, setProblem] = useState("");
  const { rows: branches = [] } = useList<Named>("/branches");
  const { rows: owners = [] } = useList<Named>("/crm/owners");
  const query = new URLSearchParams(Object.entries(filter).filter(([, v]) => v)).toString();

  useEffect(() => {
    let stale = false;
    api<{ data: Forecast }>(`/crm/forecast${query ? `?${query}` : ""}`)
      .then((r) => { if (!stale) { setData(r.data); setProblem(""); } })
      .catch((e: Error) => { if (!stale) { setData(undefined); setProblem(e.message); } });
    return () => { stale = true; };
  }, [query]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const set = (key: keyof typeof filter) => (e: { target: { value: string } }) => {
    const value = e.target.value;
    setFilter((f) => ({ ...f, [key]: value }));
  };

  return <>
    <PageHeader title={screen.title} />
    <div className="filters">
      <Select aria-label="Cabang" value={filter.branchId} onChange={set("branchId")}>
        <option value="">Semua cabang</option>
        {branches.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
      </Select>
      <Select aria-label="Sales" value={filter.ownerId} onChange={set("ownerId")}>
        <option value="">Semua sales</option>
        {owners.map((o) => <option key={o.id} value={o.id}>{o.name}</option>)}
      </Select>
      <div className="filter-field"><DateInput aria-label="Tutup dari" value={filter.from} onChange={set("from")} /></div>
      <div className="filter-field"><DateInput aria-label="Tutup sampai" value={filter.to} onChange={set("to")} /></div>
    </div>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {data && (data.stages.length === 0 ? <EmptyState icon={TrendingUp} title="Tidak ada peluang terbuka" />
      : <>
        <section className="page-section" aria-label="Ringkasan forecast">
          <p>{data.count} peluang terbuka · total Rp {formatDecimal(data.totalValue)} · tertimbang <strong>Rp {formatDecimal(data.weightedValue)}</strong></p>
        </section>
        <DataTable rows={data.stages.map((s) => ({ ...s, id: s.stageId }))} title="Forecast per tahap" columns={[
          { key: "stageName", label: "Tahap", render: (r) => r.stageName },
          { key: "count", label: "Peluang", numeric: true, render: (r) => r.count },
          { key: "totalValue", label: "Total nilai", numeric: true, sum: true, render: (r) => formatDecimal(r.totalValue) },
          { key: "weightedValue", label: "Nilai tertimbang", numeric: true, sum: true, render: (r) => formatDecimal(r.weightedValue) },
        ]} />
      </>)}
  </>;
}
