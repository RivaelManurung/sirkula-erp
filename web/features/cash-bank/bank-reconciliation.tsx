"use client";

import { currentMonthStart, showDate, today } from "@/lib/business-date";
import { DateInput } from "@/components/date-input";
import { Select } from "@/components/select";
import { useEffect, useState, useCallback } from "react";
import { CircleAlert, Printer, ShieldAlert, Upload } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { FileInput } from "@/components/file-input";
import { Dialog } from "@/components/dialog";
import { DocumentForm } from "@/components/document-form";
import { api, apiAll, ApiError, has } from "@/lib/api";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { addDecimal, compareDecimal, formatDecimal, parseSignedIdrAmount, subDecimal } from "@/lib/decimal";
import { parseBankStatementCsv, sha256Hex } from "@/lib/finance-labels";
import { Toast } from "@/components/toast";

type Rec = Record<string, unknown> & { id: string };
type Option = { value: string; label: string };

const txt = (r: Rec, k: string, fallback = "—") => {
  const v = r[k];
  return v == null || v === "" ? fallback : String(v);
};

const abs = (value: unknown) => String(value ?? "0").replace(/^-/, "");

const statusLabels: Record<string, string> = { draft: "Draf", reconciling: "Sedang dicocokkan", finalized: "Selesai" };

function findScreen(path: string) {
  return screens.find((item) => item.path === path);
}

