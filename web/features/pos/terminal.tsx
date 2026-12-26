"use client";

import { useEffect, useMemo, useState } from "react";
import { CircleAlert, Printer, RotateCcw, Search, ShieldAlert, ShoppingCart, Trash2, XCircle } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { Select } from "@/components/select";
import { DocumentForm } from "@/components/document-form";
import { api, ApiError, has } from "@/lib/api";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { formatDecimal } from "@/lib/decimal";
import {
  computePosCheckoutBalance,
  computePosLineSubtotal,
  makeF5IdempotencyKey,
  posPaymentMethodLabels,
  posSaleStatusLabels,
  sumMoneyStrings,
} from "@/lib/f5";
import { trimDecimal } from "../sales/payload";
import { returnableLines, returnBody, type ReturnLine } from "./payload";

type Rec = Record<string, unknown> & { id: string };
type CartLine = {
  itemId: string;
  sku: string;
  name: string;
  uomId?: string;
  qty: string;
  unitPrice: string;
  discountAmount: string;
};
type PaymentLine = {
  method: "cash" | "transfer" | "qris" | "edc";
  amount: string;
  mdrPercent: string;
  reference: string;
};

export function PosTerminalScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [sessions, setSessions] = useState<Rec[]>([]);
  const [sessionId, setSessionId] = useState("");
  const [query, setQuery] = useState("");
  const [catalog, setCatalog] = useState<Rec[]>([]);
  const [cart, setCart] = useState<CartLine[]>([]);
  const [payments, setPayments] = useState<PaymentLine[]>([
    { method: "cash", amount: "0.00", mdrPercent: "0", reference: "" },
  ]);
  const [sales, setSales] = useState<Rec[]>();
  const [voidTarget, setVoidTarget] = useState<Rec | null>(null);
  const [returnTarget, setReturnTarget] = useState<{ sale: Rec; lines: ReturnLine[] } | null>(null);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const [revision, setRevision] = useState(0);

  const activeSession = sessions.find((s) => s.id === sessionId);

  useEffect(() => {
    api<{ data: Rec[] }>("/pos/sessions")
      .then((r) => {
        const list = (r.data ?? []).filter((s) => s.status === "open");
        setSessions(list);
        if (list[0]?.id) setSessionId((cur) => cur || list[0].id);
      })
      .catch(() => undefined);
  }, [revision]);

  useEffect(() => {
    api<{ data: Rec[] }>("/pos/sales")
      .then((r) => { setSales(r.data ?? []); setProblem(""); })
      .catch((e: unknown) => { setSales([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat riwayat struk POS."); });
  }, [revision]);

  const grandTotal = useMemo(
    () => sumMoneyStrings(cart.map((l) => computePosLineSubtotal({
      qty: l.qty,
      unitPrice: l.unitPrice,
      discountAmount: l.discountAmount,
    })), 2),
    [cart],
  );

  const checkout = useMemo(
    () => computePosCheckoutBalance(grandTotal, payments.map((p) => p.amount)),
    [grandTotal, payments],
  );

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreate = has(user, "invoices_payments:create");
  const canPost = has(user, "invoices_payments:post");
  const canVoid = has(user, ["invoices_payments:approve", "invoices_payments:cancel"]);

  async function searchCatalog(event?: React.FormEvent) {
    event?.preventDefault();
    if (!query.trim()) return;
    setProblem("");
    try {
      const qs = new URLSearchParams({ q: query.trim() });
      if (activeSession?.branchId) qs.set("branchId", String(activeSession.branchId));
      if (activeSession?.warehouseId) qs.set("warehouseId", String(activeSession.warehouseId));
      const res = await api<{ data: Rec[] }>(`/pos/catalog?${qs}`);
      // Satu barang dengan beberapa barcode muncul berulang.
      const list = [...new Map((res.data ?? []).map((item) => [String(item.itemId), item])).values()]
        .map((item) => ({ ...item, id: String(item.itemId) }));
      setCatalog(list);
      if (list.length === 1) {
        addToCart(list[0]);
        setQuery("");
      }
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal mencari barang.");
    }
  }

  function addToCart(item: Rec) {
    const id = String(item.itemId ?? item.id);
    setCart((prev) => {
      const existing = prev.find((c) => c.itemId === id);
      if (existing) {
        const m = /^(\d+)/.exec(existing.qty);
        const intPart = m ? BigInt(m[1]) + BigInt(1) : BigInt(1);
        return prev.map((c) => c.itemId === id ? { ...c, qty: `${intPart}.00` } : c);
      }
      return [...prev, {
        itemId: id,
        sku: String(item.sku ?? item.code ?? ""),
        name: String(item.itemName ?? item.name ?? ""),
        uomId: item.uomId ? String(item.uomId) : undefined,
        qty: "1.00",
        unitPrice: trimDecimal(String(item.defaultSalesPrice ?? "0.00")),
        discountAmount: "0.00",
      }];
    });
  }

  async function openReturn(sale: Rec) {
    setProblem("");
    try {
      const res = await api<{ data: Rec }>(`/pos/sales/${encodeURIComponent(sale.id)}`);
      const lines = returnableLines(Array.isArray(res.data.lines) ? (res.data.lines as Rec[]) : []);
      setReturnTarget({ sale: res.data, lines });
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal memuat baris struk.");
    }
  }

  async function submitAndPostSale() {
    if (!activeSession) { setProblem("Buka sesi kasir terlebih dahulu."); return; }
    if (cart.length === 0) { setProblem("Keranjang masih kosong."); return; }
    setProblem("");
    setNotice("");
    try {
      const created = await api<{ data: Rec }>("/pos/sales", {
        method: "POST",
        body: JSON.stringify({
          sessionId: activeSession.id,
          branchId: activeSession.branchId,
          warehouseId: activeSession.warehouseId,
          lines: cart.map((l) => ({
            itemId: l.itemId,
            uomId: l.uomId,
            qty: l.qty,
            unitPrice: l.unitPrice,
            discountAmount: l.discountAmount,
          })),
          payments: payments.map((p) => ({
            method: p.method,
            amount: p.amount,
            mdrPercent: p.mdrPercent || "0",
            reference: p.reference,
          })),
        }),
      });
      const saleId = created.data?.id;
      if (saleId && canPost) {
        await api(`/pos/sales/${encodeURIComponent(saleId)}/post`, {
          method: "POST",
          headers: { "Idempotency-Key": makeF5IdempotencyKey("pos-post") },
          body: JSON.stringify({ version: Number(created.data?.version ?? 1) }),
        });
      }
      setCart([]);
      setPayments([{ method: "cash", amount: "0.00", mdrPercent: "0", reference: "" }]);
      setNotice("Transaksi POS berhasil diposting.");
      setRevision((x) => x + 1);
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal menyimpan transaksi POS.");
    }
  }

  return <>
    <PageHeader title={screen.title}>
      <div style={{ minWidth: 220 }}>
        <Select value={sessionId} onChange={(e) => setSessionId(e.target.value)} aria-label="Pilih sesi kasir aktif">
          <option value="">{sessions.length ? "Pilih sesi aktif" : "Belum ada sesi aktif"}</option>
          {sessions.map((s) => (
            <option key={s.id} value={s.id}>{String(s.number ?? s.sessionNo ?? "Sesi")} — {String(s.branchName ?? "")}</option>
          ))}
        </Select>
      </div>
    </PageHeader>

    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {notice && <p className="notice" role="status">{notice}</p>}

    <div style={{ display: "grid", gridTemplateColumns: "minmax(0, 1.3fr) minmax(280px, 1fr)", gap: 20, marginBottom: 28 }}>
      <section>
        <form onSubmit={(e) => void searchCatalog(e)} style={{ display: "flex", gap: 8, marginBottom: 12 }}>
          <input
            value={query}
            onChange={(e) => setQuery(e.target.value)}
            placeholder="Scan barcode atau ketik SKU/nama barang (Enter)"
            aria-label="Cari barang POS"
            style={{ flex: 1, height: 34 }}
          />
          <button type="submit" className="button"><Search size={14} /> Cari</button>
        </form>

        {catalog.length > 0 && (
          <div style={{ display: "flex", flexWrap: "wrap", gap: 6, marginBottom: 12 }}>
            {catalog.slice(0, 8).map((item) => (
              <button key={String(item.itemId ?? item.id)} type="button" className="button" onClick={() => addToCart(item)}>
                {String(item.sku ?? "")} {String(item.name ?? "")} — {formatDecimal(String(item.defaultSalesPrice ?? "0"))}
              </button>
            ))}
          </div>
        )}

        <table className="data-table" aria-label="Keranjang POS">
          <thead>
            <tr>
              <th>Barang</th>
              <th style={{ textAlign: "right" }}>Qty</th>
              <th style={{ textAlign: "right" }}>Harga</th>
              <th style={{ textAlign: "right" }}>Diskon</th>
              <th style={{ textAlign: "right" }}>Subtotal</th>
              <th></th>
            </tr>
          </thead>
          <tbody>
            {cart.length === 0 ? (
              <tr><td colSpan={6} className="muted" style={{ textAlign: "center", padding: 20 }}>Keranjang kosong. Scan barcode atau cari barang di atas.</td></tr>
            ) : cart.map((line, idx) => (
              <tr key={line.itemId}>
                <td><strong>{line.sku}</strong> {line.name}</td>
                <td style={{ textAlign: "right" }}>
                  <input value={line.qty} style={{ width: 68, textAlign: "right" }} onChange={(e) => setCart((p) => p.map((x, i) => i === idx ? { ...x, qty: e.target.value } : x))} />
                </td>
                <td style={{ textAlign: "right" }}>
                  <input value={line.unitPrice} style={{ width: 92, textAlign: "right" }} onChange={(e) => setCart((p) => p.map((x, i) => i === idx ? { ...x, unitPrice: e.target.value } : x))} />
                </td>
                <td style={{ textAlign: "right" }}>
                  <input value={line.discountAmount} style={{ width: 82, textAlign: "right" }} onChange={(e) => setCart((p) => p.map((x, i) => i === idx ? { ...x, discountAmount: e.target.value } : x))} />
                </td>
                <td style={{ textAlign: "right", fontVariantNumeric: "tabular-nums" }}>
                  {formatDecimal(computePosLineSubtotal({ qty: line.qty, unitPrice: line.unitPrice, discountAmount: line.discountAmount }))}
                </td>
                <td>
                  <button type="button" className="button icon-button" aria-label="Hapus baris" onClick={() => setCart((p) => p.filter((_, i) => i !== idx))}>
                    <Trash2 size={14} />
                  </button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      </section>

      <section style={{ borderLeft: "1px solid var(--border)", paddingLeft: 20 }}>
        <div style={{ display: "flex", justifyContent: "space-between", alignItems: "baseline", marginBottom: 14 }}>
          <span className="muted">Total belanja</span>
          <strong style={{ fontSize: 22, fontVariantNumeric: "tabular-nums" }}>{formatDecimal(grandTotal)}</strong>
        </div>

        <div style={{ display: "grid", gap: 8, marginBottom: 12 }}>
          {payments.map((p, idx) => (
            <div key={idx} style={{ display: "grid", gridTemplateColumns: "110px 1fr 28px", gap: 6, alignItems: "center" }}>
              <Select
                value={p.method}
                onChange={(e) => setPayments((prev) => prev.map((x, i) => i === idx ? { ...x, method: e.target.value as PaymentLine["method"] } : x))}
                aria-label="Metode pembayaran"
              >
                {Object.entries(posPaymentMethodLabels).map(([v, label]) => <option key={v} value={v}>{label}</option>)}
              </Select>
              <input
                value={p.amount}
                placeholder="Nominal"
                style={{ textAlign: "right" }}
                onChange={(e) => setPayments((prev) => prev.map((x, i) => i === idx ? { ...x, amount: e.target.value } : x))}
              />
              <button type="button" className="button icon-button" aria-label="Hapus pembayaran" onClick={() => setPayments((prev) => prev.length > 1 ? prev.filter((_, i) => i !== idx) : prev)}>
                <Trash2 size={13} />
              </button>
            </div>
          ))}
          <div style={{ display: "flex", gap: 6 }}>
            <button type="button" className="button" onClick={() => setPayments((p) => [...p, { method: "qris", amount: checkout.remaining, mdrPercent: "0", reference: "" }])}>
              + Tambah metode
            </button>
            <button type="button" className="button" onClick={() => setPayments([{ method: "cash", amount: grandTotal, mdrPercent: "0", reference: "" }])}>
              Uang pas
            </button>
          </div>
        </div>

        <div style={{ fontSize: 13, borderTop: "1px solid var(--border)", paddingTop: 10, marginBottom: 14, display: "grid", gap: 4 }}>
          <div style={{ display: "flex", justifyContent: "space-between" }}><span className="muted">Dibayar</span><span style={{ fontVariantNumeric: "tabular-nums" }}>{formatDecimal(checkout.paid)}</span></div>
          <div style={{ display: "flex", justifyContent: "space-between" }}><span className="muted">Sisa kurang</span><span style={{ fontVariantNumeric: "tabular-nums" }}>{formatDecimal(checkout.remaining)}</span></div>
          <div style={{ display: "flex", justifyContent: "space-between" }}><strong>Kembalian</strong><strong style={{ fontVariantNumeric: "tabular-nums" }}>{formatDecimal(checkout.change)}</strong></div>
        </div>

        {canCreate && (
          <button
            type="button"
            className="button primary"
            style={{ width: "100%", justifyContent: "center" }}
            disabled={!activeSession || cart.length === 0}
            onClick={() => void submitAndPostSale()}
          >
            <ShoppingCart size={15} /> Bayar & Posting Struk
          </button>
        )}
      </section>
    </div>

    <section style={{ borderTop: "1px solid var(--border)", paddingTop: 16 }}>
      <h2 style={{ marginTop: 0, fontSize: 15 }}>Riwayat Transaksi Kasir</h2>
      {!sales ? <EmptyState icon={CircleAlert} title="Memuat riwayat…" />
        : sales.length === 0 ? <EmptyState icon={ShieldAlert} title="Belum ada transaksi POS" />
          : <DataTable rows={sales} title="Riwayat struk POS" columns={[
            { key: "number", label: "No. struk", render: (r) => String(r.number ?? "Draft") },
            { key: "docDate", label: "Tanggal", render: (r) => String(r.docDate ?? r.createdAt ?? "—") },
            { key: "grandTotal", label: "Total", numeric: true, render: (r) => formatDecimal(String(r.grandTotal ?? "0")) },
            { key: "status", label: "Status", render: (r) => {
              const st = posSaleStatusLabels[String(r.status ?? "draft")] ?? { label: String(r.status ?? "draft") };
              return <Status tone={st.tone}>{st.label}</Status>;
            } },
            { key: "id", label: "Aksi", render: (r) => (
              <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
                <a className="button" href={`/api/pos/sales/${encodeURIComponent(r.id)}/receipt`} target="_blank" rel="noreferrer">
                  <Printer size={13} /> Struk
                </a>
                {canCreate && r.status === "posted" && r.kind !== "return" && (
                  <button type="button" className="button" onClick={() => void openReturn(r)}>
                    <RotateCcw size={13} /> Retur
                  </button>
                )}
                {canVoid && r.status === "posted" && r.kind !== "return" && (
                  <button type="button" className="button" onClick={() => setVoidTarget(r)}>
                    <XCircle size={13} /> Void
                  </button>
                )}
              </div>
            ) },
          ]} />}
    </section>

    {returnTarget && (
      <DocumentForm
        title={`Retur Struk POS: ${String(returnTarget.sale.number ?? "")}`}
        description="Isi qty yang diretur. Dana dikembalikan tunai dari sesi kasir."
        submitLabel="Proses Retur"
        fields={[
          ...returnTarget.lines.map((line) => ({
            name: `qty_${line.itemId}`, label: `${line.label} (terjual ${formatDecimal(line.sold)})`, kind: "decimal" as const, value: "",
          })),
          { name: "reason", label: "Alasan retur", kind: "textarea", required: true, value: "" },
        ]}
        onClose={() => setReturnTarget(null)}
        onSave={async (v) => {
          // Pakai sesi aktif cabang yang sama; tanpa itu API memakai sesi asal.
          const sessionForReturn = activeSession?.branchId === returnTarget.sale.branchId ? sessionId : "";
          const body = returnBody(v, returnTarget.lines, sessionForReturn);
          if (!body.lines.length) throw new Error("Isi qty retur minimal satu barang.");
          await api(`/pos/sales/${encodeURIComponent(returnTarget.sale.id)}/return`, {
            method: "POST",
            headers: { "Idempotency-Key": makeF5IdempotencyKey("pos-return") },
            body: JSON.stringify(body),
          });
          setReturnTarget(null);
          setNotice("Retur transaksi POS berhasil diproses.");
          setRevision((x) => x + 1);
        }}
      />
    )}

    {voidTarget && (
      <DocumentForm
        title={`Void Struk POS (Supervisor): ${String(voidTarget.number ?? "")}`}
        submitLabel="Void Struk"
        fields={[{ name: "reason", label: "Alasan void wajib", kind: "textarea", required: true, value: "" }]}
        onClose={() => setVoidTarget(null)}
        onSave={async (v) => {
          await api(`/pos/sales/${encodeURIComponent(voidTarget.id)}/void`, {
            method: "POST",
            headers: { "Idempotency-Key": makeF5IdempotencyKey("pos-void") },
            body: JSON.stringify({ version: Number(voidTarget.version ?? 1), reason: v.reason }),
          });
          setVoidTarget(null);
          setNotice("Transaksi POS telah di-void.");
          setRevision((x) => x + 1);
        }}
      />
    )}
  </>;
}
