"use client";

import Link from "next/link";
import { useSearchParams } from "next/navigation";
import { useEffect, useMemo, useRef, useState, useCallback } from "react";
import { CircleAlert, Printer, RotateCcw, Search, ShieldAlert, ShoppingCart, Trash2, XCircle } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { Select } from "@/components/select";
import { DocumentForm } from "@/components/document-form";
import { api, apiAll, ApiError, has } from "@/lib/api";
import { showDate } from "@/lib/business-date";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { addDecimal, compareDecimal, formatDecimal, groupTyping, parseIdrAmount, parseIdrQty, validateDiscountAmount, formatQty } from "@/lib/decimal";
import {
  computePosCheckoutBalance,
  computePosLineSubtotal,
  makeF5IdempotencyKey,
  posPaymentMethodLabels,
  posSaleStatusLabels,
  sumMoneyStrings,
} from "@/lib/distribution-labels";
import { returnableLines, returnBody, type ReturnLine } from "./payload";
import { Toast } from "@/components/toast";

type Rec = Record<string, unknown> & { id: string };
type CartLine = {
  key: string;
  hasBatch: boolean;
  hasSerial: boolean;
  batchNo: string;
  serialNo: string;
  itemId: string;
  sku: string;
  name: string;
  uomId?: string;
  qty: string;
  unitPrice: string;
  manualPrice?: boolean;
  discountAmount: string;
};
type PaymentLine = {
  method: "cash" | "transfer" | "qris" | "edc";
  amount: string;
  bankAccountId: string;
  reference: string;
};

function isReturn(sale: Rec) {
  return sale.isReturn === true || (sale.isReturn == null && sale.kind === "return");
}