export function BankReconciliationScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const user = useSession();
  const [statements, setStatements] = useState<Rec[]>();
  const [selected, setSelected] = useState<Rec | null>(null);
  const [selectedLine, setSelectedLine] = useState<Rec | null>(null);
  const [candidates, setCandidates] = useState<Rec[]>([]);
  const [checkedJurnal, setCheckedJurnal] = useState<Record<string, string>>({});
  const [report, setReport] = useState<Record<string, unknown> | null>(null);
  const [banks, setBanks] = useState<Option[]>([]);
  const [branches, setBranches] = useState<Option[]>([]);
  const [importing, setImporting] = useState(false);
  const [deleting, setDeleting] = useState<Rec | null>(null);
  const [finalizeOpen, setFinalizeOpen] = useState(false);
  const [unmatchTarget, setUnmatchTarget] = useState<{ statementLineId: string; journalLineId: string } | null>(null);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);

  const [bankAccountId, setBankAccountId] = useState("");
  const [branchId, setBranchId] = useState("");
  const [periodStart, setPeriodStart] = useState(() => currentMonthStart());
  const [periodEnd, setPeriodEnd] = useState(() => today());
  const [openingBalance, setOpeningBalance] = useState("0");
  const [closingBalance, setClosingBalance] = useState("0");
  const [fileName, setFileName] = useState("mutasi-bank.csv");
  const [csvText, setCsvText] = useState("");

  useEffect(() => {
    api<{ data: { id: string; code: string; name: string }[] }>("/bank-accounts").then((r) => {
      const opts = (r.data ?? []).map((b) => ({ value: b.id, label: `${b.code} - ${b.name}` }));
      setBanks(opts);
      if (opts[0] && !bankAccountId) setBankAccountId(opts[0].value);
    }).catch(() => undefined);
    api<{ data: { id: string; name: string }[] }>("/branches").then((r) => {
      const opts = (r.data ?? []).map((b) => ({ value: b.id, label: b.name }));
      setBranches(opts);
      if (opts[0] && !branchId) setBranchId(opts[0].value);
    }).catch(() => undefined);
  }, []);

  useEffect(() => {
    apiAll<Rec>("/bank-statements")
      .then((r) => { setStatements((r.data ?? []).map((x) => ({ ...x, id: String(x.id) }))); setProblem(""); })
      .catch((e: unknown) => { setStatements([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat rekening koran."); });
  }, [revision]);

  async function openDetail(id: string) {
    setProblem(""); setNotice(""); setSelectedLine(null); setCandidates([]); setCheckedJurnal({});
    try {
      const [detail, rep] = await Promise.all([
        api<{ data: Rec }>(`/bank-statements/${encodeURIComponent(id)}`),
        api<{ data: Record<string, unknown> }>(`/bank-statements/${encodeURIComponent(id)}/report`).catch(() => ({ data: null })),
      ]);
      setSelected({ ...detail.data, id: String(detail.data.id) });
      setReport(rep.data);
    } catch (e) {
      setProblem(e instanceof ApiError ? e.message : "Gagal memuat detail rekening koran.");
    }
  }

  async function loadCandidates(statementId: string, line: Rec) {
    setSelectedLine(line);
    setCheckedJurnal({});
    setProblem("");
    try {
      const r = await api<{ data: Rec[] }>(`/bank-statements/${encodeURIComponent(statementId)}/candidates?lineId=${encodeURIComponent(line.id)}`);
      setCandidates((r.data ?? []).map((x) => ({ ...x, id: String(x.journalLineId) })));
    } catch (e) {
      setProblem(e instanceof ApiError ? e.message : "Gagal memuat kandidat jurnal.");
    }
  }

  async function submitMatch() {
    if (!selected || !selectedLine) return;
    const matches = Object.entries(checkedJurnal)
      .filter(([, amt]) => Boolean(amt))
      .map(([journalLineId, matchedAmount]) => ({ journalLineId, matchedAmount }));
    if (!matches.length) {
      setProblem("Pilih minimal satu baris jurnal untuk dicocokkan.");
      return;
    }
    setProblem(""); setNotice("");
    try {
      await api(`/bank-statements/${encodeURIComponent(selected.id)}/match`, {
        method: "POST",
        body: JSON.stringify({ statementLineId: selectedLine.id, matches }),
      });
      setNotice("Mutasi berhasil dicocokkan dengan baris jurnal.");
      await openDetail(selected.id);
      setRevision((v) => v + 1);
    } catch (e) {
      setProblem(e instanceof ApiError ? e.message : "Gagal mencocokkan mutasi.");
    }
  }

  async function handleImport(e: React.FormEvent) {
    e.preventDefault();
    setProblem(""); setNotice("");
    const parsed = parseBankStatementCsv(csvText);
    if (parsed.errors.length) {
      setProblem(parsed.errors.slice(0, 3).join(" "));
      return;
    }
    if (!parsed.lines.length) {
      setProblem("Tidak ada baris mutasi valid untuk diimpor.");
      return;
    }
    const opening = parseSignedIdrAmount(openingBalance);
    const closing = parseSignedIdrAmount(closingBalance);
    if (opening === null || closing === null) {
      setProblem("Saldo awal dan akhir harus berupa angka, contoh 1.500.000,00.");
      return;
    }
    if (!periodStart || !periodEnd || periodStart > periodEnd || parsed.lines.some((line) => line.txDate < periodStart || line.txDate > periodEnd)) {
      setProblem("Semua tanggal mutasi harus berada dalam periode rekening koran.");
      return;
    }
    const expectedClosing = parsed.lines.reduce((balance, line) => line.direction === "credit"
      ? addDecimal(balance, line.amount) : subDecimal(balance, line.amount), opening);
    if (compareDecimal(expectedClosing, closing) !== 0) {
      setProblem(`Saldo akhir menurut mutasi adalah ${formatDecimal(expectedClosing)}. Periksa saldo awal, saldo akhir, dan arah mutasi.`);
      return;
    }
    try {
      const contentHash = await sha256Hex(csvText.trim());
      const res = await api<{ data: Rec }>("/bank-statements/import", {
        method: "POST",
        body: JSON.stringify({
          bankAccountId, branchId, periodStart, periodEnd,
          openingBalance: opening, closingBalance: closing, fileName, contentHash, lines: parsed.lines,
        }),
      });
      setNotice("Rekening koran berhasil diimpor.");
      setImporting(false);
      setCsvText("");
      setRevision((v) => v + 1);
      if (res.data?.id) await openDetail(String(res.data.id));
    } catch (err) {
      setProblem(err instanceof ApiError ? err.message : "Impor rekening koran gagal.");
    }
  }

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreate = has(user, "invoices_payments:create");
  const canPost = has(user, "invoices_payments:post");
  const canDelete = has(user, ["accounting:delete", "accounting:post"]);
  const lines: Rec[] = Array.isArray(selected?.lines) ? (selected.lines as Rec[]).map((l, i) => ({ ...l, id: String(l.id ?? i) })) : [];

  return <>
    <PageHeader title={screen.title}>
      {canCreate && (
        <button type="button" className="button primary" onClick={() => { setProblem(""); setImporting(true); }}>
          <Upload /> Impor rekening koran
        </button>
      )}
    </PageHeader>
    {!importing && problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />

    {importing && <Dialog trackChanges size="wide" title="Impor rekening koran" onClose={() => setImporting(false)}>
      <form onSubmit={handleImport}>
        <div className="form-fields">
          {problem && <div className="form-message wide" role="alert">{problem}</div>}
          <label className="form-field"><span>Rekening bank *</span>
            <Select value={bankAccountId} onChange={(e) => setBankAccountId(e.target.value)} required>
              <option value="">Pilih rekening</option>
              {banks.map((b) => <option key={b.value} value={b.value}>{b.label}</option>)}
            </Select></label>
          <label className="form-field"><span>Cabang *</span>
            <Select value={branchId} onChange={(e) => setBranchId(e.target.value)} required>
              <option value="">Pilih cabang</option>
              {branches.map((b) => <option key={b.value} value={b.value}>{b.label}</option>)}
            </Select></label>
          <label className="form-field"><span>Dari tanggal *</span>
            <DateInput value={periodStart} onChange={(e) => setPeriodStart(e.target.value)} required /></label>
          <label className="form-field"><span>Sampai tanggal *</span>
            <DateInput value={periodEnd} onChange={(e) => setPeriodEnd(e.target.value)} required /></label>
          <label className="form-field"><span>Saldo awal koran</span>
            <input value={openingBalance} onChange={(e) => setOpeningBalance(e.target.value)} /></label>
          <label className="form-field"><span>Saldo akhir koran</span>
            <input value={closingBalance} onChange={(e) => setClosingBalance(e.target.value)} /></label>
          <div className="form-field wide"><span>Berkas CSV *</span>
            <FileInput fileName={csvText ? fileName : ""} accept=".csv,text/csv" aria-label="Berkas CSV" required onChange={async (event) => {
              const input = event.currentTarget;
              const file = input.files?.[0];
              setCsvText("");
              if (!file) return;
              try {
                const text = await file.text();
                if (input.files?.[0] === file) { setFileName(file.name); setCsvText(text); }
              } catch {
                setProblem("Berkas CSV tidak dapat dibaca.");
              }
            }} />
            <span className="form-note">Kolom: tanggal, keterangan, referensi, nominal, arah, saldo. Gunakan tanggal ISO, misalnya 2026-12-28.</span>
          </div>
        </div>
        <footer className="form-footer">
          <button type="button" className="button outline" onClick={() => setImporting(false)}>Batal</button>
          <button type="submit" className="button primary" disabled={!csvText}>Impor CSV</button>
        </footer>
      </form>
    </Dialog>}

    {!statements ? <EmptyState icon={CircleAlert} title="Memuat data…" />
      : statements.length === 0 ? <EmptyState icon={ShieldAlert} title="Belum ada rekening koran" description="Impor file CSV rekening koran untuk mulai mencocokkan mutasi bank." />
        : <DataTable listTools rows={statements} title="Daftar rekening koran" columns={[
          { key: "fileName", label: "File", render: (r) => txt(r, "fileName", txt(r, "bankAccountName", "Rekening koran")) },
          { key: "bankAccountName", label: "Rekening", render: (r) => txt(r, "bankAccountName") },
          { key: "periodStart", label: "Mulai", render: (r) => showDate(txt(r, "periodStart", "")) },
          { key: "periodEnd", label: "Sampai", render: (r) => showDate(txt(r, "periodEnd", "")) },
          { key: "openingBalance", label: "Saldo awal", numeric: true, render: (r) => formatDecimal(String(r.openingBalance ?? "0")) },
          { key: "closingBalance", label: "Saldo akhir", numeric: true, render: (r) => formatDecimal(String(r.closingBalance ?? "0")) },
          { key: "status", label: "Status", render: (r) => <Status tone={r.status === "finalized" ? "good" : r.status === "draft" ? undefined : "warn"}>{statusLabels[String(r.status)] ?? "—"}</Status> },
          { key: "id", label: "Aksi", render: (r) => <span className="inline-actions">
            <button type="button" className="button" onClick={() => void openDetail(r.id)}>Buka</button>
            <a className="button" href={`/api/bank-statements/${encodeURIComponent(r.id)}/print`} target="_blank" rel="noreferrer"><Printer /> Cetak</a>
          </span> },
        ]} />}

    {selected && (
      <section style={{ marginTop: 24, borderTop: "1px solid var(--border)", paddingTop: 16 }}>
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 12 }}>
          <h2>Rincian rekonsiliasi: {txt(selected, "fileName", txt(selected, "bankAccountName", ""))}</h2>
          <span className="inline-actions">
            <a className="button" href={`/api/bank-statements/${encodeURIComponent(selected.id)}/print`} target="_blank" rel="noreferrer"><Printer /> Laporan cetak</a>
            {canDelete && selected.status !== "finalized" && !lines.some((line) => line.matchStatus === "matched") &&
              <button type="button" className="button outline" onClick={() => setDeleting(selected)}>Hapus rekening koran</button>}
            {selected.status !== "finalized" && canPost && (
              <button type="button" className="button primary" onClick={() => setFinalizeOpen(true)}>Finalisasi</button>
            )}
          </span>
        </div>

        {report && (
          <div className="form-fields" style={{ maxWidth: 920, marginBottom: 16 }}>
            <div><span className="muted">Saldo buku</span><div><strong className="num">{formatDecimal(String(report.bookBalance ?? "0"))}</strong></div></div>
            <div><span className="muted">Saldo rekening koran</span><div><strong className="num">{formatDecimal(String(report.closingBalance ?? "0"))}</strong></div></div>
            <div><span className="muted">Selisih akhir</span><div><strong className="num">{formatDecimal(String(report.difference ?? "0"))}</strong></div></div>
            <div><span className="muted">Mutasi belum cocok</span><div><strong className="num">{formatDecimal(String(report.unmatchedTotal ?? "0"))}</strong></div></div>
          </div>
        )}

        <DataTable rows={lines} title="Baris mutasi bank" columns={[
          { key: "txDate", label: "Tanggal", render: (r) => txt(r, "txDate") },
          { key: "description", label: "Keterangan", render: (r) => txt(r, "description") },
          { key: "reference", label: "Referensi", render: (r) => txt(r, "reference") },
          { key: "direction", label: "Arah", render: (r) => compareDecimal(String(r.debit ?? "0"), "0") > 0 ? "Keluar" : "Masuk" },
          { key: "amount", label: "Nominal", numeric: true, render: (r) => formatDecimal(abs(r.signedAmount)) },
          { key: "matchedAmount", label: "Tercocok", numeric: true, render: (r) => formatDecimal(String(r.matchedAmount ?? "0")) },
          { key: "id", label: "Aksi", render: (r) => <span className="inline-actions">
            {canPost && selected.status !== "finalized" && (
              <button type="button" className="button" onClick={() => void loadCandidates(selected.id, r)}>Cari jurnal</button>
            )}
            {canPost && selected.status !== "finalized" && Array.isArray(r.matches) && (r.matches as Rec[]).filter((m) => m.active).map((m) => (
              <button key={String(m.journalLineId)} type="button" className="button"
                onClick={() => setUnmatchTarget({ statementLineId: r.id, journalLineId: String(m.journalLineId) })}>
                Lepas {formatDecimal(String(m.matchedAmount ?? "0"))}
              </button>
            ))}
          </span> },
        ]} />

        {selectedLine && (
          <div style={{ marginTop: 16, borderTop: "1px solid var(--border)", paddingTop: 12 }}>
            <h3>Kandidat jurnal untuk mutasi {showDate(txt(selectedLine, "txDate", ""))} ({formatDecimal(abs(selectedLine.signedAmount))})</h3>
            {candidates.length === 0 ? <p className="muted">Tidak ada kandidat baris jurnal belum direkonsiliasi.</p> : <>
              <DataTable rows={candidates} title="Kandidat baris jurnal" columns={[
                { key: "select", label: "Pilih", render: (r) => (
                  <input type="checkbox" checked={checkedJurnal[r.id] !== undefined} onChange={(e) => {
                    const next = { ...checkedJurnal };
                    // Nominal awal: sisa baris jurnal, dibatasi sisa mutasi yang belum tercocok.
                    const open = subDecimal(abs(selectedLine.signedAmount), String(selectedLine.matchedAmount ?? "0"));
                    const left = abs(r.remaining);
                    if (e.target.checked) next[r.id] = compareDecimal(left, open) < 0 ? left : open;
                    else delete next[r.id];
                    setCheckedJurnal(next);
                  }} />
                ) },
                { key: "postingDate", label: "Tanggal", render: (r) => showDate(txt(r, "postingDate", "")) },
                { key: "entryNumber", label: "No. jurnal", render: (r) => txt(r, "entryNumber") },
                { key: "memo", label: "Keterangan", render: (r) => txt(r, "memo") },
                { key: "debit", label: "Debit", numeric: true, render: (r) => formatDecimal(String(r.debit ?? "0")) },
                { key: "credit", label: "Kredit", numeric: true, render: (r) => formatDecimal(String(r.credit ?? "0")) },
                { key: "remaining", label: "Sisa", numeric: true, render: (r) => formatDecimal(abs(r.remaining)) },
              ]} />
              <div className="inline-actions" style={{ marginTop: 12 }}>
                <button type="button" className="button primary" onClick={() => void submitMatch()}>Cocokkan terpilih</button>
                <button type="button" className="button" onClick={() => setSelectedLine(null)}>Tutup</button>
              </div>
            </>}
          </div>
        )}
      </section>
    )}

    {deleting && <DocumentForm title="Hapus rekening koran" submitLabel="Hapus rekening koran"
      description={`Hapus ${txt(deleting, "fileName", "rekening koran ini")} beserta seluruh baris mutasinya?`}
      fields={[]} onClose={() => setDeleting(null)}
      onSave={async () => {
        await api(`/bank-statements/${encodeURIComponent(deleting.id)}`, { method: "DELETE" });
        setDeleting(null);
        setSelected(null);
        setSelectedLine(null);
        setCandidates([]);
        setCheckedJurnal({});
        setReport(null);
        setNotice("Rekening koran dihapus.");
        setRevision((value) => value + 1);
      }} />}
    {finalizeOpen && selected && (
      <DocumentForm
        title="Finalisasi rekonsiliasi bank"
        description="Bila selisih akhir bukan nol, wajib isi alasan."
        submitLabel="Finalisasi"
        fields={[{ name: "reason", label: "Catatan / alasan (wajib bila ada selisih)", kind: "textarea" }]}
        onClose={() => setFinalizeOpen(false)}
        onSave={async (v) => {
          await api(`/bank-statements/${encodeURIComponent(selected.id)}/finalize`, {
            method: "POST",
            body: JSON.stringify({ reason: v.reason || undefined }),
          });
          setFinalizeOpen(false);
          setNotice("Rekonsiliasi difinalisasi.");
          await openDetail(selected.id);
          setRevision((x) => x + 1);
        }}
      />
    )}

    {unmatchTarget && selected && (
      <DocumentForm
        title="Lepas pencocokan jurnal"
        submitLabel="Lepas cocok"
        fields={[{ name: "reason", label: "Alasan pelepasan", kind: "textarea", required: true }]}
        onClose={() => setUnmatchTarget(null)}
        onSave={async (v) => {
          await api(`/bank-statements/${encodeURIComponent(selected.id)}/unmatch`, {
            method: "POST",
            body: JSON.stringify({
              statementLineId: unmatchTarget.statementLineId,
              journalLineId: unmatchTarget.journalLineId,
              reason: v.reason,
            }),
          });
          setUnmatchTarget(null);
          setNotice("Pencocokan dilepas.");
          await openDetail(selected.id);
        }}
      />
    )}
  </>;
}
