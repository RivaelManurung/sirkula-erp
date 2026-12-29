"use client";

import { today } from "@/lib/business-date";
import { useEffect, useState, useCallback } from "react";
import { CircleAlert, Plus, ShieldAlert, Sparkles } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { api, ApiError, has } from "@/lib/api";
import { loadAll } from "./options";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { formatDecimal, formatQty } from "@/lib/decimal";
import { promoTypeLabels } from "@/lib/distribution-labels";
import { Toast } from "@/components/toast";

type Rec = Record<string, unknown> & { id: string };
type Option = { id: string; code?: string; sku?: string; name: string };

export function PromosScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [rows, setRows] = useState<Rec[]>();
  const [items, setItems] = useState<Option[]>([]);
  const [showCreate, setShowCreate] = useState(false);
  const [showEval, setShowEval] = useState(false);
  const [evalResult, setEvalResult] = useState<Rec[] | null>(null);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    loadAll<Option>("/items").then(setItems).catch(() => undefined);
  }, []);

  useEffect(() => {
    api<{ data: Rec[] }>("/promos")
      .then((r) => { setRows(r.data ?? []); setProblem(""); })
      .catch((e: unknown) => { setRows([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat aturan promo."); });
  }, [revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreate = has(user, ["sales_orders:create", "pricing:create"]);

  return <>
    <PageHeader title={screen.title}>
      <div style={{ display: "flex", gap: 8 }}>
        <button type="button" className="button" onClick={() => setShowEval(true)}><Sparkles size={14} /> Uji Promo</button>
        {canCreate && (
          <button type="button" className="button primary" onClick={() => setShowCreate(true)}>
            <Plus size={15} /> Tambah promo
          </button>
        )}
      </div>
    </PageHeader>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />
    {!rows ? <EmptyState icon={CircleAlert} title="Memuat aturan promo…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Belum ada aturan promo" description="Atur diskon persen, diskon nominal, atau gratis barang beserta prioritas dan penggabungannya." />
        : <DataTable rows={rows} title="Daftar aturan promo" columns={[
          { key: "code", label: "Kode", render: (r) => String(r.code ?? "—") },
          { key: "name", label: "Nama promo", render: (r) => String(r.name ?? "—") },
          { key: "promoType", label: "Jenis", render: (r) => promoTypeLabels[String(r.promoType ?? "")] ?? String(r.promoType ?? "—") },
          { key: "minQty", label: "Jumlah minimum", numeric: true, render: (r) => formatQty(String(r.minQty ?? "0")) },
          { key: "minAmount", label: "Min nilai", numeric: true, render: (r) => formatDecimal(String(r.minAmount ?? "0")) },
          { key: "priority", label: "Prioritas", numeric: true, render: (r) => String(r.priority ?? 0) },
          { key: "stackable", label: "Gabung", render: (r) => r.stackable ? "Ya" : "Tidak" },
          { key: "active", label: "Status", render: (r) => r.active === false ? <Status tone="bad">Nonaktif</Status> : <Status tone="good">Aktif</Status> },
        ]} />}

    {evalResult && (
      <section style={{ marginTop: 20, borderTop: "1px solid var(--border)", paddingTop: 16 }}>
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 8 }}>
          <h2 style={{ margin: 0, fontSize: 15 }}>Hasil simulasi promo</h2>
          <button type="button" className="button" onClick={() => setEvalResult(null)}>Tutup</button>
        </div>
        {evalResult.length === 0 ? <p className="muted">Tidak ada promo yang cocok dengan transaksi ini.</p> : (
          <DataTable rows={evalResult} title="Promo diterapkan" columns={[
            { key: "code", label: "Kode", render: (r) => String(r.code ?? "—") },
            { key: "name", label: "Nama promo", render: (r) => String(r.name ?? "—") },
            { key: "discountAmount", label: "Potongan", numeric: true, render: (r) => formatDecimal(String(r.discountAmount ?? "0")) },
            { key: "freeQty", label: "Jumlah gratis", numeric: true, render: (r) => formatQty(String(r.freeQty ?? "0")) },
          ]} />
        )}
      </section>
    )}

    {showCreate && (
      <DocumentForm
        title="Tambah Aturan Promo"
        submitLabel="Simpan Promo"
        fields={[
          { name: "code", label: "Kode promo", required: true, value: "" },
          { name: "name", label: "Nama promo", required: true, value: "" },
          { name: "promoType", label: "Jenis promo", kind: "select", required: true, value: "percent_discount", options: Object.entries(promoTypeLabels).map(([value, label]) => ({ value, label })) },
          { name: "minQty", label: "Jumlah minimum", kind: "decimal", value: "0.00" },
          { name: "minAmount", label: "Min nilai belanja", kind: "decimal", value: "0.00" },
          { name: "discountPercent", label: "Diskon persen", kind: "decimal", value: "0.00" },
          { name: "discountAmount", label: "Diskon nominal", kind: "decimal", value: "0.00" },
          { name: "freeItemId", label: "Barang gratis (opsional)", kind: "select", value: "", options: [{ value: "", label: "Tidak ada" }, ...items.map((i) => ({ value: i.id, label: i.sku || i.code ? `${i.sku || i.code} — ${i.name}` : i.name }))] },
          { name: "freeQty", label: "Jumlah gratis", kind: "decimal", value: "0.00" },
          { name: "priority", label: "Prioritas", kind: "integer", value: "10" },
          { name: "stackable", label: "Boleh digabung promo lain", kind: "check", value: false },
          { name: "startDate", label: "Mulai berlaku", kind: "date", required: true, value: today() },
          { name: "endDate", label: "Berakhir", kind: "date", value: "" },
        ]}
        onClose={() => setShowCreate(false)}
        onSave={async (v) => {
          await api("/promos", {
            method: "POST",
            body: JSON.stringify({
              code: v.code,
              name: v.name,
              promoType: v.promoType,
              minQty: v.minQty,
              minAmount: v.minAmount,
              discountPercent: v.discountPercent,
              discountAmount: v.discountAmount,
              freeItemId: v.freeItemId || undefined,
              freeQty: v.freeQty,
              priority: parseInt(String(v.priority ?? "0"), 10),
              stackable: Boolean(v.stackable === true || v.stackable === "true"),
              startDate: v.startDate,
              endDate: v.endDate || undefined,
              active: true,
            }),
          });
          setShowCreate(false);
          setNotice("Aturan promo berhasil dibuat.");
          setRevision((x) => x + 1);
        }}
      />
    )}

    {showEval && (
      <DocumentForm
        title="Simulasi Evaluasi Promo"
        submitLabel="Hitung"
        fields={[
          { name: "date", label: "Tanggal transaksi", kind: "date", required: true, value: today() },
          { name: "qty", label: "Total jumlah", kind: "decimal", required: true, value: "10.00" },
          { name: "amount", label: "Subtotal nilai", kind: "decimal", required: true, value: "1000000.00" },
          { name: "itemId", label: "Barang (opsional)", kind: "select", value: "", options: items.map((i) => ({ value: i.id, label: i.sku ? `${i.sku} — ${i.name}` : i.name })) },
        ]}
        onClose={() => setShowEval(false)}
        onSave={async (v) => {
          const res = await api<{ data: { appliedPromos?: Rec[] } }>("/promos/evaluate", {
            method: "POST",
            body: JSON.stringify({ date: v.date, qty: v.qty, amount: v.amount, itemId: v.itemId }),
          });
          const list = res.data?.appliedPromos ?? [];
          setEvalResult(list.map((x, idx) => ({ ...x, id: String(idx) })));
          setShowEval(false);
        }}
      />
    )}
  </>;
}
