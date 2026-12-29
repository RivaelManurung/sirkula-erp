"use client";

import { today } from "@/lib/business-date";
import { DateInput } from "@/components/date-input";
import { Select } from "@/components/select";
import { useEffect, useState, useCallback } from "react";
import { CircleAlert, Plus, ShieldAlert, Trash2 } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { Dialog } from "@/components/dialog";
import { DocumentForm } from "@/components/document-form";
import { api, apiAll, ApiError, has } from "@/lib/api";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { compareDecimal, formatDecimal, parseIdrAmount, sumDecimals } from "@/lib/decimal";
import { buildPaymentBatchPayload, paymentBatchStatusLabels } from "@/lib/finance-labels";
import { Toast } from "@/components/toast";

type Rec = Record<string, unknown> & { id: string };
type Option = { value: string; label: string };

const txt = (r: Rec, k: string, fallback = "—") => {
  const v = r[k];
  return v == null || v === "" ? fallback : String(v);
};

function findScreen(path: string) {
  return screens.find((item) => item.path === path);
}

export function PaymentBatchesScreen({ path }: { path: string }) {
  const screen = findScreen(path);
  const user = useSession();
  const [rows, setRows] = useState<Rec[]>();
  const [branches, setBranches] = useState<Option[]>([]);
  const [banks, setBanks] = useState<Option[]>([]);
  const [bills, setBills] = useState<Rec[]>([]);
  const [creating, setCreating] = useState(false);
  const [cancelTarget, setCancelTarget] = useState<Rec | null>(null);
  const [rejectTarget, setRejectTarget] = useState<Rec | null>(null);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);

  const [branchId, setBranchId] = useState("");
  const [bankAccountId, setBankAccountId] = useState("");
  const [paymentDate, setPaymentDate] = useState(() => today());
  const [notes, setNotes] = useState("");
  const [items, setItems] = useState<{ billId: string; vendorId: string; amount: string }[]>([
    { billId: "", vendorId: "", amount: "" },
  ]);

  useEffect(() => {
    api<{ data: { id: string; name: string }[] }>("/branches").then((r) => {
      const opts = (r.data ?? []).map((b) => ({ value: b.id, label: b.name }));
      setBranches(opts);
      if (opts[0] && !branchId) setBranchId(opts[0].value);
    }).catch(() => undefined);
    api<{ data: { id: string; code: string; name: string }[] }>("/bank-accounts").then((r) => {
      const opts = (r.data ?? []).map((b) => ({ value: b.id, label: `${b.code} - ${b.name}` }));
      setBanks(opts);
      if (opts[0] && !bankAccountId) setBankAccountId(opts[0].value);
    }).catch(() => undefined);
    // Daftar tagihan tidak menghitung sisa; sisanya diambil dari buku pembantu utang.
    Promise.all([
      apiAll<Rec>("/vendor-bills?status=posted"),
      apiAll<Rec>("/open-items?kind=payable").catch(() => ({ data: [] as Rec[] })),
    ]).then(([billList, items]) => {
      const entries = new Map<string, string[]>();
      for (const entry of items.data) {
        if (entry.targetType !== "vendor_bill") continue;
        const key = String(entry.targetId);
        entries.set(key, [...(entries.get(key) ?? []), String(entry.amount)]);
      }
      setBills(billList.data.flatMap((bill) => {
        const amounts = entries.get(String(bill.id));
        const outstanding = amounts ? sumDecimals(amounts) : "";
        return amounts && compareDecimal(outstanding, "0") <= 0 ? [] : [{ ...bill, id: String(bill.id), outstanding }];
      }));
    }).catch(() => undefined);
  }, []);

  useEffect(() => {
    apiAll<Rec>("/payment-batches")
      .then((r) => { setRows((r.data ?? []).map((x) => ({ ...x, id: String(x.id) }))); setProblem(""); })
      .catch((e: unknown) => { setRows([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat batch pembayaran."); });
  }, [revision]);

  async function saveBatch(e: React.FormEvent) {
    e.preventDefault();
    setProblem(""); setNotice("");
    const parsed = items.map((item) => ({ ...item, amount: item.amount ? parseIdrAmount(item.amount) : "" }));
    if (parsed.some((item) => item.amount === null)) {
      setProblem("Nominal bayar harus berupa angka, contoh 1.500.000,00.");
      return;
    }
    const payload = buildPaymentBatchPayload({ branchId, bankAccountId, paymentDate, notes, items: parsed as typeof items });
    if (!payload.items.length) {
      setProblem("Tambahkan minimal satu tagihan dengan nominal lebih dari 0.");
      return;
    }
    try {
      await api("/payment-batches", { method: "POST", body: JSON.stringify(payload) });
      setNotice("Usulan batch pembayaran disimpan sebagai draf.");
      setCreating(false);
      setNotes("");
      setItems([{ billId: "", vendorId: "", amount: "" }]);
      setRevision((v) => v + 1);
    } catch (err) {
      setProblem(err instanceof ApiError ? err.message : "Gagal menyimpan batch pembayaran.");
    }
  }

  async function act(row: Rec, action: "submit" | "approve" | "generate-drafts") {
    setProblem(""); setNotice("");
    try {
      await api(`/payment-batches/${encodeURIComponent(row.id)}/${action}`, {
        method: "POST",
        body: JSON.stringify({ version: row.version ?? 1 }),
      });
      setNotice(
        action === "submit" ? "Batch diajukan untuk persetujuan."
          : action === "approve" ? "Batch disetujui."
            : "Draf pembayaran pemasok berhasil dibuat (belum diposting).",
      );
      setRevision((v) => v + 1);
    } catch (err) {
      setProblem(err instanceof ApiError ? err.message : "Aksi batch gagal.");
    }
  }

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreate = has(user, "invoices_payments:create");
  const canApprove = has(user, "invoices_payments:approve");
  const canCancel = has(user, "invoices_payments:cancel");

  return <>
    <PageHeader title={screen.title}>
      {canCreate && (
        <button type="button" className="button primary" onClick={() => { setProblem(""); setCreating(true); }}>
          <Plus /> Buat batch
        </button>
      )}
    </PageHeader>
    <p className="muted" style={{ marginBottom: 12 }}>
      Batch pembayaran menghasilkan dokumen pembayaran berstatus <strong>Draf</strong>.
    </p>
    {!creating && problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />

    {creating && <Dialog trackChanges size="wide" title="Buat batch" onClose={() => setCreating(false)}>
      <form onSubmit={saveBatch}>
        <div className="form-fields">
          {problem && <div className="form-message wide" role="alert">{problem}</div>}
          <label className="form-field"><span>Cabang *</span>
            <Select value={branchId} onChange={(e) => setBranchId(e.target.value)} required>
              <option value="">Pilih cabang</option>
              {branches.map((b) => <option key={b.value} value={b.value}>{b.label}</option>)}
            </Select></label>
          <label className="form-field"><span>Rekening kas/bank *</span>
            <Select value={bankAccountId} onChange={(e) => setBankAccountId(e.target.value)} required>
              <option value="">Pilih rekening</option>
              {banks.map((b) => <option key={b.value} value={b.value}>{b.label}</option>)}
            </Select></label>
          <label className="form-field"><span>Tanggal bayar *</span>
            <DateInput value={paymentDate} onChange={(e) => setPaymentDate(e.target.value)} required /></label>
          <label className="form-field"><span>Catatan</span>
            <input value={notes} onChange={(e) => setNotes(e.target.value)} /></label>
          <div className="wide" style={{ display: "grid", gap: 8, paddingTop: 8, borderTop: "1px solid var(--border)" }}>
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center" }}>
              <strong>Daftar tagihan pemasok</strong>
              <button type="button" className="button" onClick={() => setItems((p) => [...p, { billId: "", vendorId: "", amount: "" }])}><Plus /> Tambah tagihan</button>
            </div>
            {items.map((item, idx) => (
              <div key={idx} className="form-fields" style={{ padding: 0, alignItems: "end" }}>
                <label className="form-field"><span>Tagihan *</span>
                  <Select value={item.billId} onChange={(e) => {
                    const bill = bills.find((b) => b.id === e.target.value);
                    setItems((p) => p.map((x, i) => (i === idx ? {
                      billId: e.target.value,
                      vendorId: String(bill?.vendorId ?? ""),
                      amount: bill?.outstanding ? formatDecimal(String(bill.outstanding)) : "",
                    } : x)));
                  }} required>
                    <option value="">Pilih tagihan terposting</option>
                    {bills.map((b) => (
                      <option key={b.id} value={b.id}>
                        {String(b.number || b.vendorBillNo || "Belum bernomor")} — {String(b.vendorName ?? "")}{b.outstanding ? ` (sisa ${formatDecimal(String(b.outstanding))})` : ""}
                      </option>
                    ))}
                  </Select></label>
                <label className="form-field"><span>Nominal bayar *</span>
                  <input value={item.amount} onChange={(e) => setItems((p) => p.map((x, i) => (i === idx ? { ...x, amount: e.target.value } : x)))} required /></label>
                <button type="button" className="button icon-button" aria-label="Hapus baris" disabled={items.length <= 1}
                  onClick={() => setItems((p) => p.filter((_, i) => i !== idx))}><Trash2 /></button>
              </div>
            ))}
          </div>
        </div>
        <footer className="form-footer">
          <button type="button" className="button outline" onClick={() => setCreating(false)}>Batal</button>
          <button type="submit" className="button primary">Simpan draf batch</button>
        </footer>
      </form>
    </Dialog>}

    {!rows ? <EmptyState icon={CircleAlert} title="Memuat data…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Belum ada batch pembayaran" description="Susun usulan pembayaran pemasok untuk disetujui bersama." />
        : <DataTable listTools rows={rows} title="Daftar batch pembayaran pemasok" columns={[
          { key: "number", label: "Nomor", render: (r) => txt(r, "number", "Belum bernomor") },
          { key: "paymentDate", label: "Tanggal bayar", render: (r) => txt(r, "paymentDate") },
          { key: "bankAccountName", label: "Rekening", render: (r) => txt(r, "bankAccountName") },
          { key: "totalAmount", label: "Total", numeric: true, render: (r) => formatDecimal(String(r.totalAmount ?? "0")) },
          { key: "status", label: "Status", render: (r) => {
            const st = paymentBatchStatusLabels[String(r.status)] ?? { label: "—" };
            return <Status tone={st.tone}>{st.label}</Status>;
          } },
          { key: "id", label: "Aksi", render: (r) => <span className="inline-actions">
            {r.status === "draft" && canCreate && <button type="button" className="button" onClick={() => void act(r, "submit")}>Ajukan</button>}
            {r.status === "pending_approval" && canApprove && <>
              <button type="button" className="button primary" onClick={() => void act(r, "approve")}>Setujui</button>
              <button type="button" className="button" onClick={() => setRejectTarget(r)}>Tolak</button>
            </>}
            {r.status === "approved" && canCreate && <button type="button" className="button primary" onClick={() => void act(r, "generate-drafts")}>Buat draf pembayaran</button>}
            {(r.status === "draft" || r.status === "pending_approval" || r.status === "approved") && canCancel && (
              <button type="button" className="button" onClick={() => setCancelTarget(r)}>Batalkan</button>
            )}
          </span> },
        ]} />}

    {rejectTarget && (
      <DocumentForm
        title="Tolak batch pembayaran"
        submitLabel="Tolak"
        fields={[{ name: "reason", label: "Alasan penolakan", kind: "textarea", required: true }]}
        onClose={() => setRejectTarget(null)}
        onSave={async (v) => {
          await api(`/payment-batches/${encodeURIComponent(rejectTarget.id)}/reject`, {
            method: "POST",
            body: JSON.stringify({ version: rejectTarget.version ?? 1, reason: v.reason }),
          });
          setRejectTarget(null);
          setNotice("Batch ditolak.");
          setRevision((x) => x + 1);
        }}
      />
    )}
    {cancelTarget && (
      <DocumentForm
        title="Batalkan batch pembayaran"
        submitLabel="Batalkan"
        fields={[{ name: "reason", label: "Alasan pembatalan", kind: "textarea", required: true }]}
        onClose={() => setCancelTarget(null)}
        onSave={async (v) => {
          await api(`/payment-batches/${encodeURIComponent(cancelTarget.id)}/cancel`, {
            method: "POST",
            body: JSON.stringify({ version: cancelTarget.version ?? 1, reason: v.reason }),
          });
          setCancelTarget(null);
          setNotice("Batch dibatalkan.");
          setRevision((x) => x + 1);
        }}
      />
    )}
  </>;
}
