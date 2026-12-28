"use client";

import { taxChoiceLabel } from "@/lib/display-labels";
import { showDate, today } from "@/lib/business-date";
import { DateInput } from "@/components/date-input";
import { Select } from "@/components/select";
import { useEffect, useState } from "react";
import { CircleAlert, Plus, ShieldAlert, Trash2 } from "lucide-react";
import { ResourceList, type ListConfig, type Pair, str } from "@/components/resource-list";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { api, apiAll, ApiError, has } from "@/lib/api";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { formatDecimal, parseIdrAmount } from "@/lib/decimal";
import { expenseKindLabels, makeIdempotencyKey } from "@/lib/finance-labels";
import { statusColumn } from "@/lib/screen-fields";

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
  draft: "Draft", pending_approval: "Menunggu persetujuan", approved: "Disetujui", posted: "Diposting", cancelled: "Dibatalkan",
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
    api<{ data: { id: string; name: string; email: string }[] }>("/users").then((r) => {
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
  const [revision, setRevision] = useState(0);
  const [kindFilter, setKindFilter] = useState("");
  const [creating, setCreating] = useState(false);
  const [cancelTarget, setCancelTarget] = useState<Rec | null>(null);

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
    api<{ data: { id: string; code: string; name: string; isGroup?: boolean }[] }>("/accounts").then((r) => {
      setAccounts((r.data ?? []).filter((a) => !a.isGroup).map((a) => ({ value: a.id, label: `${a.code} - ${a.name}` })));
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
        kind,
        branchId,
        fundId: fundId || null,
        bankAccountId: bankAccountId || null,
        postingDate,
        countedAmount: kind === "petty_cash_count" ? money(countedAmount || "0") : null,
        notes,
        lines: kind === "petty_cash_count" ? [] : lines.filter((l) => l.expenseAccountId && l.amount).map((l) => ({ ...l, amount: money(l.amount) })),
      };
      await api("/expense-claims", { method: "POST", body: JSON.stringify(payload) });
      setNotice("Draft klaim beban / kas kecil berhasil disimpan.");
      setCreating(false);
      setLines([{ expenseAccountId: "", description: "", amount: "", departmentId: "", projectId: "", taxCodeId: "" }]);
      setNotes("");
      setRevision((v) => v + 1);
    } catch (err) {
      setProblem(err instanceof ApiError ? err.message : "Gagal menyimpan klaim.");
    }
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
  const canCancel = has(user, "invoices_payments:cancel");

  return <>
    <PageHeader title={screen.title}>
      {canCreate && (
        <button type="button" className="button primary" onClick={() => setCreating((v) => !v)}>
          <Plus /> {creating ? "Tutup form" : "Buat klaim"}
        </button>
      )}
    </PageHeader>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {notice && <p className="notice" role="status">{notice}</p>}

    {creating && (
      <form onSubmit={saveClaim} style={{ borderBottom: "1px solid var(--border)", paddingBottom: 16, marginBottom: 16 }}>
        <div className="form-fields" style={{ maxWidth: 920 }}>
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
        </div>

        {kind !== "petty_cash_count" && (
          <div style={{ marginTop: 12 }}>
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 8 }}>
              <strong>Baris beban</strong>
              <button type="button" className="button" onClick={() => setLines((prev) => [...prev, { expenseAccountId: "", description: "", amount: "", departmentId: "", projectId: "", taxCodeId: "" }])}>
                <Plus /> Tambah baris
              </button>
            </div>
            {lines.map((line, idx) => (
              <div key={idx} className="form-fields" style={{ maxWidth: 960, marginBottom: 8, alignItems: "end" }}>
                <label className="form-field"><span>Akun beban *</span>
                  <Select value={line.expenseAccountId} onChange={(e) => setLines((p) => p.map((x, i) => (i === idx ? { ...x, expenseAccountId: e.target.value } : x)))} required>
                    <option value="">Pilih akun</option>
                    {accounts.map((a) => <option key={a.value} value={a.value}>{a.label}</option>)}
                  </Select></label>
                <label className="form-field"><span>Keterangan</span>
                  <input value={line.description} onChange={(e) => setLines((p) => p.map((x, i) => (i === idx ? { ...x, description: e.target.value } : x)))} /></label>
                <label className="form-field"><span>Nominal *</span>
                  <input value={line.amount} onChange={(e) => setLines((p) => p.map((x, i) => (i === idx ? { ...x, amount: e.target.value } : x)))} placeholder="0,00" required /></label>
                <label className="form-field"><span>Kode pajak</span>
                  <Select value={line.taxCodeId} onChange={(e) => setLines((p) => p.map((x, i) => (i === idx ? { ...x, taxCodeId: e.target.value } : x)))}>
                    <option value="">Tanpa pajak</option>
                    {taxes.map((t) => <option key={t.value} value={t.value}>{t.label}</option>)}
                  </Select></label>
                <button type="button" className="button icon-button" aria-label="Hapus baris" disabled={lines.length <= 1}
                  onClick={() => setLines((p) => p.filter((_, i) => i !== idx))}><Trash2 /></button>
              </div>
            ))}
          </div>
        )}
        <div className="inline-actions" style={{ marginTop: 12 }}>
          <button type="submit" className="button primary">Simpan draft</button>
          <button type="button" className="button" onClick={() => setCreating(false)}>Batal</button>
        </div>
      </form>
    )}

    <div className="form-fields" style={{ maxWidth: 340, marginBottom: 12 }}>
      <label className="form-field"><span>Jenis</span>
        <Select value={kindFilter} onChange={(e) => setKindFilter(e.target.value)}>
          <option value="">Semua jenis</option>
          {Object.entries(expenseKindLabels).map(([k, l]) => <option key={k} value={k}>{l}</option>)}
        </Select></label>
    </div>

    {!rows ? <EmptyState icon={CircleAlert} title="Memuat data…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Belum ada klaim beban" description="Buat klaim beban, pengisian kas kecil, hitung fisik, atau reimbursement." />
        : <DataTable rows={rows} title="Daftar beban, kas kecil & reimbursement" columns={[
          { key: "number", label: "Nomor", render: (r) => txt(r, "number", "Draft") },
          { key: "kind", label: "Jenis", render: (r) => expenseKindLabels[txt(r, "kind", "")] ?? txt(r, "kind") },
          { key: "postingDate", label: "Tanggal", render: (r) => showDate(txt(r, "postingDate", "")) },
          { key: "branchName", label: "Cabang", render: (r) => branches.find((b) => b.value === r.branchId)?.label ?? txt(r, "branchCode") },
          { key: "totalAmount", label: "Total", numeric: true, render: (r) => formatDecimal(str(r, "kind") === "petty_cash_count" ? str(r, "countedAmount") || "0" : str(r, "grandTotal") || "0") },
          { key: "status", label: "Status", render: (r) => claimStatus.render ? claimStatus.render(r) : txt(r, "status") },
          { key: "id", label: "Aksi", render: (r) => <span className="inline-actions">
            {r.status === "draft" && canCreate && <button type="button" className="button" onClick={() => void runAction(r, "submit")}>Ajukan</button>}
            {(r.status === "draft" || r.status === "approved") && canPost && <button type="button" className="button primary" onClick={() => void runAction(r, "post")}>Posting</button>}
            {r.status === "posted" && canCancel && <button type="button" className="button" onClick={() => setCancelTarget(r)}>Batalkan</button>}
          </span> },
        ]} />}

    {cancelTarget && (
      <DocumentForm
        title="Batalkan klaim"
        description="Pembatalan akan membalik jurnal terkait."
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
  </>;
}
