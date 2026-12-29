"use client";

import { showDate, today } from "@/lib/business-date";
import { useEffect, useState, useCallback } from "react";
import { CircleAlert, Plus, Scale, Send, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { api, ApiError, has } from "@/lib/api";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { formatDecimal, formatQty } from "@/lib/decimal";
import { makeF5IdempotencyKey, rfqStatusLabels } from "@/lib/distribution-labels";
import { itemOptions, loadAll, type ItemOption } from "../catalog/options";
import { quoteBody, rfqBody } from "./payload";
import { Toast } from "@/components/toast";

type Rec = Record<string, unknown> & { id: string };
type Option = { id: string; code?: string; name: string };
type RfqLine = { id: string; itemName?: string; sku?: string; qty: string; uomCode?: string };
type RfqDetail = { id: string; number?: string; version: number; lines?: RfqLine[]; vendors?: { vendorId: string; vendorName?: string }[] };
type Price = { vendorId: string; vendorName: string; unitPrice: string; lineTotal: string; leadTimeDays: number; paymentTerms?: string; isLowest: boolean };
type Comparison = {
  lines?: { rfqLineId: string; itemName: string; qty: string; uomCode: string; vendorPrices?: Price[] }[];
  vendorTotals?: { vendorId: string; vendorName: string; totalAmount: string; leadTimeDays: number; paymentTerms?: string; isLowest: boolean }[];
};

export function RfqsScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [rows, setRows] = useState<Rec[]>();
  const [branches, setBranches] = useState<Option[]>([]);
  const [vendors, setVendors] = useState<Option[]>([]);
  const [items, setItems] = useState<ItemOption[]>([]);
  const [uoms, setUoms] = useState<Option[]>([]);
  const [showCreate, setShowCreate] = useState(false);
  const [quoteTarget, setQuoteTarget] = useState<RfqDetail | null>(null);
  const [compareData, setCompareData] = useState<{ rfq: Rec; comparison: Comparison } | null>(null);
  const [cancelTarget, setCancelTarget] = useState<Rec | null>(null);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    api<{ data: Option[] }>("/branches").then((r) => setBranches(r.data ?? [])).catch(() => undefined);
    loadAll<Option>("/parties?kind=supplier").then(setVendors).catch(() => undefined);
    loadAll<ItemOption>("/items").then(setItems).catch(() => undefined);
    api<{ data: Option[] }>("/uoms").then((r) => setUoms(r.data ?? [])).catch(() => undefined);
  }, []);

  useEffect(() => {
    api<{ data: Rec[] }>("/rfqs")
      .then((r) => { setRows(r.data ?? []); setProblem(""); })
      .catch((e: unknown) => { setRows([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat RFQ."); });
  }, [revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreate = has(user, "purchase_orders:create");
  const canCancel = has(user, "purchase_orders:cancel");

  async function openCompare(row: Rec) {
    try {
      const res = await api<{ data: Comparison }>(`/rfqs/${encodeURIComponent(row.id)}/compare`);
      setCompareData({ rfq: row, comparison: res.data ?? {} });
      setProblem("");
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal memuat perbandingan RFQ.");
    }
  }

  // Daftar RFQ tidak memuat baris dan pemasok; ambil detail sebelum mencatat penawaran.
  async function openQuote(row: Rec) {
    try {
      const res = await api<{ data: RfqDetail }>(`/rfqs/${encodeURIComponent(row.id)}`);
      setQuoteTarget(res.data);
      setProblem("");
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal memuat RFQ.");
    }
  }

  async function sendRfq(row: Rec) {
    try {
      await api(`/rfqs/${encodeURIComponent(row.id)}/send`, {
        method: "POST",
        headers: { "Idempotency-Key": makeF5IdempotencyKey("rfq-send") },
        body: JSON.stringify({ version: Number(row.version ?? 1) }),
      });
      setCompareData(null);
      setNotice("RFQ ditandai terkirim ke pemasok.");
      setRevision((x) => x + 1);
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal mengirim RFQ.");
    }
  }

  async function awardVendor(rfq: Rec, vendorId: string) {
    try {
      const current = await api<{ data: RfqDetail }>(`/rfqs/${encodeURIComponent(rfq.id)}`);
      await api(`/rfqs/${encodeURIComponent(rfq.id)}/award`, {
        method: "POST",
        headers: { "Idempotency-Key": makeF5IdempotencyKey("rfq-award") },
        body: JSON.stringify({ version: current.data.version, vendorId }),
      });
      setCompareData(null);
      setNotice("Penawaran dipilih dan draf pesanan pembelian telah dibuat.");
      setRevision((x) => x + 1);
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal memilih pemenang RFQ.");
    }
  }

  const priceRows = (compareData?.comparison.lines ?? []).flatMap((line) => (line.vendorPrices ?? []).map((price) => ({
    ...price, id: `${line.rfqLineId}-${price.vendorId}`, itemName: line.itemName, qty: line.qty, uomCode: line.uomCode,
  })));
  const totalRows = (compareData?.comparison.vendorTotals ?? []).map((total) => ({ ...total, id: total.vendorId }));
  const quoteVendors = quoteTarget?.vendors?.length
    ? quoteTarget.vendors.map((v) => ({ value: v.vendorId, label: v.vendorName || vendors.find((p) => p.id === v.vendorId)?.name || "Pemasok" }))
    : vendors.map((p) => ({ value: p.id, label: p.name }));

  return <>
    <PageHeader title={screen.title}>
      {canCreate && (
        <button type="button" className="button primary" onClick={() => setShowCreate(true)}>
          <Plus size={15} /> Buat RFQ
        </button>
      )}
    </PageHeader>

    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />

    {!rows ? <EmptyState icon={CircleAlert} title="Memuat RFQ…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Belum ada RFQ" description="Buat permintaan penawaran (RFQ) untuk membandingkan harga dan lead time beberapa pemasok." />
        : <DataTable
            rows={rows}
            title="Daftar RFQ"
            columns={[
              { key: "number", label: "Nomor", render: (r) => String(r.number ?? r.docNo ?? "Draf") },
              { key: "docDate", label: "Tanggal", render: (r) => showDate(String(r.docDate ?? "")) },
              { key: "branchCode", label: "Cabang", render: (r) => branches.find((b) => b.id === r.branchId)?.name ?? String(r.branchCode ?? "—") },
              { key: "notes", label: "Catatan", render: (r) => String(r.notes ?? "—") },
              { key: "status", label: "Status", render: (r) => {
                const st = rfqStatusLabels[String(r.status ?? "draft")] ?? { label: String(r.status ?? "draft") };
                return <Status tone={st.tone}>{st.label}</Status>;
              } },
              { key: "id", label: "Aksi", render: (r) => (
                <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
                  {canCreate && r.status === "draft" && (
                    <button type="button" className="button" onClick={() => void sendRfq(r)}><Send size={13} /> Kirim</button>
                  )}
                  {canCreate && (r.status === "draft" || r.status === "sent") && (
                    <button type="button" className="button" onClick={() => void openQuote(r)}>+ Penawaran</button>
                  )}
                  <button type="button" className="button" onClick={() => void openCompare(r)}><Scale size={13} /> Bandingkan</button>
                  {canCancel && (r.status === "draft" || r.status === "sent") && (
                    <button type="button" className="button" onClick={() => setCancelTarget(r)}>Batalkan</button>
                  )}
                </div>
              ) },
            ]}
          />}

    {compareData && (
      <section style={{ marginTop: 24, borderTop: "1px solid var(--border)", paddingTop: 16 }}>
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 12 }}>
          <h2 style={{ margin: 0, fontSize: 15 }}>Perbandingan Penawaran: {String(compareData.rfq.number ?? "RFQ")}</h2>
          <button type="button" className="button" onClick={() => setCompareData(null)}>Tutup</button>
        </div>
        {totalRows.length === 0 ? (
          <p className="muted">Belum ada penawaran masuk untuk dibandingkan.</p>
        ) : (<>
          <DataTable
            rows={priceRows}
            title="Harga per baris"
            columns={[
              { key: "itemName", label: "Barang", render: (r) => String(r.itemName ?? "—") },
              { key: "qty", label: "Jumlah", numeric: true, render: (r) => `${formatQty(String(r.qty))} ${String(r.uomCode ?? "")}` },
              { key: "vendorName", label: "Pemasok", render: (r) => String(r.vendorName ?? "—") },
              { key: "unitPrice", label: "Harga satuan", numeric: true, render: (r) => formatDecimal(String(r.unitPrice)) },
              { key: "lineTotal", label: "Jumlah", numeric: true, render: (r) => formatDecimal(String(r.lineTotal)) },
              { key: "isLowest", label: "Termurah", render: (r) => r.isLowest ? <Status tone="good">Termurah</Status> : "—" },
            ]}
          />
          <DataTable
            rows={totalRows}
            title="Total per pemasok"
            columns={[
              { key: "vendorName", label: "Pemasok", render: (r) => String(r.vendorName ?? "—") },
              { key: "totalAmount", label: "Total", numeric: true, render: (r) => formatDecimal(String(r.totalAmount)) },
              { key: "leadTimeDays", label: "Waktu tunggu (hari)", numeric: true, render: (r) => String(r.leadTimeDays ?? 0) },
              { key: "paymentTerms", label: "Syarat bayar", render: (r) => String(r.paymentTerms || "—") },
              { key: "id", label: "Pilih", render: (r) => canCreate && compareData.rfq.status === "sent" ? (
                <button type="button" className="button primary" onClick={() => void awardVendor(compareData.rfq, String(r.vendorId))}>Pilih & Buat PO</button>
              ) : "—" },
            ]}
          />
          {compareData.rfq.status === "draft" && <p className="muted" style={{ fontSize: 12 }}>Kirim RFQ dulu sebelum memilih pemenang.</p>}
        </>)}
      </section>
    )}

    {showCreate && (
      <DocumentForm
        title="Buat RFQ Baru"
        submitLabel="Simpan RFQ"
        fields={[
          { name: "branchId", label: "Cabang", kind: "select", required: true, value: branches[0]?.id ?? "", options: branches.map((b) => ({ value: b.id, label: b.name })) },
          { name: "docDate", label: "Tanggal", kind: "date", required: true, value: today() },
          { name: "itemId", label: "Barang utama", kind: "select", required: true, value: items[0]?.id ?? "", options: itemOptions(items) },
          { name: "uomId", label: "Satuan", kind: "select", value: "", options: [{ value: "", label: "Satuan dasar barang" }, ...uoms.map((u) => ({ value: u.id, label: u.code ? `${u.code} — ${u.name}` : u.name }))] },
          { name: "qty", label: "Jumlah diminta", kind: "decimal", required: true, value: "10.00" },
          { name: "vendorIds", label: "Pemasok yang diundang", kind: "multi", value: [], options: vendors.map((p) => ({ value: p.id, label: p.name })) },
          { name: "notes", label: "Catatan", kind: "textarea", value: "" },
        ]}
        onClose={() => setShowCreate(false)}
        onSave={async (v) => {
          const body = rfqBody(v, items);
          if (!body.vendorIds.length) throw new Error("Pilih minimal satu pemasok.");
          await api("/rfqs", { method: "POST", body: JSON.stringify(body) });
          setShowCreate(false);
          setNotice("RFQ berhasil dibuat.");
          setRevision((x) => x + 1);
        }}
      />
    )}

    {quoteTarget && (
      <DocumentForm
        title={`Tambah Penawaran Pemasok: ${String(quoteTarget.number || "RFQ")}`}
        submitLabel="Simpan Penawaran"
        fields={[
          { name: "vendorId", label: "Pemasok", kind: "select", required: true, value: quoteVendors[0]?.value ?? "", options: quoteVendors },
          { name: "quoteDate", label: "Tanggal penawaran", kind: "date", required: true, value: today() },
          ...(quoteTarget.lines ?? []).map((line) => ({
            name: `price_${line.id}`, label: `Harga satuan ${line.itemName ?? line.sku ?? "barang"} (${formatQty(line.qty)} ${line.uomCode ?? ""})`, kind: "decimal" as const, value: "",
          })),
          { name: "leadTimeDays", label: "Waktu tunggu (hari)", kind: "integer", required: true, value: "7" },
          { name: "paymentTerms", label: "Syarat pembayaran", value: "NET 30" },
          { name: "notes", label: "Catatan", kind: "textarea", value: "" },
        ]}
        onClose={() => setQuoteTarget(null)}
        onSave={async (v) => {
          const body = quoteBody(v, quoteTarget.lines ?? []);
          if (!body.lines.length) throw new Error("Isi harga minimal satu baris.");
          await api(`/rfqs/${encodeURIComponent(quoteTarget.id)}/quotes`, { method: "POST", body: JSON.stringify(body) });
          setQuoteTarget(null);
          setCompareData(null);
          setNotice("Penawaran pemasok berhasil dicatat.");
          setRevision((x) => x + 1);
        }}
      />
    )}

    {cancelTarget && (
      <DocumentForm
        title={`Batalkan RFQ: ${String(cancelTarget.number ?? "RFQ")}`}
        submitLabel="Batalkan RFQ"
        fields={[{ name: "reason", label: "Alasan pembatalan", kind: "textarea", required: true, value: "" }]}
        onClose={() => setCancelTarget(null)}
        onSave={async (v) => {
          await api(`/rfqs/${encodeURIComponent(cancelTarget.id)}/cancel`, {
            method: "POST",
            headers: { "Idempotency-Key": makeF5IdempotencyKey("rfq-cancel") },
            body: JSON.stringify({ version: Number(cancelTarget.version ?? 1), reason: v.reason }),
          });
          setCancelTarget(null);
          setNotice("RFQ dibatalkan.");
          setRevision((x) => x + 1);
        }}
      />
    )}
  </>;
}
