"use client";

import { Select } from "@/components/select";
import { MonthInput } from "@/components/month-input";
import { useEffect, useState } from "react";
import { CircleAlert, ShieldAlert, Upload } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { api, ApiError, has } from "@/lib/api";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { formatDecimal } from "@/lib/decimal";
import { formatPeriodLabel, inputVatMatchStatusLabels } from "@/lib/f4";

type Rec = Record<string, unknown> & { id: string };

function findScreen(path: string) {
  return screens.find((item) => item.path === path);
}

export function PPNSummaryScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const user = useSession();
  const [period, setPeriod] = useState(() => new Date().toISOString().slice(0, 7));
  const [matchFilter, setMatchFilter] = useState("");
  const [summary, setSummary] = useState<Record<string, unknown> | null>(null);
  const [matches, setMatches] = useState<Rec[]>([]);
  const [reopenOpen, setReopenOpen] = useState(false);
  const [importing, setImporting] = useState(false);
  const [importText, setImportText] = useState("");
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    if (!period) return;
    api<{ data?: Record<string, unknown> } & Record<string, unknown>>(`/tax/ppn-summary?period=${encodeURIComponent(period)}`)
      .then((r) => { setSummary((r.data ?? r) as Record<string, unknown>); setProblem(""); })
      .catch((e: unknown) => { setSummary(null); setProblem(e instanceof ApiError ? e.message : "Gagal memuat rekap PPN."); });
    const mqs = new URLSearchParams({ period });
    if (matchFilter) mqs.set("status", matchFilter);
    api<{ data: Rec[] }>(`/tax/input-vat-matches?${mqs}`)
      .then((r) => setMatches((r.data ?? []).map((x, i) => ({ ...x, id: String(x.id ?? i) }))))
      .catch(() => setMatches([]));
  }, [period, matchFilter, revision]);

  async function lockPeriod() {
    setProblem(""); setNotice("");
    try {
      await api(`/tax/ppn-periods/${encodeURIComponent(period)}/lock`, { method: "POST", body: JSON.stringify({ reason: "Masa PPN telah dilaporkan" }) });
      setNotice(`Masa PPN ${formatPeriodLabel(period)} dikunci.`);
      setRevision((v) => v + 1);
    } catch (e) {
      setProblem(e instanceof ApiError ? e.message : "Gagal mengunci masa PPN.");
    }
  }

  async function importMatches(e: React.FormEvent) {
    e.preventDefault();
    setProblem(""); setNotice("");
    try {
      const parsed = JSON.parse(importText);
      const rows = Array.isArray(parsed) ? parsed : (parsed.rows ?? []);
      if (!rows.length) throw new Error("Tidak ada baris untuk diimpor.");
      await api("/tax/input-vat-matches/import", {
        method: "POST",
        body: JSON.stringify({ period, rows }),
      });
      setNotice("Data PPN masukan Coretax berhasil dicocokkan.");
      setImporting(false);
      setImportText("");
      setRevision((v) => v + 1);
    } catch (err) {
      setProblem(err instanceof Error ? err.message : "Format JSON tidak valid atau gagal mengimpor.");
    }
  }

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canPost = has(user, ["tax:post", "accounting:post"]);
  const canCancel = has(user, ["tax:cancel", "accounting:cancel"]);
  const canCreate = has(user, ["tax:create"]);
  const locked = summary?.lockStatus === "locked";

  return <>
    <PageHeader title={screen.title}>
      <span className="inline-actions">
        {canCreate && <button type="button" className="button" onClick={() => setImporting((v) => !v)}><Upload /> Impor masukan Coretax</button>}
        {!locked && canPost && <button type="button" className="button primary" onClick={() => void lockPeriod()}>Kunci masa PPN</button>}
        {locked && canCancel && <button type="button" className="button" onClick={() => setReopenOpen(true)}>Buka kembali</button>}
      </span>
    </PageHeader>
    <div className="form-fields" style={{ maxWidth: 480, marginBottom: 16 }}>
      <label className="form-field"><span>Masa pajak</span><MonthInput value={period} onChange={(e) => setPeriod(e.target.value)} /></label>
      <label className="form-field"><span>Status pencocokan masukan</span>
        <Select value={matchFilter} onChange={(e) => setMatchFilter(e.target.value)}>
          <option value="">Semua status</option>
          {Object.entries(inputVatMatchStatusLabels).map(([k, v]) => <option key={k} value={k}>{v.label}</option>)}
        </Select></label>
    </div>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {notice && <p className="notice" role="status">{notice}</p>}

    {importing && (
      <form onSubmit={importMatches} style={{ borderBottom: "1px solid var(--border)", paddingBottom: 16, marginBottom: 16, maxWidth: 820 }}>
        <label className="form-field">
          <span>Data JSON PPN Masukan dari Coretax</span>
          <textarea rows={5} value={importText} onChange={(e) => setImportText(e.target.value)}
            placeholder='[{"invoiceNumber":"010.000-26.00000001","vendorNpwp":"01.234.567.8-901.000","invoiceDate":"2026-12-01","dpp":"1000000.00","vat":"110000.00"}]' />
        </label>
        <div className="inline-actions" style={{ marginTop: 8 }}>
          <button type="submit" className="button primary">Cocokkan</button>
          <button type="button" className="button" onClick={() => setImporting(false)}>Batal</button>
        </div>
      </form>
    )}

    {!summary ? <EmptyState icon={CircleAlert} title="Memuat rekap PPN…" /> : (
      <div className="form-fields" style={{ maxWidth: 920, marginBottom: 24 }}>
        <div><span className="muted">Status masa</span><div><Status tone={locked ? "good" : "warn"}>{locked ? "Terkunci" : "Terbuka"}</Status></div></div>
        <div><span className="muted">PPN Keluaran</span><div><strong className="num">{formatDecimal(String(summary.outputVat ?? "0"))}</strong></div></div>
        <div><span className="muted">PPN Masukan</span><div><strong className="num">{formatDecimal(String(summary.inputVat ?? "0"))}</strong></div></div>
        <div><span className="muted">Kurang / (Lebih) bayar</span><div><strong className="num">{formatDecimal(String(summary.netVat ?? "0"))}</strong></div></div>
      </div>
    )}

    <section>
      <h2>Pencocokan PPN masukan</h2>
      {matches.length === 0 ? <p className="muted">Belum ada data pencocokan PPN masukan pada masa ini.</p>
        : <DataTable rows={matches} title="Pencocokan PPN masukan" columns={[
          { key: "invoiceNumber", label: "No. faktur masukan", render: (r) => String(r.invoiceNumber || "—") },
          { key: "vendorNpwp", label: "NPWP pemasok", render: (r) => String(r.vendorNpwp || "—") },
          { key: "erpDpp", label: "DPP ERP", numeric: true, render: (r) => formatDecimal(String(r.erpDpp || "0")) },
          { key: "erpVat", label: "PPN ERP", numeric: true, render: (r) => formatDecimal(String(r.erpVat || "0")) },
          { key: "coretaxDpp", label: "DPP Coretax", numeric: true, render: (r) => formatDecimal(String(r.coretaxDpp || "0")) },
          { key: "coretaxVat", label: "PPN Coretax", numeric: true, render: (r) => formatDecimal(String(r.coretaxVat || "0")) },
          { key: "matchStatus", label: "Status", render: (r) => {
            const st = inputVatMatchStatusLabels[String(r.matchStatus ?? "")] ?? { label: "—" };
            return <Status tone={st.tone}>{st.label}</Status>;
          } },
        ]} />}
    </section>

    {reopenOpen && (
      <DocumentForm
        title="Buka kembali masa PPN"
        submitLabel="Buka kembali"
        fields={[{ name: "reason", label: "Alasan pembukaan kembali", kind: "textarea", required: true }]}
        onClose={() => setReopenOpen(false)}
        onSave={async (v) => {
          await api(`/tax/ppn-periods/${encodeURIComponent(period)}/reopen`, {
            method: "POST",
            body: JSON.stringify({ reason: v.reason }),
          });
          setReopenOpen(false);
          setNotice("Masa PPN dibuka kembali.");
          setRevision((x) => x + 1);
        }}
      />
    )}
  </>;
}
