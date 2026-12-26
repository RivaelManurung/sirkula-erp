"use client";

import { useEffect, useState } from "react";
import { Archive, CircleAlert, Download, ShieldAlert } from "lucide-react";
import { DateInput } from "@/components/date-input";
import { PageHeader } from "@/components/page-header";
import { Select } from "@/components/select";
import { useSession } from "@/components/session";
import { DataTable, EmptyState, Status } from "@/components/table";
import { api, ApiError, has } from "@/lib/api";
import { formatDecimal } from "@/lib/decimal";
import { screens } from "@/lib/navigation";
import { docLabel, formatDate, printDocTypes } from "./labels";

type Row = {
  docId: string; docType: string; docNumber: string; branchName: string; docDate: string;
  status: string; partyName: string; amount: string | null;
};

export function DocumentArchiveScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [filter, setFilter] = useState({ q: "", docType: "", branchId: "", fromDate: "", toDate: "" });
  const [page, setPage] = useState({ offset: 0, size: 20 });
  const [rows, setRows] = useState<Row[]>();
  const [total, setTotal] = useState(0);
  const [problem, setProblem] = useState("");

  const query = new URLSearchParams(Object.entries(filter).filter(([, v]) => v)).toString();

  useEffect(() => {
    const controller = new AbortController();
    api<{ data: Row[]; total: number }>(`/archive/search?${query}&limit=${page.size}&offset=${page.offset}`, { signal: controller.signal })
      .then((r) => { setRows(r.data); setTotal(r.total); setProblem(""); })
      .catch((e: unknown) => {
        if (controller.signal.aborted) return;
        setRows([]); setTotal(0); setProblem(e instanceof ApiError ? e.message : "Gagal memuat arsip.");
      });
    return () => controller.abort();
  }, [query, page]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canExport = has(user, ["documents:export", "audit_log:export"]);
  const set = (key: keyof typeof filter, value: string) => {
    setFilter((f) => ({ ...f, [key]: value }));
    setPage((p) => ({ ...p, offset: 0 }));
  };

  return <>
    <PageHeader title={screen.title}>
      {canExport && <>
        <a className="button outline" href={`/api/archive/export?format=csv&${query}`}><Download size={15} /> CSV</a>
        <a className="button outline" href={`/api/archive/export?format=json&${query}`}><Download size={15} /> JSON</a>
      </>}
    </PageHeader>
    <div className="filters">
      <label className="filter-field"><span>Cari</span>
        <input value={filter.q} onChange={(e) => set("q", e.target.value)} placeholder="Nomor atau nama pihak" /></label>
      <label className="filter-field"><span>Jenis</span>
        <Select value={filter.docType} onChange={(e) => set("docType", e.target.value)}>
          <option value="">Semua</option>
          {printDocTypes.map((t) => <option key={t} value={t}>{docLabel(t)}</option>)}
        </Select></label>
      <label className="filter-field"><span>Cabang</span>
        <Select value={filter.branchId} onChange={(e) => set("branchId", e.target.value)}>
          <option value="">Semua</option>
          {user.branches.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
        </Select></label>
      <label className="filter-field"><span>Dari</span><DateInput aria-label="Dari tanggal" value={filter.fromDate} onChange={(e) => set("fromDate", e.target.value)} /></label>
      <label className="filter-field"><span>Sampai</span><DateInput aria-label="Sampai tanggal" value={filter.toDate} onChange={(e) => set("toDate", e.target.value)} /></label>
    </div>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {!rows ? <EmptyState icon={CircleAlert} title="Memuat arsip…" />
      : rows.length === 0 ? <EmptyState icon={Archive} title="Tidak ada dokumen" description="Arsip memuat dokumen terposting dan dibatalkan." />
        : <DataTable rows={rows.map((r) => ({ ...r, id: `${r.docType}:${r.docId}` }))} title="Arsip dokumen"
          offset={page.offset} total={total} pageSize={page.size}
          onPage={(offset) => setPage((p) => ({ ...p, offset }))}
          onPageSizeChange={(size) => setPage({ offset: 0, size })}
          columns={[
            { key: "docDate", label: "Tanggal", render: (r) => formatDate(r.docDate) },
            { key: "docType", label: "Jenis", render: (r) => docLabel(r.docType) },
            { key: "docNumber", label: "Nomor", render: (r) => r.docNumber || "Belum bernomor" },
            { key: "branchName", label: "Cabang", render: (r) => r.branchName },
            { key: "partyName", label: "Pihak", render: (r) => r.partyName || "—" },
            { key: "status", label: "Status", render: (r) => <Status tone={r.status === "posted" ? "good" : "bad"}>{r.status === "posted" ? "Terposting" : "Dibatalkan"}</Status> },
            { key: "amount", label: "Nilai", numeric: true, render: (r) => r.amount === null ? "—" : formatDecimal(r.amount) },
          ]} />}
  </>;
}
