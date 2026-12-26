"use client";

import { useEffect, useState } from "react";
import { CircleAlert, Plus, Scale, Send, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { api, ApiError, has } from "@/lib/api";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { formatDecimal } from "@/lib/decimal";
import { makeF5IdempotencyKey, rfqStatusLabels } from "@/lib/f5";

type Rec = Record<string, unknown> & { id: string };
type Option = { id: string; code?: string; name: string };

export function RfqsScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [rows, setRows] = useState<Rec[]>();
  const [branches, setBranches] = useState<Option[]>([]);
  const [vendors, setVendors] = useState<Option[]>([]);
  const [items, setItems] = useState<Option[]>([]);
  const [showCreate, setShowCreate] = useState(false);
  const [quoteTarget, setQuoteTarget] = useState<Rec | null>(null);
  const [compareData, setCompareData] = useState<{ rfq: Rec; rows: Rec[] } | null>(null);
  const [cancelTarget, setCancelTarget] = useState<Rec | null>(null);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    api<{ data: Option[] }>("/branches").then((r) => setBranches(r.data ?? [])).catch(() => undefined);
    api<{ data: Option[] }>("/parties?kind=supplier").then((r) => setVendors(r.data ?? [])).catch(() => undefined);
    api<{ data: Option[] }>("/items").then((r) => setItems(r.data ?? [])).catch(() => undefined);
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
      const res = await api<{ data: Rec[] }>(`/rfqs/${encodeURIComponent(row.id)}/compare`);
      const list = Array.isArray(res.data) ? res.data : [];
      setCompareData({ rfq: row, rows: list.map((x, idx) => ({ ...x, id: String(x.id ?? x.quoteId ?? idx) })) });
      setProblem("");
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal memuat perbandingan RFQ.");
    }
  }

  async function sendRfq(row: Rec) {
    try {
      await api(`/rfqs/${encodeURIComponent(row.id)}/send`, {
        method: "POST",
        headers: { "Idempotency-Key": makeF5IdempotencyKey("rfq-send") },
        body: JSON.stringify({ version: Number(row.version ?? 1) }),
      });
      setNotice("RFQ ditandai terkirim ke pemasok.");
      setRevision((x) => x + 1);
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal mengirim RFQ.");
    }
  }

  async function awardQuote(rfq: Rec, quote: Rec) {
    try {
      await api(`/rfqs/${encodeURIComponent(rfq.id)}/award`, {
        method: "POST",
        headers: { "Idempotency-Key": makeF5IdempotencyKey("rfq-award") },
        body: JSON.stringify({
          version: Number(rfq.version ?? 1),
          quoteId: quote.quoteId ?? quote.id,
          vendorId: quote.vendorId,
        }),
      });
      setCompareData(null);
      setNotice("Penawaran dipilih dan draft pesanan pembelian telah dibuat.");
      setRevision((x) => x + 1);
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal memilih pemenang RFQ.");
    }
  }

  return <>
    <PageHeader title={screen.title}>
      {canCreate && (
        <button type="button" className="button primary" onClick={() => setShowCreate(true)}>
          <Plus size={15} /> Buat RFQ
        </button>
      )}
    </PageHeader>

    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {notice && <p className="notice" role="status">{notice}</p>}

    {!rows ? <EmptyState icon={CircleAlert} title="Memuat RFQ…" />
      : rows.length === 0 ? <EmptyState icon={ShieldAlert} title="Belum ada RFQ" description="Buat permintaan penawaran (RFQ) untuk membandingkan harga dan lead time beberapa pemasok." />
        : <DataTable
            rows={rows}
            title="Daftar RFQ"
            columns={[
              { key: "number", label: "Nomor", render: (r) => String(r.number ?? r.docNo ?? "Draft") },
              { key: "docDate", label: "Tanggal", render: (r) => String(r.docDate ?? "—") },
              { key: "branchName", label: "Cabang", render: (r) => String(r.branchName ?? "—") },
              { key: "notes", label: "Catatan", render: (r) => String(r.notes ?? "—") },
              { key: "quoteCount", label: "Penawaran", numeric: true, render: (r) => String(r.quoteCount ?? (Array.isArray(r.quotes) ? r.quotes.length : 0)) },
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
                    <button type="button" className="button" onClick={() => setQuoteTarget(r)}>+ Penawaran</button>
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
        {compareData.rows.length === 0 ? (
          <p className="muted">Belum ada penawaran masuk untuk dibandingkan.</p>
        ) : (
          <DataTable
            rows={compareData.rows}
            title="Perbandingan pemasok"
            columns={[
              { key: "vendorName", label: "Pemasok", render: (r) => String(r.vendorName ?? "—") },
              { key: "itemName", label: "Barang", render: (r) => String(r.itemName ?? r.sku ?? "—") },
              { key: "unitPrice", label: "Harga satuan", numeric: true, render: (r) => formatDecimal(String(r.unitPrice ?? "0")) },
              { key: "leadTimeDays", label: "Lead time (hari)", numeric: true, render: (r) => String(r.leadTimeDays ?? 0) },
              { key: "paymentTerms", label: "Syarat bayar", render: (r) => String(r.paymentTerms ?? "—") },
              { key: "notes", label: "Catatan", render: (r) => String(r.notes ?? "—") },
              { key: "id", label: "Pilih", render: (r) => canCreate && (compareData.rfq.status === "draft" || compareData.rfq.status === "sent") ? (
                <button type="button" className="button primary" onClick={() => void awardQuote(compareData.rfq, r)}>Pilih & Buat PO</button>
              ) : "—" },
            ]}
          />
        )}
      </section>
    )}

    {showCreate && (
      <DocumentForm
        title="Buat RFQ Baru"
        submitLabel="Simpan RFQ"
        fields={[
          { name: "branchId", label: "Cabang", kind: "select", required: true, value: branches[0]?.id ?? "", options: branches.map((b) => ({ value: b.id, label: b.name })) },
          { name: "docDate", label: "Tanggal", kind: "date", required: true, value: new Date().toISOString().slice(0, 10) },
          { name: "itemId", label: "Barang utama", kind: "select", required: true, value: items[0]?.id ?? "", options: items.map((i) => ({ value: i.id, label: i.code ? `${i.code} — ${i.name}` : i.name })) },
          { name: "qty", label: "Qty diminta", kind: "decimal", required: true, value: "10.00" },
          { name: "notes", label: "Catatan", kind: "textarea", value: "" },
        ]}
        onClose={() => setShowCreate(false)}
        onSave={async (v) => {
          await api("/rfqs", {
            method: "POST",
            body: JSON.stringify({
              branchId: v.branchId,
              docDate: v.docDate,
              notes: v.notes,
              lines: [{ itemId: v.itemId, qty: v.qty }],
            }),
          });
          setShowCreate(false);
          setNotice("RFQ berhasil dibuat.");
          setRevision((x) => x + 1);
        }}
      />
    )}

    {quoteTarget && (
      <DocumentForm
        title={`Tambah Penawaran Pemasok: ${String(quoteTarget.number ?? "RFQ")}`}
        submitLabel="Simpan Penawaran"
        fields={[
          { name: "vendorId", label: "Pemasok", kind: "select", required: true, value: vendors[0]?.id ?? "", options: vendors.map((p) => ({ value: p.id, label: p.name })) },
          { name: "itemId", label: "Barang", kind: "select", required: true, value: items[0]?.id ?? "", options: items.map((i) => ({ value: i.id, label: i.code ? `${i.code} — ${i.name}` : i.name })) },
          { name: "unitPrice", label: "Harga satuan", kind: "decimal", required: true, value: "0.00" },
          { name: "leadTimeDays", label: "Lead time (hari)", kind: "integer", required: true, value: "7" },
          { name: "paymentTerms", label: "Syarat pembayaran", value: "NET 30" },
          { name: "notes", label: "Catatan", kind: "textarea", value: "" },
        ]}
        onClose={() => setQuoteTarget(null)}
        onSave={async (v) => {
          await api(`/rfqs/${encodeURIComponent(quoteTarget.id)}/quotes`, {
            method: "POST",
            body: JSON.stringify({
              vendorId: v.vendorId,
              itemId: v.itemId,
              unitPrice: v.unitPrice,
              leadTimeDays: parseInt(String(v.leadTimeDays ?? "0"), 10),
              paymentTerms: v.paymentTerms,
              notes: v.notes,
            }),
          });
          setQuoteTarget(null);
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
