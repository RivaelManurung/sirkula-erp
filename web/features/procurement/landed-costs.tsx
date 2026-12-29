"use client";

import { today } from "@/lib/business-date";
import { useEffect, useState, useCallback } from "react";
import { CircleAlert, Plus, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { api, ApiError, has } from "@/lib/api";
import { loadAll } from "../catalog/options";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { formatDecimal } from "@/lib/decimal";
import { landedAllocationLabels, landedCostStatusLabels, makeF5IdempotencyKey } from "@/lib/distribution-labels";
import { Toast } from "@/components/toast";

type Rec = Record<string, unknown> & { id: string };
type Option = { id: string; code?: string; name?: string; number?: string };

export function LandedCostsScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [rows, setRows] = useState<Rec[]>();
  const [branches, setBranches] = useState<Option[]>([]);
  const [receipts, setReceipts] = useState<Option[]>([]);
  const [accounts, setAccounts] = useState<Option[]>([]);
  const [showCreate, setShowCreate] = useState(false);
  const [cancelTarget, setCancelTarget] = useState<Rec | null>(null);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    api<{ data: Option[] }>("/branches").then((r) => setBranches(r.data ?? [])).catch(() => undefined);
    loadAll<Option>("/goods-receipts?status=posted").then(setReceipts).catch(() => undefined);
    api<{ data: Option[] }>("/accounts?isGroup=false&active=true").then((r) => setAccounts(r.data ?? [])).catch(() => undefined);
  }, []);

  useEffect(() => {
    api<{ data: Rec[] }>("/landed-costs")
      .then((r) => { setRows(r.data ?? []); setProblem(""); })
      .catch((e: unknown) => { setRows([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat landed cost."); });
  }, [revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreate = has(user, ["inventory:create", "invoices_payments:create"]);
  const canPost = has(user, ["inventory:post", "invoices_payments:post"]);
  const canCancel = has(user, ["inventory:cancel", "invoices_payments:cancel"]);

  async function postDoc(row: Rec) {
    try {
      await api(`/landed-costs/${encodeURIComponent(row.id)}/post`, {
        method: "POST",
        headers: { "Idempotency-Key": makeF5IdempotencyKey("landed-post") },
        body: JSON.stringify({ version: Number(row.version ?? 1) }),
      });
      setNotice("Landed cost diposting ke nilai persediaan dan jurnal.");
      setRevision((x) => x + 1);
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal memposting landed cost.");
    }
  }

  return <>
    <PageHeader title={screen.title}>
      {canCreate && (
        <button type="button" className="button primary" onClick={() => setShowCreate(true)}>
          <Plus size={15} /> Tambah biaya perolehan
        </button>
      )}
    </PageHeader>

    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />

    {!rows ? <EmptyState icon={CircleAlert} title="Memuat landed cost…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Belum ada landed cost" description="Sebar biaya ongkir atau bea ke nilai barang penerimaan tanpa mengubah jumlah." />
        : <DataTable
            rows={rows}
            title="Daftar landed cost"
            columns={[
              { key: "number", label: "Nomor", render: (r) => String(r.number ?? "Draf") },
              { key: "postingDate", label: "Tanggal posting", render: (r) => String(r.postingDate ?? "—") },
              { key: "branchCode", label: "Cabang", render: (r) => branches.find((b) => b.id === r.branchId)?.name ?? String(r.branchCode ?? "—") },
              { key: "allocationMethod", label: "Metode alokasi", render: (r) => landedAllocationLabels[String(r.allocationMethod ?? "value")] ?? String(r.allocationMethod ?? "—") },
              { key: "totalCharges", label: "Total biaya", numeric: true, render: (r) => formatDecimal(String(r.totalCharges ?? "0")) },
              { key: "status", label: "Status", render: (r) => {
                const st = landedCostStatusLabels[String(r.status ?? "draft")] ?? { label: String(r.status ?? "draft") };
                return <Status tone={st.tone}>{st.label}</Status>;
              } },
              { key: "id", label: "Aksi", render: (r) => (
                <div style={{ display: "flex", gap: 6 }}>
                  {canPost && r.status === "draft" && (
                    <button type="button" className="button primary" onClick={() => void postDoc(r)}>Posting</button>
                  )}
                  {canCancel && r.status === "posted" && (
                    <button type="button" className="button" onClick={() => setCancelTarget(r)}>Batalkan</button>
                  )}
                </div>
              ) },
            ]}
          />}

    {showCreate && (
      <DocumentForm
        title="Tambah biaya perolehan"
        submitLabel="Simpan Draf"
        fields={[
          { name: "branchId", label: "Cabang", kind: "select", required: true, value: branches[0]?.id ?? "", options: branches.map((b) => ({ value: b.id, label: b.name ?? b.code ?? "" })) },
          { name: "postingDate", label: "Tanggal posting", kind: "date", required: true, value: today() },
          {
            name: "allocationMethod",
            label: "Metode alokasi",
            kind: "select",
            required: true,
            value: "value",
            options: Object.entries(landedAllocationLabels).map(([value, label]) => ({ value, label })),
          },
          { name: "receiptId", label: "Penerimaan barang", kind: "select", required: true, options: receipts.map((gr) => ({ value: gr.id, label: String(gr.number || "Draf") })) },
          { name: "chargeDescription", label: "Keterangan biaya", required: true, value: "Ongkir / Bea masuk" },
          { name: "expenseAccountId", label: "Akun biaya landed", kind: "select", required: true, options: accounts.map((a) => ({ value: a.id, label: a.code ? `${a.code} — ${a.name}` : String(a.name ?? "") })) },
          { name: "chargeAmount", label: "Nominal biaya", kind: "decimal", required: true, value: "0.00" },
          { name: "notes", label: "Catatan", kind: "textarea", value: "" },
        ]}
        onClose={() => setShowCreate(false)}
        onSave={async (v) => {
          await api("/landed-costs", {
            method: "POST",
            body: JSON.stringify({
              branchId: v.branchId,
              postingDate: v.postingDate,
              allocationMethod: v.allocationMethod,
              receiptIds: [v.receiptId],
              charges: [{ description: v.chargeDescription, expenseAccountId: v.expenseAccountId, amount: v.chargeAmount }],
              notes: v.notes,
            }),
          });
          setShowCreate(false);
          setNotice("Draf landed cost berhasil dibuat.");
          setRevision((x) => x + 1);
        }}
      />
    )}

    {cancelTarget && (
      <DocumentForm
        title={`Batalkan biaya perolehan: ${String(cancelTarget.number ?? "")}`}
        submitLabel="Batalkan"
        fields={[{ name: "reason", label: "Alasan pembatalan", kind: "textarea", required: true, value: "" }]}
        onClose={() => setCancelTarget(null)}
        onSave={async (v) => {
          await api(`/landed-costs/${encodeURIComponent(cancelTarget.id)}/cancel`, {
            method: "POST",
            headers: { "Idempotency-Key": makeF5IdempotencyKey("landed-cancel") },
            body: JSON.stringify({ version: Number(cancelTarget.version ?? 1), reason: v.reason }),
          });
          setCancelTarget(null);
          setNotice("Landed cost dibatalkan.");
          setRevision((x) => x + 1);
        }}
      />
    )}
  </>;
}