export function PosTerminalScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const params = useSearchParams();
  const draftSessionId = params.get("draftSessionId") ?? "";
  const [sessions, setSessions] = useState<Rec[]>([]);
  const [sessionId, setSessionId] = useState("");
  const [customerId, setCustomerId] = useState("");
  const [customers, setCustomers] = useState<Rec[]>([]);
  const [bankAccounts, setBankAccounts] = useState<Rec[]>([]);
  const [query, setQuery] = useState("");
  const [catalog, setCatalog] = useState<Rec[]>([]);
  const [cart, setCart] = useState<CartLine[]>([]);
  const [payments, setPayments] = useState<PaymentLine[]>([
    { method: "cash", amount: "0,00", bankAccountId: "", reference: "" },
  ]);
  const [receiptWidth, setReceiptWidth] = useState("80mm");
  const [sales, setSales] = useState<Rec[]>();
  const [draftTarget, setDraftTarget] = useState<Rec | null>(null);
  const [voidTarget, setVoidTarget] = useState<Rec | null>(null);
  const [returnTarget, setReturnTarget] = useState<{ sale: Rec; lines: ReturnLine[] } | null>(null);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const submission = useRef(false);
  const attempt = useRef<{ body: string; createKey: string; postKey: string; sale?: Rec } | null>(null);
  const [busy, setBusy] = useState(false);
  const [revision, setRevision] = useState(0);

  const activeSession = sessions.find((s) => s.id === sessionId);

  useEffect(() => {
    if (!has(user, ["pos:create", "pos:post"])) return;
    apiAll<Rec>("/parties?kind=customer&active=true").then(({ data }) => setCustomers(data.filter((row) => row.isCustomer === true))).catch(() => setCustomers([]));
    apiAll<Rec>("/bank-accounts").then(({ data }) => setBankAccounts(data.filter((row) => row.active !== false))).catch(() => setBankAccounts([]));
  }, [user]);

  useEffect(() => {
    api<{ data: Rec[] }>("/pos/sessions")
      .then((r) => {
        const list = (r.data ?? []).filter((s) => s.status === "open");
        setSessions(list);
        setSessionId((cur) => list.some((session) => session.id === cur) ? cur : list[0]?.id ?? "");
      })
      .catch(() => undefined);
  }, [revision]);

  useEffect(() => {
    const controller = new AbortController();
    setSales(undefined);
    const filter = draftSessionId ? "?" + new URLSearchParams({ sessionId: draftSessionId, status: "draft" }) : "";
    api<{ data: Rec[] }>("/pos/sales" + filter, { signal: controller.signal })
      .then((r) => { if (!controller.signal.aborted) setSales(r.data ?? []); })
      .catch((e: unknown) => {
        if (controller.signal.aborted) return;
        setSales([]);
        setProblem(e instanceof ApiError ? e.message : "Gagal memuat riwayat struk POS.");
      });
    return () => controller.abort();
  }, [revision, draftSessionId]);

  const subtotals = useMemo(() => cart.map((line) => computePosLineSubtotal({
    qty: parseIdrQty(line.qty, 6) ?? "",
    unitPrice: parseIdrQty(line.unitPrice, 6) ?? "",
    discountAmount: parseIdrAmount(line.discountAmount) ?? "",
  })), [cart]);
  const grandTotal = sumMoneyStrings(subtotals, 2);
  const discountErrors = cart.map((line) => {
    const raw = line.discountAmount.trim();
    // Subtotal dipotong ke nol, jadi diskon dibandingkan dengan nilai sebelum diskon.
    const gross = computePosLineSubtotal({ qty: parseIdrQty(line.qty, 6) ?? "", unitPrice: parseIdrQty(line.unitPrice, 6) ?? "" });
    return validateDiscountAmount(parseIdrAmount(raw) ?? raw, gross);
  });
  const sessionBanks = bankAccounts.filter((bank) => bank.branchId === activeSession?.branchId);
  const checkout = computePosCheckoutBalance(grandTotal, payments.map((p) => parseIdrAmount(p.amount) ?? "0"));

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreate = has(user, ["pos:create", "pos:post"]);
  const canPost = has(user, "pos:post");
  const canOverridePrice = has(user, ["sales:override_price", "pos:override_price", "admin_settings:create"]);
  const canVoid = has(user, ["pos:approve", "pos:cancel"]);

  async function searchCatalog(event?: React.FormEvent) {
    event?.preventDefault();
    if (!query.trim() || !activeSession || submission.current) return;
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
    if (submission.current) return;
    const id = String(item.itemId ?? item.id);
    const key = crypto.randomUUID();
    setCart((prev) => {
      const existing = prev.find((line) => line.itemId === id && !line.hasBatch && !line.hasSerial);
      if (existing) {
        const qty = parseIdrQty(existing.qty, 6);
        return qty === null ? prev : prev.map((line) => line.key === existing.key
          ? { ...line, qty: formatQty(addDecimal(qty, "1", 6)) } : line);
      }
      return [...prev, {
        key, hasBatch: item.hasBatch === true, hasSerial: item.hasSerial === true, batchNo: "", serialNo: "",
        itemId: id,
        sku: String(item.sku ?? item.code ?? ""),
        name: String(item.itemName ?? item.name ?? ""),
        uomId: item.uomId ? String(item.uomId) : undefined,
        qty: "1",
        unitPrice: formatDecimal(String(item.defaultSalesPrice ?? "0.00")),
        discountAmount: "0,00",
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
    if (submission.current || !canCreate || !canPost || !activeSession || !cart.length) return;
    submission.current = true;
    setBusy(true);
    setProblem("");
    setNotice("");
    try {
      const body = JSON.stringify({
        sessionId: activeSession.id,
        branchId: activeSession.branchId,
        warehouseId: activeSession.warehouseId,
        customerId,
        lines: cart.map((line, index) => {
          const qty = parseIdrQty(line.qty, 6);
          const unitPrice = parseIdrQty(line.unitPrice, 6);
          const discountAmount = parseIdrAmount(line.discountAmount);
          const label = `Baris ${index + 1} (${line.sku})`;
          if (qty === null || compareDecimal(qty, "0") <= 0) throw new Error(`${label}: isi jumlah yang lebih dari nol.`);
          if (line.manualPrice && (unitPrice === null || compareDecimal(unitPrice, "0") <= 0)) throw new Error(`${label}: isi harga yang lebih dari nol.`);
          if (discountErrors[index]) throw new Error(`${label}: ${discountErrors[index]}`);
          if (discountAmount === null || (line.manualPrice && compareDecimal(subtotals[index], "0") <= 0)) throw new Error(`${label}: diskon tidak boleh melebihi nilai baris.`);
          if (line.hasSerial && (!line.serialNo.trim() || compareDecimal(qty, "1") !== 0)) {
            throw new Error(`${label}: masukkan satu nomor seri untuk setiap unit.`);
          }
          return { itemId: line.itemId, uomId: line.uomId, qty, unitPrice: canOverridePrice && line.manualPrice ? unitPrice : undefined, discountAmount, batchNo: line.batchNo.trim(), serialNo: line.serialNo.trim() };
        }),
        payments: payments.map((payment, index) => {
          const amount = parseIdrAmount(payment.amount);
          if (amount === null) throw new Error(`Isi nominal pembayaran ke-${index + 1} dengan angka yang valid.`);
          if (payment.method !== "cash" && compareDecimal(amount, "0") > 0 &&
              !sessionBanks.some((bank) => bank.id === payment.bankAccountId)) {
            throw new Error(`Pilih rekening cabang ini untuk pembayaran ke-${index + 1}.`);
          }
          return { ...payment, bankAccountId: payment.method === "cash" ? "" : payment.bankAccountId, amount };
        }).filter((payment) => compareDecimal(payment.amount, "0") > 0),
      });

      if (compareDecimal(checkout.paid, "0") <= 0 && compareDecimal(grandTotal, "0") > 0) {
        throw new Error("Isi nominal pembayaran sebelum melanjutkan.");
      }
      if (attempt.current?.body !== body) attempt.current = {
        body, createKey: makeF5IdempotencyKey("pos-create"), postKey: makeF5IdempotencyKey("pos-post"),
      };
      const saleAttempt = attempt.current;
      if (!saleAttempt.sale) {
        const { data } = await api<{ data: Rec }>("/pos/sales", {
          method: "POST", headers: { "Idempotency-Key": saleAttempt.createKey }, body,
        });
        saleAttempt.sale = data;
      }
      const sale = saleAttempt.sale;
      const verifiedTotal = String(sale.grandTotal ?? "");
      if (verifiedTotal && compareDecimal(checkout.paid, verifiedTotal) < 0) {
        throw new Error(`Total dari server Rp${formatDecimal(verifiedTotal)} (PPN Rp${formatDecimal(String(sale.taxTotal ?? "0"))}). Pembayaran pada draf masih kurang.`);
      }
      await api(`/pos/sales/${encodeURIComponent(sale.id)}/post`, {
        method: "POST", headers: { "Idempotency-Key": saleAttempt.postKey },
        body: JSON.stringify({ version: sale.version }),
      });
      attempt.current = null;
      setCart([]);
      setCustomerId("");
      setPayments([{ method: "cash", amount: "0,00", bankAccountId: "", reference: "" }]);
      setNotice("Transaksi POS berhasil diposting.");
      setRevision((x) => x + 1);
    } catch (e: unknown) {
      setProblem(e instanceof Error ? e.message : "Gagal menyimpan transaksi POS.");
      setRevision((value) => value + 1);
    } finally {
      submission.current = false;
      setBusy(false);
    }
  }

  return <>
    <PageHeader title={screen.title}>
      <div style={{ minWidth: 220 }}>
        <Select value={sessionId} disabled={busy || cart.length > 0} onChange={(e) => { setSessionId(e.target.value); setCatalog([]); setCustomerId(""); setPayments([{ method: "cash", amount: "0,00", bankAccountId: "", reference: "" }]); }} aria-label="Pilih sesi kasir aktif">
          <option value="">{sessions.length ? "Pilih sesi aktif" : "Belum ada sesi aktif"}</option>
          {sessions.map((s) => (
            <option key={s.id} value={s.id}>{String(s.number ?? s.sessionNo ?? "Sesi")} — {String(s.branchName ?? "")}</option>
          ))}
        </Select>
      </div>
    </PageHeader>

    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />

    <fieldset disabled={busy} style={{ border: 0, margin: 0, padding: "12px 16px 0", minWidth: 0, display: "grid", gridTemplateColumns: "minmax(0, 1.3fr) minmax(280px, 1fr)", gap: 20, marginBottom: 28 }}>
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
              <th style={{ textAlign: "right" }}>Jumlah</th>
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
              <tr key={line.key}>
                <td><strong>{line.sku}</strong> {line.name}
                  {line.hasBatch && <input value={line.batchNo} aria-label={`Nomor batch baris ${idx + 1}`} placeholder="Nomor batch"
                    onChange={(event) => setCart((current) => current.map((entry) => entry.key === line.key ? { ...entry, batchNo: event.target.value } : entry))} />}
                  {line.hasSerial && <input value={line.serialNo} aria-label={`Nomor seri baris ${idx + 1}`} placeholder="Pindai atau isi nomor seri"
                    onChange={(event) => setCart((current) => current.map((entry) => entry.key === line.key ? { ...entry, serialNo: event.target.value } : entry))} />}
                </td>
                <td style={{ textAlign: "right" }}>
                  <input aria-label={`Jumlah baris ${idx + 1}`} inputMode="decimal" value={line.qty} style={{ width: 68, textAlign: "right" }} onChange={(e) => { groupTyping(e.currentTarget, e.nativeEvent); const value = e.currentTarget.value; setCart((p) => p.map((x, i) => i === idx ? { ...x, qty: value } : x)); }} />
                </td>
                <td style={{ textAlign: "right" }}>
                  <input aria-label={`Harga baris ${idx + 1}`} inputMode="decimal" value={line.unitPrice} readOnly={!canOverridePrice} style={{ width: 92, textAlign: "right" }} onChange={(e) => { groupTyping(e.currentTarget, e.nativeEvent); const value = e.currentTarget.value; setCart((p) => p.map((x, i) => i === idx ? { ...x, unitPrice: value, manualPrice: true } : x)); }} />
                </td>
                <td style={{ textAlign: "right" }}>
                  <input aria-label={`Diskon baris ${idx + 1}`} inputMode="decimal" value={line.discountAmount} aria-invalid={Boolean(discountErrors[idx]) || undefined} style={{ width: 82, textAlign: "right" }} onChange={(e) => { groupTyping(e.currentTarget, e.nativeEvent); const value = e.currentTarget.value; setProblem(""); setCart((p) => p.map((x, i) => i === idx ? { ...x, discountAmount: value } : x)); }} />
                  {discountErrors[idx] && <span className="field-error" role="alert" style={{ display: "block", fontSize: 11 }}>{discountErrors[idx]}</span>}
                </td>
                <td style={{ textAlign: "right", fontVariantNumeric: "tabular-nums" }}>
                  {formatDecimal(subtotals[idx])}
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
          <span className="muted">Perkiraan sebelum pajak</span>
          <strong style={{ fontSize: 22, fontVariantNumeric: "tabular-nums" }}>{formatDecimal(grandTotal)}</strong>
        </div>

        {!!customers.length && <label className="form-field"><span>Pelanggan</span>
          <Select value={customerId} onChange={(event) => setCustomerId(event.target.value)}>
            <option value="">Pelanggan umum</option>
            {customers.filter((party) => !party.branchId || party.branchId === activeSession?.branchId).map((party) =>
              <option key={party.id} value={party.id}>{String(party.name ?? "Pelanggan")}</option>)}
          </Select>
        </label>}
        <div style={{ display: "grid", gap: 8, marginBottom: 12 }}>
          {payments.map((p, idx) => (
            <div key={idx} style={{ display: "grid", gridTemplateColumns: "110px 1fr 28px", gap: 6, alignItems: "center" }}>
              <Select
                value={p.method}
                onChange={(e) => setPayments((prev) => prev.map((x, i) => i === idx ? { ...x, method: e.target.value as PaymentLine["method"], bankAccountId: "" } : x))}
                aria-label="Metode pembayaran"
              >
                {Object.entries(posPaymentMethodLabels).map(([v, label]) => <option key={v} value={v}>{label}</option>)}
              </Select>
              <input
                aria-label={`Nominal pembayaran ${idx + 1}`}
                inputMode="decimal"
                value={p.amount}
                placeholder="Nominal"
                style={{ textAlign: "right" }}
                onChange={(e) => { groupTyping(e.currentTarget, e.nativeEvent); const amount = e.currentTarget.value; setPayments((prev) => prev.map((x, i) => i === idx ? { ...x, amount } : x)); }}
              />
              <button type="button" className="button icon-button" aria-label="Hapus pembayaran" onClick={() => setPayments((prev) => prev.length > 1 ? prev.filter((_, i) => i !== idx) : prev)}>
                <Trash2 size={13} />
              </button>
              {p.method !== "cash" && <label className="form-field" style={{ gridColumn: "1 / -1" }}>
                <span>Rekening pembayaran {idx + 1}</span>
                <Select value={p.bankAccountId} onChange={(event) => {
                  const bankAccountId = event.target.value;
                  setPayments((current) => current.map((line, at) => at === idx ? { ...line, bankAccountId } : line));
                }}>
                  <option value="">{sessionBanks.length ? "Pilih rekening" : "Rekening cabang belum tersedia"}</option>
                  {sessionBanks.map((bank) => <option key={bank.id} value={bank.id}>{String(bank.name ?? "Rekening")}</option>)}
                </Select>
              </label>}
            </div>
          ))}
          <div style={{ display: "flex", gap: 6 }}>
            <button type="button" className="button" onClick={() => setPayments((p) => [...p, { method: "qris", amount: formatDecimal(checkout.remaining), bankAccountId: "", reference: "" }])}>
              + Tambah metode
            </button>
            <button type="button" className="button" onClick={() => setPayments([{ method: "cash", amount: formatDecimal(grandTotal), bankAccountId: "", reference: "" }])}>
              Uang pas
            </button>
          </div>
        </div>

        <div style={{ fontSize: 13, borderTop: "1px solid var(--border)", paddingTop: 10, marginBottom: 14, display: "grid", gap: 4 }}>
          <div style={{ display: "flex", justifyContent: "space-between" }}><span className="muted">Dibayar</span><span style={{ fontVariantNumeric: "tabular-nums" }}>{formatDecimal(checkout.paid)}</span></div>
          <div style={{ display: "flex", justifyContent: "space-between" }}><span className="muted">Perkiraan kekurangan</span><span style={{ fontVariantNumeric: "tabular-nums" }}>{formatDecimal(checkout.remaining)}</span></div>
          <div style={{ display: "flex", justifyContent: "space-between" }}><strong>Perkiraan kembalian</strong><strong style={{ fontVariantNumeric: "tabular-nums" }}>{formatDecimal(checkout.change)}</strong></div>
        </div>

        {canCreate && canPost && (
          <button
            type="button"
            className="button primary"
            style={{ width: "100%", justifyContent: "center" }}
            disabled={busy || !activeSession || cart.length === 0}
            onClick={() => void submitAndPostSale()}
          >
            <ShoppingCart size={15} /> {busy ? "Memproses…" : "Bayar & Posting Struk"}
          </button>
        )}
      </section>
    </fieldset>

    <section id="history" style={{ borderTop: "1px solid var(--border)", paddingTop: 16 }}>
      <div className="page-section">
        <h2>{draftSessionId ? "Draf sesi kasir" : "Riwayat Transaksi Kasir"}</h2>
        {draftSessionId && <Link href="/pos/terminal#history" className="button">Semua transaksi</Link>}
        <label className="inline-actions">Lebar struk
          <Select value={receiptWidth} onChange={(event) => setReceiptWidth(event.target.value)}>
            <option value="80mm">80 mm</option><option value="58mm">58 mm</option>
          </Select>
        </label>
      </div>
      {!sales ? <EmptyState icon={CircleAlert} title="Memuat riwayat…" />
        : sales.length === 0 ? <EmptyState icon={ShieldAlert} title={draftSessionId ? "Belum ada draf pada sesi ini" : "Belum ada transaksi POS"} />
          : <DataTable rows={sales} title="Riwayat struk POS" columns={[
            { key: "number", label: "No. struk", render: (r) => String(r.number ?? "Draf") },
            { key: "docDate", label: "Tanggal", render: (r) => showDate(String(r.docDate ?? r.createdAt ?? "")) },
            { key: "isReturn", label: "Jenis", render: (r) => isReturn(r) ? "Retur" : "Penjualan" },
            { key: "grandTotal", label: "Total", numeric: true, render: (r) => formatDecimal(String(r.grandTotal ?? "0")) },
            { key: "status", label: "Status", render: (r) => {
              const st = posSaleStatusLabels[String(r.status ?? "draft")] ?? { label: String(r.status ?? "draft") };
              return <Status tone={st.tone}>{st.label}</Status>;
            } },
            { key: "id", label: "Aksi", render: (r) => (
              <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
                {r.status !== "draft" && <a className="button" href={`/api/pos/sales/${encodeURIComponent(r.id)}/receipt?width=${receiptWidth}`} target="_blank" rel="noreferrer">
                  <Printer size={13} /> Struk
                </a>}
                {canPost && r.status === "draft" && r.sessionId === activeSession?.id &&
                  <button type="button" className="button" disabled={busy} onClick={() => setDraftTarget(r)}>Posting draf</button>}
                {canCreate && r.status === "posted" && !isReturn(r) && (
                  <button type="button" className="button" onClick={() => void openReturn(r)}>
                    <RotateCcw size={13} /> Retur
                  </button>
                )}
                {canVoid && r.status === "posted" && !isReturn(r) && (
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
        description="Isi jumlah yang diretur. Dana dikembalikan tunai dari sesi kasir."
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
          if (!body.lines.length) throw new Error("Isi jumlah retur minimal satu barang.");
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

    {draftTarget && <DocumentForm title="Posting draf POS" submitLabel="Posting"
      description={`Posting pembayaran dan stok untuk draf senilai Rp${formatDecimal(String(draftTarget.grandTotal ?? "0"))}.`}
      fields={[]} onClose={() => setDraftTarget(null)}
      onSave={async () => {
        await api(`/pos/sales/${encodeURIComponent(draftTarget.id)}/post`, {
          method: "POST", body: JSON.stringify({ version: draftTarget.version }),
          headers: { "Idempotency-Key": makeF5IdempotencyKey("pos-post") },
        });
        if (attempt.current?.sale?.id === draftTarget.id) {
          attempt.current = null;
          setCart([]);
          setCustomerId("");
          setPayments([{ method: "cash", amount: "0,00", bankAccountId: "", reference: "" }]);
        }
        setDraftTarget(null);
        setNotice("Transaksi POS berhasil diposting.");
        setRevision((value) => value + 1);
      }} />}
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
