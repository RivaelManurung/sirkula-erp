"use client";

import { taxChoiceLabel } from "@/lib/display-labels";
import { showDate, today } from "@/lib/business-date";
import { DateInput } from "@/components/date-input";
import { Select } from "@/components/select";
import { useSearchParams } from "next/navigation";
import { useEffect, useState, useCallback } from "react";
import { CircleAlert, Plus, ShieldAlert, Trash2 } from "lucide-react";
import { ResourceList, type ListConfig, type Pair, str } from "@/components/resource-list";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState } from "@/components/table";
import { Dialog } from "@/components/dialog";
import { DocumentForm } from "@/components/document-form";
import { api, apiAll, ApiError, has } from "@/lib/api";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { formatDecimal, formatUnitPrice, parseIdrAmount } from "@/lib/decimal";
import { expenseKindLabels, makeIdempotencyKey } from "@/lib/finance-labels";
import { statusColumn } from "@/lib/screen-fields";
import { Toast } from "@/components/toast";

type Rec = Record<string, unknown> & { id: string };
type Option = { value: string; label: string };

const txt = (r: Rec, k: string, fallback = "—") => {
  const v = r[k];
  return v == null || v === "" ? fallback : String(v);
};

const money = (key: string, label: string): Pair => ({
  key, label, numeric: true, render: (r) => formatDecimal(str(r, key) || "0"),
});

const claimStatus = statusColumn("status", "Status", {
  draft: "Draf", pending_approval: "Menunggu persetujuan", approved: "Disetujui", posted: "Diposting", cancelled: "Dibatalkan",
}, ["posted"], ["cancelled"], ["pending_approval", "approved"]);

function findScreen(path: string) {
  return screens.find((item) => item.path === path);
}

export function PettyCashFundsScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const [branches, setBranches] = useState<Option[]>([]);
  const [bankAccounts, setBankAccounts] = useState<Option[]>([]);
  const [users, setUsers] = useState<Option[]>([]);
  useEffect(() => {
    api<{ data: { id: string; name: string }[] }>("/branches").then((r) => {
      setBranches((r.data ?? []).map((b) => ({ value: b.id, label: b.name })));
    }).catch(() => undefined);
    api<{ data: { id: string; code: string; name: string }[] }>("/bank-accounts").then((r) => {
      setBankAccounts((r.data ?? []).map((b) => ({ value: b.id, label: `${b.code} - ${b.name}` })));
    }).catch(() => undefined);
    api<{ data: { id: string; name: string; email: string }[] }>("/petty-cash-funds/custodian-options").then((r) => {
      setUsers((r.data ?? []).map((u) => ({ value: u.id, label: u.name || u.email })));
    }).catch(() => undefined);
  }, []);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;

  const config: ListConfig = {
    endpoint: "/petty-cash-funds",
    item: "dana tetap kas kecil",
    columns: [
      { key: "code", label: "Kode" },
      { key: "name", label: "Nama dana" },
      { key: "branchName", label: "Cabang" },
      { key: "bankAccountName", label: "Rekening kas/bank" },
      money("imprestAmount", "Dana tetap"),
      { key: "custodianName", label: "Pemegang dana", render: (r) => users.find((u) => u.value === r.custodianId)?.label ?? "—" },
      { key: "active", label: "Aktif", render: (r) => (r.active !== false ? "Ya" : "Tidak") },
    ],
    create: () => ({
      title: "Dana tetap kas kecil baru", path: "/petty-cash-funds", method: "POST", label: "Simpan",
      fields: [
        { name: "code", label: "Kode", required: true },
        { name: "name", label: "Nama dana", required: true },
        { name: "branchId", label: "Cabang", kind: "select", options: branches, required: true },
        { name: "bankAccountId", label: "Rekening kas/bank", kind: "select", options: bankAccounts, required: true },
        { name: "imprestAmount", label: "Nominal dana tetap", kind: "decimal", required: true },
        { name: "custodianId", label: "Pemegang dana (opsional)", kind: "select", options: users },
        { name: "active", label: "Aktif", kind: "check", value: true },
      ],
      mapValues: (v) => ({ ...v, active: v.active !== false, custodianId: v.custodianId || null }),
    }),
    actions: (row) => [{
      label: "Ubah",
      edit: () => ({
        title: "Ubah dana tetap kas kecil", path: `/petty-cash-funds/${encodeURIComponent(row.id)}`, method: "PUT", label: "Simpan",
        fields: [
          { name: "name", label: "Nama dana", required: true, value: str(row, "name") },
          { name: "imprestAmount", label: "Nominal dana tetap", kind: "decimal", required: true, value: str(row, "imprestAmount") },
          { name: "custodianId", label: "Pemegang dana (opsional)", kind: "select", options: users, value: str(row, "custodianId") },
          { name: "active", label: "Aktif", kind: "check", value: row.active !== false },
        ],
        mapValues: (v) => ({ ...v, active: v.active !== false, custodianId: v.custodianId || null }),
      }),
    }],
  };
  return <ResourceList screen={screen} config={config} />;
}

