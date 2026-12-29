"use client";

import { useSearchParams } from "next/navigation";
import { useEffect, useMemo, useRef, useState, useCallback } from "react";
import { History, Minus, Plus, Printer, Search, ShieldAlert, ShoppingCart, Trash2 } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { EmptyState } from "@/components/table";
import { Select } from "@/components/select";
import { DocumentForm } from "@/components/document-form";
import { api, apiAll, ApiError, has } from "@/lib/api";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { addDecimal, compareDecimal, formatDecimal, groupTyping, parseIdrAmount, parseIdrQty, subDecimal, validateDiscountAmount, formatQty } from "@/lib/decimal";
import {
  computePosCheckoutBalance,
  computePosLineSubtotal,
  makeF5IdempotencyKey,
  sumMoneyStrings,
} from "@/lib/distribution-labels";
import { returnableLines, returnBody, type ReturnLine } from "./payload";
import { CheckoutDialog, type PaymentLine } from "./checkout-dialog";
import { SaleHistory, receiptHref } from "./sale-history";
import { money } from "./money";
import { Toast } from "@/components/toast";
import { confirmDialog } from "@/lib/confirm";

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
/** Satu barang dengan beberapa barcode muncul berulang. */
const uniqueItems = (rows: Rec[]) => [...new Map(rows.map((item) => [String(item.itemId), { ...item, id: String(item.itemId) } as Rec])).values()];

