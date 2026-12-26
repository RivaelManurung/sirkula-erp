"use client";

import { useState } from "react";
import { Search, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState } from "@/components/table";
import { api, ApiError } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { formatDecimal } from "@/lib/decimal";

type Rec = Record<string, unknown> & { id: string };
const txt = (r: Rec, k: string, fallback = "—") => (r[k] == null || r[k] === "" ? fallback : String(r[k]));

function findScreen(path: string) {
  return screens.find((item) => item.path === path);
}

export function RelatedEntriesScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const [query, setQuery] = useState("");
  const [result, setResult] = useState<Record<string, unknown> | null>(null);
  const [problem, setProblem] = useState("");
  const [loading, setLoading] = useState(false);

  async function search(e: React.FormEvent) {
    e.preventDefault();
    if (!query.trim()) return;
    setLoading(true);
    setProblem("");
    try {
      const r = await api<{ data: Record<string, unknown> }>(`/search/related-entries?q=${encodeURIComponent(query.trim())}`);
      setResult(r.data ?? r);
    } catch (err) {
      setProblem(err instanceof ApiError ? err.message : "Pencarian entri terkait gagal.");
    } finally {
      setLoading(false);
    }
  }

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const docs: Rec[] = Array.isArray(result?.documents) ? (result.documents as Rec[]).map((r, i) => ({ ...r, id: String(r.id ?? i) })) : [];
  const journals: Rec[] = Array.isArray(result?.journals) ? (result.journals as Rec[]).map((r, i) => ({ ...r, id: String(r.id ?? i) })) : [];
  const rawStock = Array.isArray(result?.stockEntries) ? (result.stockEntries as Rec[]) : Array.isArray(result?.stockLedger) ? (result.stockLedger as Rec[]) : [];
  const stockEntries: Rec[] = rawStock.map((r, i) => ({ ...r, id: String(r.id ?? i) }));

  return <>
    <PageHeader title={screen.title} />
    <form onSubmit={search} className="inline-actions" style={{ marginBottom: 16 }}>
      <input value={query} onChange={(e) => setQuery(e.target.value)} placeholder="Cari nomor dokumen, batch/lot, atau nomor seri…" style={{ minWidth: 320 }} />
      <button type="submit" className="button primary" disabled={loading}><Search /> {loading ? "Mencari…" : "Cari"}</button>
    </form>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}

    {result && (
      <div style={{ display: "grid", gap: 24 }}>
        <section>
          <h2>Dokumen terkait ({docs.length})</h2>
          {docs.length === 0 ? <p className="muted">Tidak ada dokumen yang cocok.</p>
            : <DataTable rows={docs} title="Dokumen terkait" columns={[
              { key: "docType", label: "Jenis", render: (r) => txt(r, "docType", txt(r, "entity")) },
              { key: "number", label: "Nomor", render: (r) => txt(r, "number", txt(r, "docNumber")) },
              { key: "date", label: "Tanggal", render: (r) => txt(r, "date", txt(r, "docDate")) },
              { key: "status", label: "Status", render: (r) => txt(r, "status") },
            ]} />}
        </section>

        <section>
          <h2>Jurnal terkait ({journals.length})</h2>
          {journals.length === 0 ? <p className="muted">Tidak ada jurnal terkait.</p>
            : <DataTable rows={journals} title="Jurnal terkait" columns={[
              { key: "number", label: "No. jurnal", render: (r) => txt(r, "number", txt(r, "journalNumber")) },
              { key: "postingDate", label: "Tanggal", render: (r) => txt(r, "postingDate") },
              { key: "sourceType", label: "Sumber", render: (r) => txt(r, "sourceType") },
              { key: "totalDebit", label: "Debit", numeric: true, render: (r) => formatDecimal(String(r.totalDebit ?? r.debit ?? "0")) },
              { key: "totalCredit", label: "Kredit", numeric: true, render: (r) => formatDecimal(String(r.totalCredit ?? r.credit ?? "0")) },
            ]} />}
        </section>

        <section>
          <h2>Mutasi stok terkait ({stockEntries.length})</h2>
          {stockEntries.length === 0 ? <p className="muted">Tidak ada mutasi stok terkait.</p>
            : <DataTable rows={stockEntries} title="Mutasi stok terkait" columns={[
              { key: "postingDate", label: "Tanggal", render: (r) => txt(r, "postingDate") },
              { key: "itemName", label: "Barang", render: (r) => txt(r, "itemName", txt(r, "sku")) },
              { key: "warehouseName", label: "Gudang", render: (r) => txt(r, "warehouseName") },
              { key: "qtyDelta", label: "Qty", numeric: true, render: (r) => formatDecimal(String(r.qtyDelta ?? r.baseQtyDelta ?? "0")) },
              { key: "sourceType", label: "Sumber", render: (r) => txt(r, "sourceType") },
            ]} />}
        </section>
      </div>
    )}
  </>;
}
