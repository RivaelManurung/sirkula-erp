"use client";

import { showDate, today } from "@/lib/business-date";
import { Select } from "@/components/select";
import { MonthInput } from "@/components/month-input";
import { useEffect, useState, useCallback } from "react";
import { CircleAlert, ShieldAlert, Upload } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { api, ApiError, has } from "@/lib/api";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { readCsv } from "@/lib/csv";
import { formatDecimal, parseIdrAmount } from "@/lib/decimal";
import { formatPeriodLabel, inputVatMatchStatusLabels } from "@/lib/finance-labels";
import { Toast } from "@/components/toast";

type Rec = Record<string, unknown> & { id: string };

function findScreen(path: string) {
  return screens.find((item) => item.path === path);
}

const vatSourceLabels: Record<string, string> = {
  salesInvoice: "Faktur penjualan",
  posSale: "Penjualan POS",
  posReturn: "Retur POS",
  creditNote: "Nota kredit penjualan",
  vendorBill: "Tagihan pemasok",
  debitNote: "Nota debit pembelian",
};

export function PPNSummaryScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const user = useSession();
  const [period, setPeriod] = useState(() => today().slice(0, 7));
  const [matchFilter, setMatchFilter] = useState("");
  const [summary, setSummary] = useState<Record<string, unknown> | null>(null);
  const [matches, setMatches] = useState<Rec[]>([]);
  const [reopenOpen, setReopenOpen] = useState(false);
  const [importing, setImporting] = useState(false);
  const [lockTarget, setLockTarget] = useState("");
  const [importRows, setImportRows] = useState<(Rec & { invoiceNumber: string; vendorNpwp: string; invoiceDate: string; dpp: string; vat: string; notes: string })[]>([]);
  const [readingFile, setReadingFile] = useState(false);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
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

  async function previewFile(file: File) {
    setReadingFile(true);
    setProblem("");
    setImportRows([]);
    try {
      const text = await file.text();
      const [header, ...entries] = readCsv(text, /^vendorNpwp;/i.test(text.trimStart().replace(/^\uFEFF/, "")) ? ";" : ",");
      if (!header || !entries.length ||
          header.join(",").toLowerCase() !== "vendornpwp,invoicenumber,invoicedate,dpp,vat" &&
          header.join(",").toLowerCase() !== "vendornpwp,invoicenumber,invoicedate,dpp,vat,notes") {
        throw new Error("Gunakan kolom vendorNpwp,invoiceNumber,invoiceDate,dpp,vat,notes. Kolom notes boleh dihilangkan.");
      }
      const money = (value: string) => parseIdrAmount(/^\d+\.\d{1,2}$/.test(value) ? value.replace(".", ",") : value);
      setImportRows(entries.map((entry, index) => {
        const [vendorNpwp, invoiceNumber, invoiceDate, dppText = "", vatText = "", notes = ""] = entry;
        const dpp = money(dppText);
        const vat = money(vatText);
        if (entry.length !== header.length || !vendorNpwp || !invoiceNumber ||
            !/^\d{4}-\d{2}-\d{2}$/.test(invoiceDate ?? "") || dpp === null || vat === null) {
          throw new Error(`Baris ${index + 2}: periksa NPWP, nomor faktur, tanggal, DPP, dan PPN.`);
        }
        return { id: String(index), vendorNpwp, invoiceNumber, invoiceDate, dpp, vat, notes };
      }));
    } catch (error) {
      setProblem((error as Error).message);
    } finally {
      setReadingFile(false);
    }
  }

  async function importMatches(e: React.FormEvent) {
    e.preventDefault();
    setProblem(""); setNotice("");
    try {
      if (!importRows.length) throw new Error("Pilih CSV dan periksa pratinjau terlebih dahulu.");
      const rows = importRows.map(({ id: _id, ...row }) => row);
      await api("/tax/input-vat-matches/import", {
        method: "POST",
        body: JSON.stringify({ period, rows }),
      });
      setNotice("Data PPN masukan Coretax berhasil dicocokkan.");
      setImporting(false);
      setImportRows([]);
      setRevision((v) => v + 1);
    } catch (err) {
      setProblem(err instanceof Error ? err.message : "Gagal mengimpor CSV.");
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
        {!locked && canPost && <button type="button" className="button primary" onClick={() => setLockTarget(period)}>Kunci masa PPN</button>}
        {locked && canCancel && <button type="button" className="button" onClick={() => setReopenOpen(true)}>Buka kembali</button>}
      </span>
    </PageHeader>
    <div className="report-filters inline-filters">
      <label className="form-field"><span>Masa pajak</span><MonthInput value={period} onChange={(e) => setPeriod(e.target.value)} /></label>
      <label className="form-field"><span>Status pencocokan masukan</span>
        <Select value={matchFilter} onChange={(e) => setMatchFilter(e.target.value)}>
          <option value="">Semua status</option>
          {Object.entries(inputVatMatchStatusLabels).map(([k, v]) => <option key={k} value={k}>{v.label}</option>)}
        </Select></label>
    </div>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />

    {importing && (
      <form onSubmit={importMatches} style={{ borderBottom: "1px solid var(--border)", paddingBottom: 16, marginBottom: 16, maxWidth: 820 }}>
        <label className="form-field">
          <span>Berkas CSV PPN masukan</span>
          <input type="file" accept=".csv,text/csv" disabled={readingFile} onChange={(event) => {
            const file = event.currentTarget.files?.[0];
            if (file) void previewFile(file);
            else setImportRows([]);
          }} />
          <span className="form-note">Urutan kolom: vendorNpwp, invoiceNumber, invoiceDate, dpp, vat, notes.</span>
        </label>
        {!!importRows.length && <DataTable rows={importRows} title="Pratinjau PPN masukan" columns={[
          { key: "invoiceNumber", label: "No. faktur", render: (row) => row.invoiceNumber }, { key: "vendorNpwp", label: "NPWP pemasok", render: (row) => row.vendorNpwp },
          { key: "invoiceDate", label: "Tanggal faktur", render: (row) => showDate(row.invoiceDate) },
          { key: "dpp", label: "DPP", numeric: true, render: (row) => formatDecimal(row.dpp) },
          { key: "vat", label: "PPN", numeric: true, render: (row) => formatDecimal(row.vat) },
        ]} />}
        <div className="inline-actions" style={{ marginTop: 8 }}>
          <button type="submit" className="button primary" disabled={readingFile || !importRows.length}>Cocokkan</button>
          <button type="button" className="button" onClick={() => { setImportRows([]); setImporting(false); }}>Batal</button>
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

    {summary?.sources && typeof summary.sources === "object" && <DataTable<{ id: string; source: string; vat: string }>
      title="Rincian PPN per sumber"
      rows={Object.entries(summary.sources).flatMap(([source, vat]) =>
        vatSourceLabels[source] && typeof vat === "string" ? [{ id: source, source, vat }] : [])}
      columns={[
        { key: "source", label: "Sumber", render: (row) => vatSourceLabels[row.source] },
        { key: "vat", label: "PPN", numeric: true, render: (row) => formatDecimal(row.vat) },
      ]} />}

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

    {lockTarget && <DocumentForm
      title={`Kunci masa PPN ${formatPeriodLabel(lockTarget)}`}
      description="Transaksi pajak pada masa ini akan dikunci setelah pelaporan."
      submitLabel="Kunci masa PPN"
      fields={[{ name: "reason", label: "Alasan penguncian", kind: "textarea", required: true }]}
      onClose={() => setLockTarget("")}
      onSave={async ({ reason }) => {
        await api(`/tax/ppn-periods/${encodeURIComponent(lockTarget)}/lock`, { method: "POST", body: JSON.stringify({ reason }) });
        setNotice(`Masa PPN ${formatPeriodLabel(lockTarget)} dikunci.`);
        setLockTarget("");
        setRevision((value) => value + 1);
      }}
    />}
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