type ClaimLine = {
  expenseAccountId: string;
  description: string;
  amount: string;
  departmentId: string;
  projectId: string;
  taxCodeId: string;
  taxAmount?: string;
};

export function ExpenseClaimsScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const user = useSession();
  const [rows, setRows] = useState<Rec[]>();
  const [branches, setBranches] = useState<Option[]>([]);
  const [funds, setFunds] = useState<Option[]>([]);
  const [banks, setBanks] = useState<Option[]>([]);
  const [accounts, setAccounts] = useState<Option[]>([]);
  const [taxes, setTaxes] = useState<Option[]>([]);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);
  const [kindFilter, setKindFilter] = useState("");
  const [creating, setCreating] = useState(false);
  const [claim, setClaim] = useState<Rec>();
  const linkedClaim = useSearchParams().get("document");
  useEffect(() => {
    if (!linkedClaim) return;
    const controller = new AbortController();
    api<{ data: Rec }>(`/expense-claims/${encodeURIComponent(linkedClaim)}`, { signal: controller.signal })
      .then(({ data }) => { if (!controller.signal.aborted) setClaim(data); })
      .catch((error: Error) => { if (!controller.signal.aborted) setProblem(error.message); });
    return () => controller.abort();
  }, [linkedClaim]);
  const [editing, setEditing] = useState<Rec>();
  const [decision, setDecision] = useState<{ row: Rec; action: "approve" | "reject" }>();
  const [cancelTarget, setCancelTarget] = useState<Rec | null>(null);
  const [deleteTarget, setDeleteTarget] = useState<Rec | null>(null);

  const [kind, setKind] = useState("expense");
  const [branchId, setBranchId] = useState("");
  const [fundId, setFundId] = useState("");
  const [bankAccountId, setBankAccountId] = useState("");
  const [postingDate, setPostingDate] = useState(() => today());
  const [countedAmount, setCountedAmount] = useState("");
  const [notes, setNotes] = useState("");
  const [lines, setLines] = useState<ClaimLine[]>([
    { expenseAccountId: "", description: "", amount: "", departmentId: "", projectId: "", taxCodeId: "" },
  ]);

  useEffect(() => {
    api<{ data: { id: string; name: string }[] }>("/branches").then((r) => {
      const opts = (r.data ?? []).map((b) => ({ value: b.id, label: b.name }));
      setBranches(opts);
      if (opts[0] && !branchId) setBranchId(opts[0].value);
    }).catch(() => undefined);
    api<{ data: { id: string; code: string; name: string }[] }>("/petty-cash-funds").then((r) => {
      setFunds((r.data ?? []).map((f) => ({ value: f.id, label: `${f.code} - ${f.name}` })));
    }).catch(() => undefined);
    api<{ data: { id: string; code: string; name: string }[] }>("/bank-accounts").then((r) => {
      setBanks((r.data ?? []).map((b) => ({ value: b.id, label: `${b.code} - ${b.name}` })));
    }).catch(() => undefined);
    api<{ data: { id: string; code: string; name: string; isGroup?: boolean; rootType?: string; active?: boolean; frozen?: boolean }[] }>("/accounts").then((r) => {
      setAccounts((r.data ?? []).filter((a) => a.rootType === "expense" && !a.isGroup && a.active !== false && !a.frozen).map((a) => ({ value: a.id, label: `${a.code} - ${a.name}` })));
    }).catch(() => undefined);
    api<{ data: { id: string; code: string; name: string }[] }>("/tax-codes").then((r) => {
      setTaxes((r.data ?? []).map((t) => ({ value: t.id, label: taxChoiceLabel(t.code, t.name) })));
    }).catch(() => undefined);
  }, []);

  useEffect(() => {
    const qs = new URLSearchParams();
    if (kindFilter) qs.set("kind", kindFilter);
    apiAll<Rec>(`/expense-claims${qs.size ? `?${qs}` : ""}`)
      .then((r) => { setRows((r.data ?? []).map((x) => ({ ...x, id: String(x.id) }))); setProblem(""); })
      .catch((e: unknown) => { setRows([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat klaim beban."); });
  }, [revision, kindFilter]);

  async function saveClaim(e: React.FormEvent) {
    e.preventDefault();
    setProblem(""); setNotice("");
    const money = (value: string) => {
      const parsed = parseIdrAmount(value);
      if (parsed === null) throw new ApiError(400, "Nominal harus berupa angka, contoh 150.000,50.");
      return parsed;
    };
    try {
      const payload = {
        ...(editing ? { version: editing.version, docDate: editing.docDate, claimantId: editing.claimantId } : {}),
        kind,
        branchId,
        fundId: fundId || null,
        bankAccountId: bankAccountId || null,
        postingDate,
        countedAmount: kind === "petty_cash_count" ? money(countedAmount || "0") : null,
        notes,
        lines: kind === "petty_cash_count" ? [] : lines.filter((l) => l.expenseAccountId && l.amount).map((l) => ({ ...l, amount: money(l.amount) })),
      };
      await api(editing ? `/expense-claims/${encodeURIComponent(editing.id)}` : "/expense-claims", {
        method: editing ? "PUT" : "POST", body: JSON.stringify(payload),
      });
      setEditing(undefined);
      setNotice("Draf klaim beban / kas kecil berhasil disimpan.");
      setCreating(false);
      setLines([{ expenseAccountId: "", description: "", amount: "", departmentId: "", projectId: "", taxCodeId: "" }]);
      setNotes("");
      setRevision((v) => v + 1);
    } catch (err) {
      setProblem(err instanceof ApiError ? err.message : "Gagal menyimpan klaim.");
    }
  }

  async function openClaim(row: Rec) {
    try {
      const { data } = await api<{ data: Rec }>(`/expense-claims/${encodeURIComponent(row.id)}`);
      setClaim(data);
    } catch (error) { setProblem((error as Error).message); }
  }

  function editClaim(row: Rec) {
    setEditing(row);
    setKind(str(row, "kind"));
    setBranchId(str(row, "branchId"));
    setFundId(str(row, "fundId"));
    setBankAccountId(str(row, "bankAccountId"));
    setPostingDate(str(row, "postingDate"));
    setCountedAmount(str(row, "countedAmount") ? formatDecimal(str(row, "countedAmount")) : "");
    setNotes(str(row, "notes"));
    setLines(((row.lines as Rec[] | undefined) ?? []).map((line) => ({
      expenseAccountId: str(line, "expenseAccountId"), description: str(line, "description"),
      amount: formatDecimal(str(line, "amount")), departmentId: str(line, "departmentId"),
      projectId: str(line, "projectId"), taxCodeId: str(line, "taxCodeId"), taxAmount: str(line, "taxAmount"),
    })));
    setClaim(undefined);
    setCreating(true);
  }

  async function runAction(row: Rec, action: "submit" | "post") {
    setProblem(""); setNotice("");
    try {
      await api(`/expense-claims/${encodeURIComponent(row.id)}/${action}`, {
        method: "POST",
        headers: action === "post" ? { "Idempotency-Key": makeIdempotencyKey(`exp-${row.id}`) } : undefined,
        body: JSON.stringify({ version: row.version ?? 1 }),
      });
      setNotice(action === "submit" ? "Klaim diajukan." : "Klaim berhasil diposting.");
      setRevision((v) => v + 1);
    } catch (err) {
      setProblem(err instanceof ApiError ? err.message : "Aksi gagal dijalankan.");
    }
  }

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreate = has(user, "invoices_payments:create");
  const canPost = has(user, "invoices_payments:post");
  const canDecide = has(user, ["invoices_payments:approve", "invoices_payments:post"]);
  const canCancel = has(user, "invoices_payments:cancel");

  return <>
    <PageHeader title={screen.title}>
      {canCreate && (
        <button type="button" className="button primary" onClick={() => { setEditing(undefined); setKind("expense"); setBranchId(branches[0]?.value ?? ""); setFundId(""); setBankAccountId(""); setPostingDate(today()); setCountedAmount(""); setNotes(""); setLines([{ expenseAccountId: "", description: "", amount: "", departmentId: "", projectId: "", taxCodeId: "" }]); setCreating(true); }}>
          <Plus /> Buat klaim
        </button>
      )}
    </PageHeader>
    {!creating && problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />

    {creating && <Dialog trackChanges size="wide" title={editing ? "Ubah draf klaim" : "Klaim baru"} onClose={() => setCreating(false)}>
      <form onSubmit={saveClaim}>
        <div className="form-fields">
          {problem && <div className="form-message wide" role="alert">{problem}</div>}
          <label className="form-field"><span>Jenis *</span>
            <Select value={kind} onChange={(e) => setKind(e.target.value)}>
              {Object.entries(expenseKindLabels).map(([k, l]) => <option key={k} value={k}>{l}</option>)}
            </Select></label>
          <label className="form-field"><span>Cabang *</span>
            <Select value={branchId} onChange={(e) => setBranchId(e.target.value)} required>
              <option value="">Pilih cabang</option>
              {branches.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
            </Select></label>
          <label className="form-field"><span>Tanggal posting *</span>
            <DateInput value={postingDate} onChange={(e) => setPostingDate(e.target.value)} required /></label>
          <label className="form-field"><span>Dana kas kecil</span>
            <Select value={fundId} onChange={(e) => setFundId(e.target.value)}>
              <option value="">— Tanpa dana tetap —</option>
              {funds.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
            </Select></label>
          <label className="form-field"><span>Rekening kas/bank</span>
            <Select value={bankAccountId} onChange={(e) => setBankAccountId(e.target.value)}>
              <option value="">— Pilih bila diperlukan —</option>
              {banks.map((o) => <option key={o.value} value={o.value}>{o.label}</option>)}
            </Select></label>
          {kind === "petty_cash_count" && (
            <label className="form-field"><span>Hasil hitung fisik *</span>
              <input value={countedAmount} onChange={(e) => setCountedAmount(e.target.value)} placeholder="Contoh: 1.500.000,00" required /></label>
          )}
          <label className="form-field"><span>Catatan</span>
            <input value={notes} onChange={(e) => setNotes(e.target.value)} placeholder="Keterangan beban atau reimbursement" /></label>
          {!fundId && !bankAccountId && kind !== "petty_cash_count" && (
            <p className="form-note wide">Tanpa dana kas kecil dan tanpa rekening kas/bank, klaim akan dicatat sebagai utang reimbursement (2-1440).</p>
          )}
          {kind !== "petty_cash_count" && (
            <div className="wide" style={{ display: "grid", gap: 8, paddingTop: 8, borderTop: "1px solid var(--border)" }}>
              <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center" }}>
                <strong>Baris beban</strong>
                <button type="button" className="button" onClick={() => setLines((prev) => [...prev, { expenseAccountId: "", description: "", amount: "", departmentId: "", projectId: "", taxCodeId: "" }])}>
                  <Plus /> Tambah baris
                </button>
              </div>
              {lines.map((line, idx) => (
                <div key={idx} className="form-fields" style={{ padding: 0, alignItems: "end" }}>
                  <label className="form-field"><span>Akun beban *</span>
                    <Select value={line.expenseAccountId} onChange={(e) => setLines((p) => p.map((x, i) => (i === idx ? { ...x, expenseAccountId: e.target.value } : x)))} required>
                      <option value="">Pilih akun</option>
                      {accounts.map((a) => <option key={a.value} value={a.value}>{a.label}</option>)}
                    </Select></label>
                  <label className="form-field"><span>Keterangan</span>
                    <input value={line.description} onChange={(e) => setLines((p) => p.map((x, i) => (i === idx ? { ...x, description: e.target.value } : x)))} /></label>
                  <label className="form-field"><span>Nominal *</span>
                    <input value={line.amount} onChange={(e) => setLines((p) => p.map((x, i) => (i === idx ? { ...x, amount: e.target.value, taxAmount: undefined } : x)))} placeholder="0,00" required /></label>
                  <label className="form-field"><span>Kode pajak</span>
                    <Select value={line.taxCodeId} onChange={(e) => setLines((p) => p.map((x, i) => (i === idx ? { ...x, taxCodeId: e.target.value, taxAmount: undefined } : x)))}>
                      <option value="">Tanpa pajak</option>
                      {taxes.map((t) => <option key={t.value} value={t.value}>{t.label}</option>)}
                    </Select></label>
                  <button type="button" className="button icon-button" aria-label="Hapus baris" disabled={lines.length <= 1}
                    onClick={() => setLines((p) => p.filter((_, i) => i !== idx))}><Trash2 /></button>
                </div>
              ))}
            </div>
          )}
        </div>
        <footer className="form-footer">
          <button type="button" className="button outline" onClick={() => setCreating(false)}>Batal</button>
          <button type="submit" className="button primary">Simpan draf</button>
        </footer>
      </form>
    </Dialog>}

    <div className="report-filters inline-filters">
      <label className="form-field"><span>Jenis</span>
        <Select value={kindFilter} onChange={(e) => setKindFilter(e.target.value)}>
          <option value="">Semua jenis</option>
          {Object.entries(expenseKindLabels).map(([k, l]) => <option key={k} value={k}>{l}</option>)}
        </Select></label>
    </div>

    {!rows ? <EmptyState icon={CircleAlert} title="Memuat data…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Belum ada klaim beban" description="Buat klaim beban, pengisian kas kecil, hitung fisik, atau reimbursement." />
        : <DataTable listTools rows={rows} title="Daftar beban, kas kecil & reimbursement" columns={[
          { key: "number", label: "Nomor", nowrap: true, render: (r) => <button className="cell-action" onClick={() => void openClaim(r)}>{txt(r, "number", "Draf klaim")}</button> },
          { key: "kind", label: "Jenis", render: (r) => expenseKindLabels[txt(r, "kind", "")] ?? txt(r, "kind") },
          { key: "postingDate", label: "Tanggal", render: (r) => showDate(txt(r, "postingDate", "")) },
          { key: "branchName", label: "Cabang", render: (r) => branches.find((b) => b.value === r.branchId)?.label ?? txt(r, "branchCode") },
          { key: "grandTotal", label: "Total", numeric: true, render: (r) => formatDecimal(str(r, "kind") === "petty_cash_count" ? str(r, "countedAmount") || "0" : str(r, "grandTotal") || "0") },
          { key: "status", label: "Status", render: (r) => claimStatus.render ? claimStatus.render(r) : txt(r, "status") },
          { key: "action", label: "Aksi", render: (r) => <span className="inline-actions">
            {r.status === "draft" && canCreate && <>
              <button type="button" className="button" onClick={() => void runAction(r, "submit")}>Ajukan</button>
              <button type="button" className="button" onClick={() => setDeleteTarget(r)}>Hapus draf</button>
            </>}
            {r.status === "pending_approval" && canDecide && <>
              {r.createdBy !== user.id && <button type="button" className="button primary" onClick={() => setDecision({ row: r, action: "approve" })}>Setujui</button>}
              <button type="button" className="button" onClick={() => setDecision({ row: r, action: "reject" })}>Tolak</button>
            </>}
            {r.status === "pending_approval" && (canCreate || canCancel) && <button type="button" className="button" onClick={() => setCancelTarget(r)}>Batalkan</button>}
            {r.status === "approved" && canPost && <button type="button" className="button primary" onClick={() => void runAction(r, "post")}>Posting</button>}
            {r.status === "posted" && canCancel && <button type="button" className="button" onClick={() => setCancelTarget(r)}>Batalkan</button>}
          </span> },
        ]} />}

    {claim && <Dialog size="wide" title={txt(claim, "number", "Draf klaim")} onClose={() => {
      setClaim(undefined);
      if (linkedClaim) {
        const url = new URL(window.location.href);
        url.searchParams.delete("document");
        window.history.replaceState(null, "", url);
      }
    }}>
      <div className="form-fields">
        <dl className="detail-grid wide">
          <div><dt>Jenis</dt><dd>{expenseKindLabels[str(claim, "kind")] ?? "Klaim"}</dd></div>
          <div><dt>Status</dt><dd>{claimStatus.render?.(claim)}</dd></div>
          <div><dt>Tanggal posting</dt><dd>{showDate(str(claim, "postingDate"))}</dd></div>
          <div><dt>Dana kas kecil</dt><dd>{funds.find((f) => f.value === str(claim, "fundId"))?.label ?? (txt(claim, "fundName", "") || "—")}</dd></div>
          <div><dt>Rekening kas/bank</dt><dd>{banks.find((b) => b.value === str(claim, "bankAccountId"))?.label ?? (txt(claim, "bankAccountName", "") || (!str(claim, "fundId") ? "Utang reimbursement (2-1440)" : "—"))}</dd></div>
          <div><dt>Total pajak</dt><dd>{formatUnitPrice(str(claim, "taxTotal") || "0")}</dd></div>
          <div><dt>Total</dt><dd>{formatUnitPrice(str(claim, "kind") === "petty_cash_count" ? str(claim, "countedAmount") || "0" : str(claim, "grandTotal") || "0")}</dd></div>
          <div><dt>Catatan</dt><dd>{txt(claim, "notes")}</dd></div>
        </dl>
        {Array.isArray(claim.lines) && claim.lines.length > 0 && <div className="wide"><DataTable title="Baris beban" rows={claim.lines as Rec[]} columns={[
          { key: "expenseAccountName", label: "Akun beban", render: (row) => txt(row, "expenseAccountName") },
          { key: "description", label: "Keterangan", render: (row) => txt(row, "description") },
          { key: "taxCodeId", label: "Pajak", render: (row) => taxes.find((t) => t.value === str(row, "taxCodeId"))?.label ?? (txt(row, "taxCodeName", "") || "—") },
          { key: "amount", label: "Nominal", numeric: true, render: (row) => formatDecimal(str(row, "amount")) },
          { key: "taxAmount", label: "Nilai pajak", numeric: true, render: (row) => formatDecimal(str(row, "taxAmount") || "0") },
        ]} /></div>}
      </div>
      {claim.status === "draft" && (canCreate || canCancel) && <footer className="form-footer">
        <button type="button" className="button outline" onClick={() => { setDeleteTarget(claim); setClaim(undefined); }}>Hapus draf</button>
        {canCreate && <button type="button" className="button primary" onClick={() => editClaim(claim)}>Ubah draf</button>}
      </footer>}
    </Dialog>}
    {decision && <DocumentForm title={decision.action === "approve" ? "Setujui klaim" : "Tolak klaim"}
      description={decision.action === "approve" ? "Klaim yang disetujui dapat diposting." : "Klaim dikembalikan ke draf."}
      fields={decision.action === "reject" ? [{ name: "reason", label: "Alasan penolakan", kind: "textarea", required: true }] : []}
      submitLabel={decision.action === "approve" ? "Setujui" : "Tolak"} onClose={() => setDecision(undefined)}
      onSave={async ({ reason }) => {
        await api(`/expense-claims/${encodeURIComponent(decision.row.id)}/${decision.action}`, {
          method: "POST", body: JSON.stringify({ version: decision.row.version, reason }),
        });
        setNotice(decision.action === "approve" ? "Klaim disetujui." : "Klaim ditolak dan dikembalikan ke draf.");
        setDecision(undefined);
        setRevision((value) => value + 1);
      }} />}
    {cancelTarget && (
      <DocumentForm
        title="Batalkan klaim"
        description={cancelTarget.status === "posted" ? "Pembatalan akan membalik jurnal terkait." : "Klaim belum diposting, sehingga pembatalan tidak menyentuh buku besar."}
        submitLabel="Batalkan klaim"
        fields={[{ name: "reason", label: "Alasan pembatalan", kind: "textarea", required: true }]}
        onClose={() => setCancelTarget(null)}
        onSave={async (v) => {
          await api(`/expense-claims/${encodeURIComponent(cancelTarget.id)}/cancel`, {
            method: "POST",
            headers: { "Idempotency-Key": makeIdempotencyKey(`exp-cancel-${cancelTarget.id}`) },
            body: JSON.stringify({ version: cancelTarget.version ?? 1, reason: v.reason }),
          });
          setCancelTarget(null);
          setNotice("Klaim dibatalkan.");
          setRevision((x) => x + 1);
        }}
      />
    )}
    {deleteTarget && (
      <DocumentForm
        title="Hapus draf klaim"
        description="Draf klaim belum diposting dan akan dihapus permanen tanpa menyentuh buku besar."
        submitLabel="Hapus draf"
        fields={[]}
        onClose={() => setDeleteTarget(null)}
        onSave={async () => {
          await api(`/expense-claims/${encodeURIComponent(deleteTarget.id)}`, { method: "DELETE" });
          setDeleteTarget(null);
          setNotice("Draf klaim dihapus.");
          setRevision((x) => x + 1);
        }}
      />
    )}
  </>;
}