const emptyPayments = (): PaymentLine[] => [{ method: "cash", amount: "0,00", bankAccountId: "", reference: "" }];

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
  const [catalog, setCatalog] = useState<Rec[]>();
  const [paying, setPaying] = useState(false);
  const [view, setView] = useState<"sell" | "history">(draftSessionId ? "history" : "sell");
  const [lastSale, setLastSale] = useState<{ id: string; number: string; change: string }>();
  const [editingLine, setEditingLine] = useState("");
  const searchInput = useRef<HTMLInputElement>(null);
  const searchSequence = useRef(0);
  const [cart, setCart] = useState<CartLine[]>([]);
  const [payments, setPayments] = useState<PaymentLine[]>(emptyPayments);
  const [receiptWidth, setReceiptWidth] = useState("80mm");
  const [sales, setSales] = useState<Rec[]>();
  const [draftTarget, setDraftTarget] = useState<Rec | null>(null);
  const [voidTarget, setVoidTarget] = useState<Rec | null>(null);
  const [returnTarget, setReturnTarget] = useState<{ sale: Rec; lines: ReturnLine[] } | null>(null);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const submission = useRef(false);
  const attempt = useRef<{ body: string; key: string } | null>(null);
  const [quote, setQuote] = useState<{ body: string; data?: Rec; error?: string }>();
  const [busy, setBusy] = useState(false);
  const [revision, setRevision] = useState(0);

  const activeSession = sessions.find((s) => s.id === sessionId);

  useEffect(() => {
    if (!has(user, ["pos:create", "pos:post"])) return;
    apiAll<Rec>("/parties?kind=customer&active=true").then(({ data }) => setCustomers(data.filter((row) => row.isCustomer === true))).catch(() => setCustomers([]));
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
  const saleHeader = () => ({
    sessionId: activeSession?.id, branchId: activeSession?.branchId, warehouseId: activeSession?.warehouseId, customerId,
  });
  const saleLines = () => cart.map((line) => ({
    itemId: line.itemId, uomId: line.uomId, qty: parseIdrQty(line.qty, 6),
    unitPrice: line.manualPrice && has(user, ["sales:override_price", "pos:override_price", "admin_settings:create"]) ? parseIdrQty(line.unitPrice, 6) : undefined,
    discountAmount: parseIdrAmount(line.discountAmount), batchNo: line.batchNo.trim(), serialNo: line.serialNo.trim(),
  }));
  const branchId = String(activeSession?.branchId ?? "");
  const warehouseId = String(activeSession?.warehouseId ?? "");

  const fetchCatalog = useCallback(async (text: string) => {
    const qs = new URLSearchParams();
    if (text) qs.set("q", text);
    if (branchId) qs.set("branchId", branchId);
    if (warehouseId) qs.set("warehouseId", warehouseId);
    const res = await api<{ data: Rec[] }>(`/pos/catalog?${qs}`);
    return res.data ?? [];
  }, [branchId, warehouseId]);

  useEffect(() => {
    setBankAccounts([]);
    if (!branchId || !has(user, ["pos:create", "pos:post"])) return;
    api<{ data: Rec[] }>(`/pos/bank-accounts?${new URLSearchParams({ branchId })}`)
      .then((r) => setBankAccounts(r.data ?? [])).catch(() => setBankAccounts([]));
  }, [branchId, user]);

  // Harga bertingkat dan pajak dihitung server, jadi total yang ditagih diambil dari sana.
  const quoteBody = activeSession && cart.length && cart.every((line, index) => compareDecimal(parseIdrQty(line.qty, 6) ?? "0", "0") > 0 && !discountErrors[index])
    ? JSON.stringify({ ...saleHeader(), lines: saleLines() }) : "";
  useEffect(() => {
    if (!quoteBody) return;
    const controller = new AbortController();
    const timer = window.setTimeout(() => {
      api<{ data: Rec }>("/pos/quote", { method: "POST", body: quoteBody, signal: controller.signal })
        .then((r) => { if (!controller.signal.aborted) setQuote({ body: quoteBody, data: r.data }); })
        .catch((e: unknown) => { if (!controller.signal.aborted) setQuote({ body: quoteBody, error: e instanceof ApiError ? e.message : "Gagal menghitung total." }); });
    }, 200);
    return () => { window.clearTimeout(timer); controller.abort(); };
  }, [quoteBody, revision]);
  const quoted = quoteBody && quote?.body === quoteBody ? quote : undefined;
  const total = String(quoted?.data?.grandTotal ?? grandTotal);
  const tax = String(quoted?.data?.taxTotal ?? "0");
  const checkout = computePosCheckoutBalance(total, payments.map((p) => parseIdrAmount(p.amount) ?? "0"));

  // Daftar barang tampil tanpa menunggu pencarian dan ikut menyaring selagi diketik.
  useEffect(() => {
    const sequence = ++searchSequence.current;
    if (!branchId) { setCatalog([]); return; }
    const timer = window.setTimeout(() => {
      fetchCatalog(query.trim())
        .then((rows) => { if (sequence === searchSequence.current) setCatalog(uniqueItems(rows)); })
        .catch((e: unknown) => {
          if (sequence !== searchSequence.current) return;
          setCatalog([]);
          setProblem(e instanceof ApiError ? e.message : "Gagal memuat barang.");
        });
    }, query ? 200 : 0);
    return () => window.clearTimeout(timer);
  }, [query, branchId, fetchCatalog, revision]);

  // Riwayat bisa dibuka langsung lewat tautan dari layar sesi kasir.
  useEffect(() => {
    if (draftSessionId || window.location.hash === "#history") setView("history");
  }, [draftSessionId]);

  useEffect(() => {
    function onKey(event: KeyboardEvent) {
      if (event.key === "F2") { event.preventDefault(); setView("sell"); searchInput.current?.focus(); }
      if (event.key === "F9") { event.preventDefault(); document.getElementById("pos-pay-button")?.click(); }
    }
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreate = has(user, ["pos:create", "pos:post"]);
  const canPost = has(user, "pos:post");
  const canOverridePrice = has(user, ["sales:override_price", "pos:override_price", "admin_settings:create"]);
  const canVoid = has(user, ["pos:approve", "pos:cancel"]);

  /** Enter atau pemindai barcode: barang yang cocok persis langsung masuk keranjang. */
  async function searchCatalog(event: React.FormEvent) {
    event.preventDefault();
    const text = query.trim();
    if (!text || !activeSession || submission.current) return;
    setProblem("");
    try {
      const rows = await fetchCatalog(text);
      const list = uniqueItems(rows);
      const code = text.toLowerCase();
      const exact = rows.find((row) => row.barcode === text || String(row.sku).toLowerCase() === code);
      const match = exact ? list.find((item) => item.id === String(exact.itemId)) : list.length === 1 ? list[0] : undefined;
      if (!match) { searchSequence.current++; setCatalog(list); return; }
      addToCart(match);
      setQuery("");
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal mencari barang.");
    }
  }

  function addToCart(item: Rec) {
    if (submission.current) return;
    const id = String(item.itemId ?? item.id);
    const key = crypto.randomUUID();
    setLastSale(undefined);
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
        unitPrice: money(String(item.defaultSalesPrice ?? "0.00")),
        discountAmount: "0,00",
      }];
    });
  }

  const patchLine = (key: string, value: Partial<CartLine>) => setCart((current) => current.map((line) => line.key === key ? { ...line, ...value } : line));

  function stepQty(line: CartLine, direction: 1 | -1) {
    const qty = parseIdrQty(line.qty, 6);
    if (qty === null) return;
    const next = direction > 0 ? addDecimal(qty, "1", 6) : subDecimal(qty, "1", 6);
    if (compareDecimal(next, "0") > 0) patchLine(line.key, { qty: formatQty(next) });
  }

  function openPayment() {
    setProblem("");
    if (payments.length === 1) setPayments([{ ...payments[0], amount: money(total) }]);
    setPaying(true);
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

  async function discardDraft(sale: Rec) {
    if (!await confirmDialog("Hapus transaksi draf ini? Draf belum memengaruhi stok maupun kas.", "Hapus draf")) return;
    setProblem("");
    try {
      await api(`/pos/sales/${encodeURIComponent(sale.id)}/discard`, { method: "POST" });
      setNotice("Transaksi draf dihapus.");
      setRevision((value) => value + 1);
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal menghapus draf.");
    }
  }

  async function submitAndPostSale() {
    if (submission.current || !canCreate || !canPost || !activeSession || !cart.length) return;
    submission.current = true;
    setBusy(true);
    setProblem("");
    setNotice("");
    try {
      cart.forEach((line, index) => {
        const qty = parseIdrQty(line.qty, 6);
        const unitPrice = parseIdrQty(line.unitPrice, 6);
        const label = `Baris ${index + 1} (${line.sku})`;
        if (qty === null || compareDecimal(qty, "0") <= 0) throw new Error(`${label}: isi jumlah yang lebih dari nol.`);
        if (line.manualPrice && (unitPrice === null || compareDecimal(unitPrice, "0") <= 0)) throw new Error(`${label}: isi harga yang lebih dari nol.`);
        if (discountErrors[index]) throw new Error(`${label}: ${discountErrors[index]}`);
        if (parseIdrAmount(line.discountAmount) === null || (line.manualPrice && compareDecimal(subtotals[index], "0") <= 0)) throw new Error(`${label}: diskon tidak boleh melebihi nilai baris.`);
        if (line.hasSerial && (!line.serialNo.trim() || compareDecimal(qty, "1") !== 0)) throw new Error(`${label}: masukkan satu nomor seri untuk setiap unit.`);
      });
      const paid = payments.map((payment, index) => {
        const amount = parseIdrAmount(payment.amount);
        if (amount === null) throw new Error(`Isi nominal pembayaran ke-${index + 1} dengan angka yang valid.`);
        if (payment.method !== "cash" && compareDecimal(amount, "0") > 0 && !bankAccounts.some((bank) => bank.id === payment.bankAccountId)) {
          throw new Error(`Pilih rekening cabang ini untuk pembayaran ke-${index + 1}.`);
        }
        return { ...payment, bankAccountId: payment.method === "cash" ? "" : payment.bankAccountId, amount };
      }).filter((payment) => compareDecimal(payment.amount, "0") > 0);
      if (!paid.length && compareDecimal(total, "0") > 0) throw new Error("Isi nominal pembayaran sebelum melanjutkan.");

      const body = JSON.stringify({ ...saleHeader(), lines: saleLines(), payments: paid });
      // Kunci yang sama untuk isi yang sama, agar percobaan ulang tidak menggandakan struk.
      if (attempt.current?.body !== body) attempt.current = { body, key: makeF5IdempotencyKey("pos-checkout") };
      const { data: sale } = await api<{ data: Rec }>("/pos/checkout", { method: "POST", headers: { "Idempotency-Key": attempt.current.key }, body });
      attempt.current = null;
      setCart([]);
      setCustomerId("");
      setPayments(emptyPayments());
      setPaying(false);
      setLastSale({ id: sale.id, number: String(sale.number ?? ""), change: String(sale.changeAmount ?? checkout.change) });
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

  const itemCount = cart.length;

  return <>
    <PageHeader title={screen.title}>
      <button type="button" className="button outline" aria-pressed={view === "history"} onClick={() => setView(view === "sell" ? "history" : "sell")}>
        {view === "sell" ? <><History /> Riwayat</> : <><ShoppingCart /> Kembali ke kasir</>}
      </button>
      <div style={{ minWidth: 220 }}>
        <Select value={sessionId} disabled={busy || cart.length > 0} onChange={(e) => { setSessionId(e.target.value); setCatalog(undefined); setCustomerId(""); setPayments(emptyPayments()); }} aria-label="Pilih sesi kasir aktif">
          <option value="">{sessions.length ? "Pilih sesi aktif" : "Belum ada sesi aktif"}</option>
          {sessions.map((s) => (
            <option key={s.id} value={s.id}>{String(s.number ?? s.sessionNo ?? "Sesi")} — {String(s.branchName ?? "")}</option>
          ))}
        </Select>
      </div>
    </PageHeader>

    {problem && !paying && <div className="form-message" role="alert" style={{ margin: "8px 16px 0" }}><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />

    {view === "sell" && <div className="pos" inert={busy}>
      <section className="pos-products" aria-label="Daftar barang">
        <form onSubmit={(e) => void searchCatalog(e)} className="pos-search">
          <Search aria-hidden />
          <input ref={searchInput} autoFocus value={query} onChange={(e) => setQuery(e.target.value)}
            placeholder="Pindai barcode atau cari nama / SKU  (F2)" aria-label="Cari barang POS" />
        </form>
        {!activeSession ? <EmptyState icon={ShoppingCart} title="Belum ada sesi kasir aktif" description="Buka sesi di menu Sesi Kasir untuk mulai berjualan." />
          : !catalog ? <p className="muted" role="status">Memuat barang…</p>
            : catalog.length === 0 ? <p className="muted">{query ? `Tidak ada barang yang cocok dengan "${query}".` : "Belum ada barang aktif."}</p>
              : <div className="pos-grid">
                {catalog.map((item) => {
                  const stocked = item.itemType !== "service";
                  const available = String(item.availableQty ?? "0");
                  const empty = stocked && compareDecimal(available, "0") <= 0;
                  return <button key={item.id} type="button" className="pos-item" onClick={() => addToCart(item)}>
                    <span className="pos-item-name">{String(item.name ?? "")}</span>
                    <span className="pos-item-sku">{String(item.sku ?? "")}</span>
                    <strong>{money(String(item.defaultSalesPrice ?? "0"))}</strong>
                    <span className={empty ? "pos-stock empty" : "pos-stock"}>{!stocked ? "Jasa" : empty ? "Stok habis" : `Stok ${formatQty(available)} ${String(item.uomCode ?? "")}`}</span>
                  </button>;
                })}
              </div>}
      </section>

      <aside className="pos-cart" aria-label="Keranjang POS">
        {!!customers.length && <Select aria-label="Pelanggan" value={customerId} onChange={(event) => setCustomerId(event.target.value)}>
          <option value="">Pelanggan umum</option>
          {customers.filter((party) => !party.branchId || party.branchId === activeSession?.branchId).map((party) =>
            <option key={party.id} value={party.id}>{String(party.name ?? "Pelanggan")}</option>)}
        </Select>}

        <div className="pos-lines">
          {cart.length === 0 ? <div className="pos-cart-empty">
            {lastSale ? <>
              <strong>Transaksi {lastSale.number} berhasil</strong>
              <span>Kembalian {money(lastSale.change)}</span>
              <a className="button" href={receiptHref(lastSale.id, receiptWidth)} target="_blank" rel="noreferrer"><Printer /> Cetak struk</a>
            </> : <><ShoppingCart aria-hidden /><span>Keranjang kosong</span></>}
          </div> : cart.map((line, idx) => <div key={line.key} className="pos-line">
            <div className="pos-line-top">
              <span><b>{line.name}</b><small>{line.sku}</small></span>
              <strong>{money(subtotals[idx])}</strong>
            </div>
            <div className="pos-line-controls">
              <div className="pos-stepper">
                <button type="button" aria-label={`Kurangi jumlah baris ${idx + 1}`} onClick={() => stepQty(line, -1)}><Minus /></button>
                <input aria-label={`Jumlah baris ${idx + 1}`} inputMode="decimal" value={line.qty} onFocus={(e) => e.currentTarget.select()}
                  onChange={(e) => { groupTyping(e.currentTarget, e.nativeEvent); patchLine(line.key, { qty: e.currentTarget.value }); }} />
                <button type="button" aria-label={`Tambah jumlah baris ${idx + 1}`} onClick={() => stepQty(line, 1)}><Plus /></button>
              </div>
              <button type="button" className="pos-price" aria-expanded={editingLine === line.key} onClick={() => setEditingLine(editingLine === line.key ? "" : line.key)}>
                × {line.unitPrice}{compareDecimal(parseIdrAmount(line.discountAmount) ?? "0", "0") > 0 && ` − ${line.discountAmount}`}
                <span>{canOverridePrice ? "Harga & diskon" : "Diskon"}</span>
              </button>
              <button type="button" className="button icon-button" aria-label={`Hapus baris ${idx + 1}`} onClick={() => setCart((p) => p.filter((entry) => entry.key !== line.key))}><Trash2 /></button>
            </div>
            {(editingLine === line.key || discountErrors[idx]) && <div className="pos-line-edit">
              <label>Harga<input aria-label={`Harga baris ${idx + 1}`} inputMode="decimal" value={line.unitPrice} readOnly={!canOverridePrice}
                onChange={(e) => { groupTyping(e.currentTarget, e.nativeEvent); patchLine(line.key, { unitPrice: e.currentTarget.value, manualPrice: true }); }} /></label>
              <label>Diskon (Rp)<input aria-label={`Diskon baris ${idx + 1}`} inputMode="decimal" value={line.discountAmount} aria-invalid={Boolean(discountErrors[idx]) || undefined}
                onFocus={(e) => e.currentTarget.select()}
                onChange={(e) => { groupTyping(e.currentTarget, e.nativeEvent); setProblem(""); patchLine(line.key, { discountAmount: e.currentTarget.value }); }} /></label>
              {discountErrors[idx] && <span className="field-error" role="alert">{discountErrors[idx]}</span>}
            </div>}
            {line.hasBatch && <input value={line.batchNo} aria-label={`Nomor batch baris ${idx + 1}`} placeholder="Nomor batch"
              onChange={(event) => patchLine(line.key, { batchNo: event.target.value })} />}
            {line.hasSerial && <input value={line.serialNo} aria-label={`Nomor seri baris ${idx + 1}`} placeholder="Pindai atau isi nomor seri"
              onChange={(event) => patchLine(line.key, { serialNo: event.target.value })} />}
          </div>)}
        </div>

        <footer className="pos-total">
          {compareDecimal(tax, "0") > 0 && <p className="pos-tax"><span>Termasuk pajak</span><span>{money(tax)}</span></p>}
          {quoted?.error && <p className="field-error" role="alert">{quoted.error}</p>}
          <div><span>Total{itemCount > 0 && ` · ${itemCount} barang`}</span><strong>{money(total)}</strong></div>
          {canCreate && canPost && <button id="pos-pay-button" type="button" className="button primary"
            disabled={busy || !quoted?.data} onClick={openPayment}>
            Bayar (F9)
          </button>}
          {!(canCreate && canPost) && <p className="muted">Akun ini tidak memiliki izin menerima pembayaran.</p>}
        </footer>
      </aside>
    </div>}

    {paying && <CheckoutDialog total={total} paid={checkout.paid} remaining={checkout.remaining} change={checkout.change}
      payments={payments} banks={bankAccounts} busy={busy} problem={problem} onChange={setPayments}
      onSubmit={() => void submitAndPostSale()} onClose={() => { setPaying(false); setProblem(""); }} />}

    {view === "history" && <SaleHistory sales={sales} draftsOnly={Boolean(draftSessionId)} receiptWidth={receiptWidth} onReceiptWidth={setReceiptWidth}
      canPost={canPost} canCreate={canCreate} canVoid={canVoid} activeSessionId={activeSession?.id} busy={busy}
      onPost={setDraftTarget} onDiscard={(sale) => void discardDraft(sale)} onReturn={(sale) => void openReturn(sale)} onVoid={setVoidTarget} />}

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
