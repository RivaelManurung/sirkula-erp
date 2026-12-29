"use client";

import { DecimalInput } from "./decimal-input";
import { RevisePOLinesDialog } from "./revise-po-lines-dialog";
import { LineTableRegion } from "@/components/line-table-region";
import { useItemUnits } from "@/lib/use-item-units";
import { showDate, today } from "@/lib/business-date";
import { DetailLayout, DetailSection, useDetailNeighbors } from "@/components/detail-layout";
import { LineSummary, useLineActions } from "@/components/line-actions";
import { entityForEndpoint } from "@/lib/document-links";
import { CustomFields, CustomFieldsView, useCustomFields } from "@/components/custom-fields";
import { DateInput } from "@/components/date-input";
import { DocTabs } from "@/components/doc-tabs";
import Link from "next/link";
import { useRouter, useSearchParams } from "next/navigation";
import { CircleAlert, Plus, Printer, ShieldAlert, Trash2 } from "lucide-react";
import { useEffect, useMemo, useRef, useState, useCallback } from "react";
import { DocumentForm, type Field } from "@/components/document-form";
import { PageHeader } from "@/components/page-header";
import { useSession } from "@/components/session";
import { DataTable, EmptyState, Status } from "@/components/table";
import { isSalesRole, api, apiAll, ApiError, has } from "@/lib/api";
import { addDecimal, compareDecimal, formatDecimal, formatUnitPrice, hasFractionalQuantity, mulDecimal, parseIdrAmount, parseIdrQty, parseSignedIdrAmount, sumDecimals, calculateDocumentTotals, calculateLineAmounts, validateDiscountPercent, validateDiscountAmount, formatQty } from "@/lib/decimal";
import { billRow, billRows, chainTypeToHref, docSlugToChainType, effectiveTaxRule, formatTerbilangIdr, isZeroDecimalString, lineQty, poLastPriceUrl, receiveRows, keptFields, parseJson, remainingQtyString, paymentSchedulePayload, type ScheduleLine } from "@/lib/purchasing";
import { documentStatuses, reason as reasonField } from "@/lib/screen-fields";
import { deductionTypes, docConfigs, docPerms, loadOpts, routeToSlug, type Ctx, type Dict, type DocAction, type DocConfig, type Opts, type Row } from "./model";
import "@/components/document-page.css";
import { Select } from "@/components/select";
import { OrderQuotePicker, OrderSchedule, orderAddresses, type OrderQuote } from "./order-options";
import { confirmDialog } from "@/lib/confirm";
import { Toast } from "@/components/toast";

type Currency = { code: string; name: string; active: boolean };
type Rate = { rate: string; rateDate: string };

const statusLabel: Record<string, string> = { ...documentStatuses, belum: "Belum", sebagian: "Sebagian", penuh: "Penuh", ditutup: "Ditutup", cocok: "Cocok", selisih: "Selisih", tidak_berlaku: "Tidak berlaku", lunas: "Lunas", menunggu: "Menunggu", disetujui: "Disetujui", ditolak: "Ditolak", aktif: "Aktif", dilepas: "Dilepas" };

function emptyHeader(cfg: DocConfig, o: Opts): Dict {
  const out: Dict = {};
  for (const f of cfg.header(o)) out[f.name] = typeof f.value === "string" ? f.value : "";
  return out;
}

export function PurchaseDocPage({ slug, id }: { slug: string; id?: string }) {
  const user = useSession();
  const apiSlug = routeToSlug[slug] ?? slug;
  const cfg = docConfigs[apiSlug];
  const perms = cfg ? docPerms[cfg.slug] : undefined;
  const canView = !!perms && has(user, perms.view) && !(isSalesRole(user) && ["purchase-orders", "vendor-bills", "supplier-payments"].includes(apiSlug));
  if (!cfg || !perms || !canView) return <>
    <PageHeader title="Pembelian" />
    <EmptyState icon={ShieldAlert} title="Akses ditolak" description="Akun Anda tidak memiliki hak untuk membuka halaman ini." action={<Link className="button" href="/">Kembali ke beranda</Link>} />
  </>;
  return <Workspace key={(id ?? "new") + cfg.slug} cfg={cfg} id={id} />;
}

function Workspace({ cfg, id }: { cfg: DocConfig; id?: string }) {
  const router = useRouter();
  const params = useSearchParams();
  const user = useSession();
  const perms = docPerms[cfg.slug];
  const [opts, setOpts] = useState<Opts>();
  const [doc, setDoc] = useState<Row>();
  const [header, setHeader] = useState<Dict>({});
  const [rows, setRows] = useState<Dict[]>([]);
  const entity = entityForEndpoint(cfg.apiBase);
  const neighbors = useDetailNeighbors(cfg.listPath, id);
  const lineActions = useLineActions(rows.length, (count) => setRows((current) => [
    ...current, ...Array.from({ length: count }, () => cfg.emptyRow?.() ?? {}),
  ]), (ids) => setRows((current) => current.filter((_, index) => !ids.includes(index))));
  const [charges, setCharges] = useState<Dict[]>([]);
  const [ctx, setCtx] = useState<Ctx>({ poLines: [], receiptLines: [] });
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [emptySource, setEmptySource] = useState("");
  const [saving, setSaving] = useState(false);
  const [editing, setEditing] = useState(!id);
  const unitsByItem = useItemUnits(editing ? rows.map((row) => row.itemId) : []);
  const [ready, setReady] = useState(false);
  const [action, setAction] = useState<DocAction>();
  const [confirmAdvance, setConfirmAdvance] = useState(false);
  const [inspectOpen, setInspectOpen] = useState(false);
  const [reviseOpen, setReviseOpen] = useState(false);
  const [vendorConfirmOpen, setVendorConfirmOpen] = useState(false);
  const [approvalView, setApprovalView] = useState<{ id: string; canDecide: boolean; status: string }>();
  const [approvalDecision, setApprovalDecision] = useState<"setujui" | "kembalikan" | "tolak">();
  const [chain, setChain] = useState<Row[]>([]);
  const readyRef = useRef(false);
  const creating = !id;
  const isOrder = cfg.slug === "purchase-orders";
  const [quotePicker, setQuotePicker] = useState(false);
  const [barcode, setBarcode] = useState("");
  const [scanning, setScanning] = useState(false);
  const [schedule, setSchedule] = useState<ScheduleLine[]>([]);
  const [currencies, setCurrencies] = useState<Currency[]>([]);
  const [currencyProblem, setCurrencyProblem] = useState("");
  const [rate, setRate] = useState<Rate>();
  const [rateProblem, setRateProblem] = useState("");
  const [linkedOrderHeld, setLinkedOrderHeld] = useState(false);
  const [vendorDirectory, setVendorDirectory] = useState<{
    id: string; addresses?: { id: string; label: string; address: string }[]; contacts?: { id: string; name: string }[];
  }>();
  useEffect(() => {
    if (!isOrder || !editing || !header.vendorId) return;
    const controller = new AbortController();
    api<{ data: NonNullable<typeof vendorDirectory> }>("/parties/" + encodeURIComponent(header.vendorId), { signal: controller.signal })
      .then(({ data }) => { if (!controller.signal.aborted) setVendorDirectory(data); })
      .catch(() => { if (!controller.signal.aborted) setVendorDirectory(undefined); });
    return () => controller.abort();
  }, [isOrder, editing, header.vendorId]);
  const mayReadRates = has(user, ["accounting:view", "financial_reports:view"]);
  const poCurrency = header.currency || "IDR";

  useEffect(() => {
    if (!isOrder || !editing || !mayReadRates) return;
    const controller = new AbortController();
    api<{ data: Currency[] }>("/currencies", { signal: controller.signal })
      .then(({ data }) => { setCurrencies((data ?? []).filter((entry) => entry.active)); setCurrencyProblem(""); })
      .catch((failure: Error) => { if (!controller.signal.aborted) setCurrencyProblem(failure.message); });
    return () => controller.abort();
  }, [isOrder, editing, mayReadRates]);

  useEffect(() => {
    setRate(undefined);
    setRateProblem("");
    if (!isOrder || !editing || !mayReadRates || poCurrency === "IDR" || !header.docDate) return;
    const controller = new AbortController();
    const query = new URLSearchParams({ currency: poCurrency, date: header.docDate });
    api<{ data: Rate }>("/exchange-rates/latest?" + query, { signal: controller.signal })
      .then(({ data }) => { if (!controller.signal.aborted) setRate(data); })
      .catch((failure: Error) => { if (!controller.signal.aborted) setRateProblem(failure.message); });
    return () => controller.abort();
  }, [isOrder, editing, mayReadRates, poCurrency, header.docDate]);
  const custom = useCustomFields(cfg.slug === "purchase-orders" ? "purchase_order" : undefined, id);

  useEffect(() => {
    loadOpts(user).then(setOpts).catch((e: unknown) => setProblem(e instanceof Error ? e.message : "Gagal memuat data master."));
  }, [user]);

  useEffect(() => {
    if (!id) return;
    api<{ data: Row }>(`${cfg.apiBase}/${encodeURIComponent(id)}`).then(({ data }) => { setDoc(data); setEditing(false); })
      .catch((e: unknown) => setProblem(e instanceof Error ? e.message : "Gagal memuat dokumen."));
  }, [id, cfg.apiBase]);

  // Dari pesanan pembelian: isi pemasok, gudang, dan baris dari sisa yang belum diterima / ditagih.
  const poId = header.poId ?? (doc?.poId as string | undefined) ?? "";
  const appliedPo = useRef("");
  const billFromReceipt = creating && cfg.slug === "vendor-bills" && poId === params.get("poId") ? params.get("receiptId") : null;
  useEffect(() => {
    if (cfg.slug !== "goods-receipts" && cfg.slug !== "vendor-bills") return;
    setLinkedOrderHeld(false);
    if (!poId) {
      appliedPo.current = "";
      setCtx((c) => (c.poLines.length || c.receiptLines.length ? { poLines: [], receiptLines: [] } : c));
      return;
    }
    let live = true;
    const isBill = cfg.slug === "vendor-bills";
    const loadReceipts = async () => {
      if (billFromReceipt) {
        const { data } = await api<{ data: Row }>(`/goods-receipts/${encodeURIComponent(billFromReceipt)}`);
        return data.poId === poId && data.status === "posted" ? [data] : [];
      }
      const query = new URLSearchParams({ status: "posted", poId });
      const { data } = await apiAll<Row & { id?: string }>(`/goods-receipts?${query}`);
      return Promise.all(data.map((gr) => api<{ data: Row }>(`/goods-receipts/${encodeURIComponent(String(gr.id))}`).then((r) => r.data)));
    };
    Promise.all([api<{ data: Row }>(`/purchase-orders/${encodeURIComponent(poId)}`), isBill ? loadReceipts().catch(() => {
      if (live) setProblem("Gagal memuat penerimaan barang; baris barang tidak terisi otomatis.");
      return [] as Row[];
    }) : []]).then(([{ data: po }, receipts]) => {
      if (!live) return;
      setLinkedOrderHeld(po.onHold === true);
      if (po.onHold === true && editing) return;
      const lines = (po.lines as Row[] | undefined) ?? [];
      const received = receipts.flatMap((gr) => ((gr.lines as Row[] | undefined) ?? []).map((l): Row => ({ ...l, grNumber: gr.number })));
      const billable = isBill ? billRows(lines, received).filter((row) => !billFromReceipt || row.receiptLineId) : [];
      setCtx({
        poLines: lines.map((l) => {
          const factor = String(l.conversionFactor ?? "1");
          const own = billable.filter((r) => r.poLineId === l.id);
          const unbilled = remainingQtyString(String(l.qty ?? "0"), factor, String(l.qtyBilled ?? "0"));
          const qty = own.length ? remainingQtyString(sumDecimals(own.map((r) => r.qty), 6)) : lineQty(unbilled, factor);
          return {
            id: String(l.id),
            itemId: String(l.itemId),
            uomId: String(l.uomId),
            unitPrice: l.unitPrice !== undefined ? String(l.unitPrice) : undefined,
            conversionFactor: factor,
            label: `${String(l.itemName ?? "Barang")} (${formatQty(String(l.qty ?? "0"))})`,
            remaining: formatQty(remainingQtyString(String(l.qty ?? "0"), factor, String(l.qtyReceived ?? "0"))),
            fill: billRow(l, qty),
          };
        }),
        receiptLines: received.map((l) => ({
          id: String(l.id),
          itemId: String(l.itemId ?? ""),
          uomId: String(l.uomId ?? ""),
          conversionFactor: String(l.conversionFactor ?? ""),
          label: `${String(l.grNumber ?? "Draf")} · ${String(l.itemName ?? "Barang")}`,
          remaining: formatQty(remainingQtyString(String(l.baseQty ?? l.qtyReceived ?? "0"), "1", String(l.qtyBilled ?? "0"))),
          fill: billable.find((r) => r.receiptLineId === l.id),
        })),
      });
      if (!editing || poId === appliedPo.current) return;
      appliedPo.current = poId;
      const next = isBill ? billable : receiveRows(lines);
      setHeader((h) => ({
        ...h, vendorId: String(po.vendorId ?? h.vendorId), branchId: String(po.branchId ?? h.branchId),
        ...(isBill ? { paymentTermId: h.paymentTermId || String(po.paymentTermId ?? "") } : { warehouseId: String(po.warehouseId ?? h.warehouseId) }),
      }));
      setRows(next.length ? next : [cfg.emptyRow ? cfg.emptyRow() : {}]);
      setEmptySource(next.length ? "" : isBill ? "Belum ada barang diterima atau jasa yang bisa ditagih dari pesanan ini." : "Tidak ada sisa barang yang perlu diterima dari pesanan ini.");
    }).catch((e: unknown) => { if (live) setProblem(e instanceof Error ? e.message : "Gagal memuat pesanan pembelian."); });
    return () => { live = false; };
  }, [cfg, poId, editing, billFromReceipt]);

  const receiptId = header.receiptId ?? (doc?.receiptId as string | undefined) ?? "";
  useEffect(() => {
    if (cfg.slug !== "purchase-returns" || !receiptId) { setCtx((c) => (c.receiptLines.length ? { ...c, receiptLines: [] } : c)); return; }
    let live = true;
    api<{ data: Row }>(`/goods-receipts/${encodeURIComponent(receiptId)}`).then(({ data }) => {
      if (!live) return;
      const lines = (data.lines as Row[] | undefined) ?? [];
      setCtx((c) => ({ ...c, receiptLines: lines.map((l) => ({
        id: String(l.id),
        itemId: String(l.itemId ?? ""),
        uomId: String(l.uomId ?? ""),
        conversionFactor: String(l.conversionFactor ?? ""),
        label: `${String(l.itemName ?? "Barang")} (${formatQty(String(l.qtyReceived ?? "0"))})`,
        remaining: formatQty(remainingQtyString(String(l.baseQty ?? l.qtyReceived ?? "0"), "1", String(l.qtyReturned ?? "0"))),
      })) }));
      if (editing && data.vendorId) {
        setHeader((h) => ({
          ...h,
          vendorId: String(data.vendorId),
          ...(data.branchId && !h.branchId ? { branchId: String(data.branchId) } : {}),
        }));
      }
    }).catch(() => undefined);
    return () => { live = false; };
  }, [cfg.slug, receiptId, editing]);

  // PO dari permintaan pembelian: isi baris dari sisa permintaan, lengkap dengan sourceLineId.
  const prId = cfg.slug === "purchase-orders" && editing ? header.purchaseRequestId ?? "" : "";
  const appliedPr = useRef("");
  useEffect(() => {
    if (!prId || prId === appliedPr.current) return;
    let live = true;
    api<{ data: Row }>(`/purchase-requests/${encodeURIComponent(prId)}`).then(({ data }) => {
      if (!live) return;
      appliedPr.current = prId;
      const lines = ((data.lines as Row[] | undefined) ?? []).flatMap((l) => {
        const remaining = remainingQtyString(String(l.qty ?? "0"), "1", String(l.qtyOrdered ?? "0"));
        if (!l.itemId || isZeroDecimalString(remaining) || remaining.startsWith("-")) return [];
        return [{
          itemId: String(l.itemId), uomId: String(l.uomId ?? ""), qty: remaining, unitPrice: "", discountPercent: "", taxCodeId: "",
          neededDate: String(data.neededDate ?? ""), warehouseId: "", description: String(l.description ?? ""), notes: String(l.notes ?? ""),
          _keep: keptFields({ ...l, sourceLineId: l.id, id: "" }, ["itemId", "sourceLineId"]),
        }];
      });
      if (lines.length) { setRows(lines); setHeader((current) => ({ ...current, branchId: String(data.branchId ?? current.branchId) })); }
    }).catch((e: unknown) => setProblem(e instanceof Error ? e.message : "Gagal memuat permintaan pembelian."));
    return () => { live = false; };
  }, [prId]);

  useEffect(() => {
    if (!id) return;
    const chainType = docSlugToChainType(cfg.slug);
    if (chainType) {
      api<{ data: Row[] }>(`/document-chain/${encodeURIComponent(chainType)}/${encodeURIComponent(id)}`)
        .then((r) => setChain(Array.isArray(r.data) ? r.data : []))
        .catch(() => setChain([]));
    }

  }, [id, cfg.slug, doc?.status, doc?.version]);

  // PO-17: muat status izin putusan persetujuan langsung di detail PO.
  const approvalId = (doc?.approval as Row | undefined)?.id ? String((doc?.approval as Row).id) : "";
  useEffect(() => {
    if (cfg.slug !== "purchase-orders" || doc?.status !== "pending_approval" || !approvalId) {
      setApprovalView(undefined);
      return;
    }
    let live = true;
    api<{ data?: { id: string; canDecide?: boolean; status?: string } }>(`/approvals/${encodeURIComponent(approvalId)}`)
      .then((res) => {
        if (!live || !res.data) return;
        setApprovalView({ id: res.data.id, canDecide: !!res.data.canDecide, status: String(res.data.status ?? "menunggu") });
      })
      .catch(() => { if (live) setApprovalView(undefined); });
    return () => { live = false; };
  }, [cfg.slug, doc?.status, approvalId, doc?.version]);

  useEffect(() => {
    if (!creating || !opts || readyRef.current) return;
    readyRef.current = true;
    const h = emptyHeader(cfg, opts);
    const branch = user.branches[0]?.id ?? "";
    if (branch) {
      if ("branchId" in h) h.branchId = branch;
      if ("requesterBranchId" in h) h.requesterBranchId = branch;
      if ("sourceBranchId" in h) h.sourceBranchId = branch;
    }
    if (cfg.slug === "purchase-orders") h.purchaseRequestId = params.get("purchaseRequestId") ?? h.purchaseRequestId;
    if (cfg.slug === "goods-receipts" || cfg.slug === "vendor-bills") h.poId = params.get("poId") ?? h.poId;
    const billId = cfg.slug === "payments" ? params.get("billId") ?? "" : "";
    const bill = opts.billInfo[billId];
    if (bill && compareDecimal(bill.outstandingAmount, "0") > 0) {
      Object.assign(h, { vendorId: bill.vendorId, branchId: bill.branchId ?? h.branchId, amount: bill.outstandingAmount });
    }
    setHeader(h);
    setRows(bill && compareDecimal(bill.outstandingAmount, "0") > 0
      ? [{ billId, amount: bill.outstandingAmount }] : [cfg.emptyRow ? cfg.emptyRow() : {}]);
    setCharges(cfg.chargeColumns ? [newCharge(cfg)] : []);
    setReady(true);
  }, [opts, creating, cfg, user.branches, params]);

  const fields = useMemo(() => (opts ? cfg.header(opts).map((field) => {
    const branch = field.name === "fromWarehouseId" ? header.fromBranchId || header.branchId
      : field.name === "toWarehouseId" ? header.toBranchId : header.branchId;
    if (["warehouseId", "fromWarehouseId", "toWarehouseId"].includes(field.name)) {
      return { ...field, options: opts.warehouses.filter((warehouse) => warehouse.branchId === branch) };
    }
    if (["bankAccountId", "fromBankAccountId", "toBankAccountId"].includes(field.name)) {
      return { ...field, options: opts.banks.filter((bank) => bank.branchId === header.branchId) };
    }
    if (field.name === "offsetAccountId" && cfg.slug === "cash-transactions") {
      const source = opts.banks.find((bank) => bank.value === header.bankAccountId)?.accountId;
      return { ...field, options: opts.accounts.filter((account) => account.value !== source &&
        !["receivable", "payable", "stock", "stock_transit", "grni"].includes(account.accountType ?? "")) };
    }
    if (field.name === "poId") {
      return { ...field, options: opts.pos.filter((po) =>
        po.value === header.poId || ((!header.branchId || po.branchId === header.branchId) && !po.onHold &&
          (!header.vendorId || po.vendorId === header.vendorId) &&
          (cfg.slug === "goods-receipts" ? !["penuh", "ditutup"].includes(po.receiveStatus ?? "")
            : cfg.slug !== "vendor-bills" || po.billStatus !== "penuh"))) };
    }
    return field;
  }) : []), [opts, cfg, header]);


  function docHeader(): Dict {
    if (creating || editing) return header;
    const out: Dict = {};
    for (const f of fields) {
      const v = doc?.[f.name];
      out[f.name] = v === null || v === undefined ? "" : String(v);
    }
    return out;
  }

  function buildPayload(): Record<string, unknown> {
    if (!opts) return {};
    if (cfg.buildBody) return { ...cfg.buildBody(header, opts), ...cfg.extraBody?.(header, rows, charges) };
    const lines = rows.filter((row) => Object.values(row).some(Boolean)).map((row, index) => {
      const line = cfg.lineToApi ? cfg.lineToApi(row, opts, header, ctx) : row;
      if (["purchase-requests", "purchase-orders", "goods-receipts", "vendor-bills", "purchase-returns"].includes(cfg.slug)) {
        const discPctErr = line.discountPercent !== undefined ? validateDiscountPercent(String(line.discountPercent ?? "")) : null;
        if (discPctErr) throw new Error(`Baris ${index + 1}: ${discPctErr}`);
        const source = ctx.poLines.find((entry) => entry.id === row.poLineId) ?? ctx.receiptLines.find((entry) => entry.id === row.receiptLineId);
        const item = opts.itemById[String(line.itemId || source?.itemId || "")];
        const unit = opts.uoms.find((candidate) => candidate.value === (line.uomId || source?.uomId || item?.baseUomId));
        const quantities = [line.qty, line.qtyReceived, line.qtyRejected].map((qty) => String(qty ?? ""));
        if ((unit?.isIntegerOnly || item?.hasSerial) && quantities.some(hasFractionalQuantity)) {
          throw new Error(`Baris ${index + 1}: satuan ${unit?.label ?? "barang berseri"} hanya menerima kuantitas bulat.`);
        }
        const base = opts.uoms.find((candidate) => candidate.value === item?.baseUomId);
        const factor = source?.itemId === item?.id && source?.uomId === unit?.value ? source?.conversionFactor : "";
        if (base?.isIntegerOnly && factor && quantities.some((qty) => hasFractionalQuantity(mulDecimal(qty, factor, 6)))) {
          throw new Error(`Baris ${index + 1}: hasil konversi ke ${base.label} harus bulat.`);
        }
      }
      return line;
    });
    const body: Record<string, unknown> = {};
    for (const f of fields) {
      if (f.kind === "check") body[f.name] = header[f.name] === "true";
      else body[f.name] = header[f.name] ?? "";
    }
    if (isOrder) {
      const percent = parseIdrQty(header.poDiscountPercent || "0", 4);
      const amount = parseIdrAmount(header.poDiscountAmount || "0");
      const rounding = parseSignedIdrAmount(header.poRounding || "0");
      if (percent === null || compareDecimal(percent, "100") > 0 || amount === null || rounding === null) {
        throw new Error("Periksa diskon dokumen dan penyesuaian pembulatan.");
      }
      if (!isZeroDecimalString(percent) && !isZeroDecimalString(amount)) throw new Error("Isi diskon dokumen sebagai persen atau nominal.");
      const exchangeRate = header.poRate ? parseIdrQty(header.poRate, 8) : "";
      if (!/^[A-Z]{3}$/.test(poCurrency)) throw new Error("Isi kode mata uang dengan tiga huruf.");
      if (poCurrency !== "IDR" && (exchangeRate === null || (exchangeRate && !/[1-9]/.test(exchangeRate)))) {
        throw new Error("Kurs harus lebih dari nol dan memakai paling banyak delapan desimal.");
      }
      Object.assign(body, {
        sourceRfqQuoteId: header.sourceRfqQuoteId || "",
        currency: poCurrency, exchangeRate: poCurrency === "IDR" ? "" : exchangeRate,
        headerDiscountPercent: percent, headerDiscountAmount: amount, roundingAdjustment: rounding,
        paymentSchedule: paymentSchedulePayload(schedule),
      });
      for (const [name] of orderAddresses) body[name] = header[name] || "";
      body.vendorAddressId = header.vendorAddressId || "";
      body.vendorContactId = header.vendorContactId || "";
    }
    body.lines = lines;
    if (cfg.chargeColumns) {
      const list = charges.filter((c) => (c.description ?? "").trim() !== "" || (c.amount ?? "") !== "");
      body.charges = list.map((c) => (cfg.chargeToApi ? cfg.chargeToApi(c) : c));
    }
    return body;
  }

  const hasPaymentAllocation = cfg.slug === "payments" && rows.some((r) => (r.billId ?? "").trim() !== "" && !isZeroDecimalString(r.amount));
  const docUnallocatedPayment = cfg.slug === "payments" && doc?.kind !== "advance" && ((doc?.allocations as Row[] | undefined) ?? []).filter((a) => a.status === "aktif" && Boolean(a.billId)).length === 0;

  async function save(skipAdvanceConfirm = false) {
    if (!opts) return;
    if (!skipAdvanceConfirm && cfg.slug === "payments" && (header.kind || "payment") !== "advance" && !hasPaymentAllocation) {
      setConfirmAdvance(true);
      return;
    }
    setProblem(""); setNotice(""); setSaving(true);
    try {
      if (cfg.slug === "cash-transactions" && opts.banks.find((bank) => bank.value === header.bankAccountId)?.accountId === header.offsetAccountId) {
        throw new Error("Pilih akun lawan yang berbeda dari rekening kas atau bank sumber.");
      }
      if (linkedOrderHeld) throw new Error("Pesanan pembelian ditahan.");
      const body = { ...buildPayload(), ...(custom.payload && { custom: custom.payload }) };
      if (editing && id && doc) {
        const { data } = await api<{ data: Row }>(`${cfg.apiBase}/${encodeURIComponent(id)}`, { method: "PUT", body: JSON.stringify({ ...body, version: doc.version }) });
        setDoc(data); setEditing(false); custom.reload(); setNotice("Dokumen tersimpan.");
      } else {
        const { data } = await api<{ data: Row }>(`${cfg.apiBase}`, { method: "POST", body: JSON.stringify(body) });
        router.replace(`${cfg.listPath}/${encodeURIComponent(String(data.id))}`);
      }
    } catch (e) {
      setProblem(e instanceof Error ? e.message : "Gagal menyimpan dokumen.");
    } finally { setSaving(false); }
  }

  async function runAction(values: Record<string, unknown>) {
    if (!doc || !action) return;
    const reason = String(values.reason ?? "");
    const version = Number(doc.version ?? 1);
    const payload = action.body ? action.body(doc, reason, version) : { version, ...(action.needsReason ? { reason } : {}) };
    const { data } = await api<{ data: Row }>(action.path, {
      method: "POST", body: JSON.stringify(payload),
      headers: action.idempotent ? { "Idempotency-Key": crypto.randomUUID() } : undefined,
    });
    setAction(undefined);
    if (action.key === "copy" && data?.id) {
      router.replace(`${cfg.listPath}/${encodeURIComponent(String(data.id))}`);
      return;
    }
    if (action.key === "create-transfer") {
      setNotice(`Transfer stok ${String(data?.number ?? "")} dibuat sebagai draf.`);
      return;
    }
    setDoc(data);
    setNotice(action.key === "hold" && isOrder ? "Pesanan ditahan."
      : action.key === "release" && isOrder ? "Pesanan dilepas dari tahanan."
      : `Status: ${statusLabel[String(data.status)] ?? String(data.status)}.`);
  }

  function startEdit() {
    if (!doc || !opts) return;
    const h: Dict = {};
    for (const f of fields) { const v = doc[f.name]; h[f.name] = v === null || v === undefined ? "" : String(v); }
    if (isOrder) {
      h.currency = String(doc.currency || "IDR");
      h.poRate = h.currency === "IDR" ? "" : formatDecimal(String(doc.exchangeRate ?? ""));
      h.poDiscountPercent = formatQty(String(doc.headerDiscountPercent ?? ""));
      h.poDiscountAmount = isZeroDecimalString(String(doc.headerDiscountPercent ?? "0")) ? formatDecimal(String(doc.headerDiscountAmount ?? "")) : "";
      h.poRounding = formatDecimal(String(doc.roundingAdjustment ?? ""));
      h.sourceRfqQuoteId = String(doc.sourceRfqQuoteId ?? "");
      for (const [name] of orderAddresses) h[name] = String(doc[name] ?? "");
      setSchedule(((doc.paymentSchedule as Row[] | undefined) ?? []).map((line) => ({
        dueDate: String(line.dueDate ?? ""), portionPercent: formatQty(String(line.portionPercent ?? "")),
        description: String(line.description ?? ""),
      })));
    }
    setHeader(h);
    appliedPr.current = String(doc.purchaseRequestId ?? "");
    appliedPo.current = String(doc.poId ?? "");
    const stored = cfg.fromDoc?.(doc);
    const lines = stored?.rows ?? ((doc.lines as Row[] | undefined) ?? []).map((l) => {
      let r: Dict = cfg.rowFromLine?.(l) ?? {};
      if (!cfg.rowFromLine) for (const c of cfg.columns) { const v = l[c.key]; r[c.key] = v === null || v === undefined ? "" : String(v); }
      if (cfg.keep) r = { ...r, _keep: keptFields(l, cfg.keep) };
      return r;
    });
    setRows(lines.length ? lines : [cfg.emptyRow ? cfg.emptyRow() : {}]);
    if (cfg.chargeColumns) {
      const cs = stored?.charges ?? ((doc.charges as Row[] | undefined) ?? []).map((c) => ({
        description: String(c.description ?? ""), amount: String(c.amount ?? ""),
        addsToStock: c.addsToStock ? "true" : "false", addsToPayable: c.addsToPayable ? "true" : "false", accountId: String(c.accountId ?? ""),
      }));
      setCharges(cs.length ? cs : [newCharge(cfg)]);
    }
    setEditing(true);
  }

  function reloadDoc(message?: string) {
    if (!id) return;
    api<{ data: Row }>(`${cfg.apiBase}/${encodeURIComponent(id)}`).then(({ data }) => { setDoc(data); if (message) setNotice(message); }).catch(() => undefined);
  }

  if (!opts) return <><PageHeader title={cfg.title} /><EmptyState icon={CircleAlert} title="Memuat data…" description={problem || undefined} /></>;

  const status = String(doc?.status ?? (creating ? "draft" : ""));
  const canCreate = has(user, perms.create);
  const canPost = has(user, perms.post);
  const canCancel = has(user, perms.cancel);
  const extraActions = doc && opts ? (cfg.actions?.(doc, opts) ?? []) : [];
  const showLines = cfg.columns.length > 0;
  const docLines = ((doc?.lines as Row[] | undefined) ?? []);
  const docCharges = ((doc?.charges as Row[] | undefined) ?? []);
  const h = docHeader();
  const reportQuery = doc?.docDate && doc?.branchId
    ? new URLSearchParams({ from: String(doc.docDate), to: String(doc.docDate), branchId: String(doc.branchId) }).toString() : null;
  const approval = doc?.approval as Row | undefined;
  const emptyCtx: Ctx = { poLines: [], receiptLines: [] };

  async function addBarcode() {
    const code = barcode.trim();
    if (!code || scanning) return;
    setScanning(true);
    setProblem("");
    try {
      const query = new URLSearchParams({ code });
      const { data } = await api<{ data: { itemId: string; uomId: string; name: string } }>("/items/lookup-barcode?" + query);
      if (!opts?.itemById[data.itemId] || !opts.uoms.some((unit) => unit.value === data.uomId)) {
        throw new Error("Barang atau satuan barcode belum tersedia pada formulir.");
      }
      setRows((current) => {
        const line = { itemId: data.itemId, uomId: data.uomId, qty: "1" };
        const empty = current.findIndex((row) => !Object.values(row).some(Boolean));
        return empty < 0 ? [...current, line] : current.map((row, index) => index === empty ? line : row);
      });
      setBarcode("");
      setNotice(data.name + " ditambahkan dari barcode.");
    } catch (failure) { setProblem((failure as Error).message); }
    finally { setScanning(false); }
  }

  async function importQuote(quote: OrderQuote) {
    if (rows.some((row) => row.itemId) && !await confirmDialog("Ganti baris pesanan dengan baris penawaran yang dipilih?")) return;
    setHeader((current) => ({
      ...current, vendorId: quote.vendorId, sourceRfqQuoteId: quote.quoteId, purchaseRequestId: "",
      ...(current.vendorId !== quote.vendorId ? { vendorAddressId: "", vendorContactId: "", vendorAddressSnapshot: "", vendorContactSnapshot: "" } : {}),
    }));
    setRows(quote.lines.map((line) => ({
      itemId: line.itemId, uomId: line.uomId, qty: line.qty, unitPrice: line.unitPrice,
      neededDate: header.neededDate || "", warehouseId: line.warehouseId || "", notes: line.notes || "",
      _keep: keptFields(line, ["itemId", "sourceQuoteLineId"]),
    })));
    setQuotePicker(false);
    setNotice("Baris penawaran pemasok ditambahkan.");
  }

  function updateRow(idx: number, key: string, value: string) {
    setRows((prev) => prev.map((r, i) => {
      if (i !== idx) return r;
      const next = { ...r, [key]: value };
      if (isOrder && key === "uomId" && value !== r.uomId) {
        const kept = parseJson<Record<string, string>>(r._keep, {});
        delete kept.sourceQuoteLineId;
        next._keep = JSON.stringify(kept);
      }
      if (key === "billId" && !next.amount) next.amount = opts?.billInfo[value]?.outstandingAmount ?? "";
      if (cfg.slug === "vendor-bills" && key === "poLineId") {
        const fill = ctx.poLines.find((x) => x.id === value)?.fill;
        if (fill) return { ...next, ...fill, receiptLineId: ctx.receiptLines.find((x) => x.id === r.receiptLineId)?.fill?.poLineId === value ? r.receiptLineId : "" };
      }
      if (cfg.slug === "vendor-bills" && key === "receiptLineId") {
        const fill = ctx.receiptLines.find((x) => x.id === value)?.fill;
        if (fill) return { ...next, ...fill };
      }
      return next;
    }));
  }
  function updateCharge(idx: number, key: string, value: string) {
    setCharges((prev) => prev.map((r, i) => (i === idx ? { ...r, [key]: value } : r)));
  }

  function cellEditor(c: DocConfig["columns"][number], row: Dict, idx: number) {
    const stored = cfg.slug === "goods-receipts" ? parseJson<Row[]>(row.allocations, []) : [];
    if (stored.length > 1 && (c.key === "batchNo" || c.key === "serialNo" || c.key === "expiryDate")) {
      const values = [...new Set(stored.map((a) => String(a[c.key] ?? "")).filter(Boolean))];
      return <span title="Beberapa alokasi tersimpan dan dikirim ulang apa adanya">{values.join(", ") || "—"}
        {c.key === "batchNo" && <button type="button" className="button" onClick={() => updateRow(idx, "allocations", "")}>Ganti alokasi</button>}</span>;
    }
    if (c.kind === "select") return <Select value={row[c.key] ?? ""} onChange={(e) => updateRow(idx, c.key, e.target.value)}>
      <option value="">—</option>
      {(c.options?.(opts!, header, ctx) ?? []).map((opt) => <option key={opt.value} value={opt.value}>{opt.label}</option>)}
    </Select>;
    if (c.kind === "item") return <Select value={row[c.key] ?? ""} onChange={(e) => {
      const v = e.target.value;
      const item = opts!.itemById[v];
      const uom = row.uomId || item?.baseUomId || "";
      setRows((prev) => prev.map((r, i) => (i === idx ? { ...r, [c.key]: v, uomId: r.uomId || item?.baseUomId || "" } : r)));
      if (isOrder && poCurrency === "IDR" && header.vendorId && v && !row.unitPrice) {
        api<{ data?: { unitPriceRaw?: string; unitPrice?: string; price?: string; source?: string; converted?: boolean } }>(poLastPriceUrl(header.vendorId, v, uom))
          .then((res) => {
            const p = res.data?.unitPriceRaw ?? res.data?.unitPrice ?? res.data?.price;
            if (p && !isZeroDecimalString(p)) {
              setRows((prev) => prev.map((r, i) => (i === idx && r.itemId === v && r.uomId === uom && !r.unitPrice ? { ...r, unitPrice: String(p) } : r)));
              if (res.data?.source === "vendor_price_list") {
                setNotice(res.data.converted ? "Harga baris diisi dari daftar harga pemasok (dikonversi satuan)." : "Harga baris diisi dari daftar harga pemasok.");
              } else if (res.data?.converted) {
                setNotice("Harga baris diisi dari pembelian terakhir (dikonversi satuan).");
              }
            }
          }).catch(() => undefined);
      }
    }}>
      <option value="">—</option>
      {opts!.items.map((it) => <option key={it.id} value={it.id}>{it.code} - {it.name}</option>)}
    </Select>;
    if (c.kind === "uom") return <Select value={row[c.key] ?? ""} onChange={(e) => {
      const uom = e.target.value;
      updateRow(idx, c.key, uom);
      if (isOrder && poCurrency === "IDR" && header.vendorId && row.itemId && uom && !row.unitPrice) {
        api<{ data?: { unitPriceRaw?: string; unitPrice?: string; price?: string; source?: string; converted?: boolean } }>(poLastPriceUrl(header.vendorId, row.itemId, uom))
          .then((res) => {
            const p = res.data?.unitPriceRaw ?? res.data?.unitPrice ?? res.data?.price;
            if (p && !isZeroDecimalString(p)) {
              setRows((prev) => prev.map((r, i) => (i === idx && r.itemId === row.itemId && r.uomId === uom && !r.unitPrice ? { ...r, unitPrice: String(p) } : r)));
            }
          }).catch(() => undefined);
      }
    }}>
      <option value="">—</option>
      {opts!.uoms.filter((u) => !!row.itemId && (u.value === row.uomId
        || u.value === opts!.itemById[row.itemId]?.baseUomId || unitsByItem[row.itemId]?.includes(u.value))).map((u) => <option key={u.value} value={u.value}>{u.label}</option>)}
    </Select>;
    if (c.kind === "qty" || c.kind === "price") {
      const isDiscPct = c.key === "discountPercent";
      return <DecimalInput value={row[c.key] ?? ""} qty={c.kind === "qty" || (isOrder && c.kind === "price")} trim={c.kind === "qty"} label={c.label}
        max={isDiscPct ? "100" : undefined}
        maxMessage={isDiscPct ? "Diskon persen maksimal 100%." : undefined}
        error={isDiscPct ? validateDiscountPercent(row[c.key] ?? "") : null}
        onChange={(v) => updateRow(idx, c.key, v)} />;
    }
    if (c.kind === "date") return <DateInput aria-label={c.label} value={row[c.key] ?? ""} onChange={(e) => updateRow(idx, c.key, e.target.value)} />;
    return <input aria-label={c.label} value={row[c.key] ?? ""} onChange={(e) => updateRow(idx, c.key, e.target.value)} />;
  }

  function cellDisplay(c: DocConfig["columns"][number], l: Row) {
    if (cfg.slug === "goods-receipts" && (c.key === "batchNo" || c.key === "serialNo" || c.key === "expiryDate")) {
      const allocations = (l.allocations as Row[] | undefined) ?? [];
      return [...new Set(allocations.map((a) => String(a[c.key] ?? "")).filter(Boolean))]
        .map((value) => c.kind === "date" ? showDate(value) : value).join(", ") || "—";
    }
    const raw = l[c.key];
    if (c.key === "itemId") return String(l.itemName ?? l.itemSku ?? opts!.itemById[String(raw)]?.name ?? "—");
    if (c.key === "taxCodeId") {
      const label = opts!.taxCodes.find((option) => option.value === raw)?.label;
      const rate = String(l.taxRatePercent ?? "").replace(/(\.\d*?)0+$/, "$1").replace(/\.$/, "");
      return label && rate ? <span title={label}>{formatDecimal(rate)}%</span> : label ?? "—";
    }
    if (c.key === "receiptLineId" && cfg.slug === "vendor-bills") {
      return ctx.receiptLines.find((entry) => entry.id === raw)?.label.split(" · ")[0] ?? (raw ? "Penerimaan tertaut" : "—");
    }
    if (c.kind === "select") {
      const opt = (c.options?.(opts!, h, ctx) ?? []).find((o) => o.value === String(raw));
      if (opt) return opt.label.replace(/\s*\(sisa [^)]*\)|\s*· sisa .*$/i, "");
      if (c.key === "poLineId" || c.key === "receiptLineId") return raw ? String(l.itemName ?? l.itemSku ?? "Baris tertaut") : "—";
      return "—";
    }
    if (c.kind === "uom") return opts!.uoms.find((u) => u.value === String(raw))?.label ?? "—";
    if (c.kind === "date") return showDate(String(raw ?? ""));
    if (c.kind === "qty" || c.kind === "price") return raw === null || raw === undefined || raw === "" ? "—" : (c.kind === "price" ? formatUnitPrice : formatQty)(String(raw));
    return raw === null || raw === undefined || raw === "" ? "—" : String(raw);
  }

  const readColumns = cfg.columns.filter((column) => {
    if (cfg.slug !== "vendor-bills") return true;
    if (column.key === "poLineId") return false;
    if (column.key === "receiptLineId" || column.key === "accountId") return docLines.some((line) => Boolean(line[column.key]));
    return true;
  });
  const submitDraft = status === "draft" && canCreate && ["purchase-orders", "purchase-requests"].includes(cfg.slug);
  const sourceId = encodeURIComponent(id ?? "");
  const canBillOrder = cfg.slug === "purchase-orders" && doc && doc.onHold !== true && status === "posted"
    && !["penuh", "ditutup"].includes(String(doc.billStatus))
    && (["sebagian", "penuh"].includes(String(doc.receiveStatus)) || docLines.some((line) => line.itemType === "service"))
    && has(user, docPerms["vendor-bills"].create);
  const nextStep = !doc || status !== "posted" ? undefined
    : cfg.slug === "purchase-orders" && doc.onHold !== true && !["penuh", "ditutup"].includes(String(doc.receiveStatus)) && has(user, docPerms["goods-receipts"].create)
      ? { href: `/purchasing/receipts/new?poId=${sourceId}`, label: "Buat penerimaan barang" }
    : canBillOrder ? { href: `/purchasing/bills/new?poId=${sourceId}`, label: "Buat tagihan pemasok" }
    : cfg.slug === "goods-receipts" && doc.poId && docLines.some((line) => compareDecimal(String(line.baseQty ?? "0"), String(line.qtyBilled ?? "0")) > 0)
      && has(user, docPerms["vendor-bills"].create)
      ? { href: `/purchasing/bills/new?poId=${encodeURIComponent(String(doc.poId))}&receiptId=${sourceId}`, label: "Buat tagihan pemasok" }
    : cfg.slug === "vendor-bills" && !doc.paymentHold && compareDecimal(String(doc.outstandingAmount ?? "0"), "0") > 0 && has(user, docPerms.payments.create)
      ? { href: `/purchasing/payments/new?billId=${sourceId}`, label: "Buat pembayaran" } : undefined;

  return <>
    <DetailLayout list={{ label: cfg.title, href: cfg.listPath }}
      title={creating ? `${cfg.title} baru` : String(doc?.number || doc?.vendorBillNo || (cfg.slug === "transfer-requests" && status === "approved" ? "Permintaan transfer" : status === "cancelled" ? cfg.title : `Draf ${cfg.title.toLocaleLowerCase("id")}`))}
      status={editing || creating ? <span className="badge warn">Belum disimpan</span> : status && <Status tone={["posted", "approved"].includes(status) ? "good" : status === "cancelled" ? "bad" : status === "pending_approval" ? "warn" : undefined}>{statusLabel[status] ?? status}</Status>}
      identity={doc && id && entity ? { entity, id, branchId: String(doc.branchId ?? doc.requesterBranchId ?? ""), updatedAt: String(doc.updatedAt ?? ""), createdAt: String(doc.createdAt ?? ""), postedAt: String(doc.postedAt ?? "") } : undefined}
      editing={editing || creating} reload={id ? () => reloadDoc() : undefined} createHref={canCreate ? `${cfg.listPath}/new` : undefined} {...neighbors}
      reports={!editing && reportQuery && has(user, "financial_reports:view") ? <Link href={`/purchasing/reports?${reportQuery}`}>Laporan pembelian</Link> : undefined}
      print={!creating && doc && cfg.print ? <a className="button" href={`/api/${cfg.print}/${encodeURIComponent(String(doc.id))}/print`} target="_blank" rel="noopener noreferrer"><Printer /> Cetak</a> : undefined}
      related={!creating && chain.length > 0 && <nav className="document-chain" aria-label="Dokumen terkait" style={{ display: "flex", flexWrap: "wrap", gap: 8, padding: "6px 24px", borderBottom: "1px solid var(--border)", fontSize: 12, alignItems: "center" }}>
      <span className="muted">Dokumen terkait:</span>
      {chain.map((item, idx) => {
        const href = chainTypeToHref(String(item.type ?? ""), String(item.id ?? ""));
        const label = `${String(item.number || "Draf")} (${statusLabel[String(item.status ?? "")] ?? String(item.status ?? "")})`;
        return href ? <Link key={`${String(item.type)}-${String(item.id)}-${idx}`} href={href} className="button outline" style={{ height: 24, padding: "0 8px", fontSize: 12 }}>{label}</Link>
          : <span key={`${String(item.type)}-${String(item.id)}-${idx}`} className="muted">{label}</span>;
      })}
    </nav>}
      actions={!creating && doc && !editing ? [
        cfg.slug === "purchase-requests" && status === "posted" && doc.orderStatus !== "penuh" && has(user, docPerms["purchase-orders"].create) &&
          <Link key="purchase-order" href={`/purchasing/orders/new?purchaseRequestId=${encodeURIComponent(String(doc.id))}`}>Buat pesanan pembelian</Link>,
        canBillOrder && nextStep?.label !== "Buat tagihan pemasok" &&
          <Link key="vendor-bill" href={`/purchasing/bills/new?poId=${encodeURIComponent(String(doc.id))}`}>Buat tagihan pemasok</Link>,
        !creating && doc && !editing && status === "draft" && canCreate && <button key="edit" className="button" onClick={startEdit}>Ubah</button>,
        !submitDraft && status === "draft" && canCreate && <button key="submit" className="button" onClick={() => setAction({ key: "submit", label: "Ajukan", path: `${cfg.apiBase}/${sourceId}/submit` })}>Ajukan</button>,
        !creating && doc && !editing && status !== "cancelled" && (status !== "draft" || ["purchase-orders", "purchase-requests"].includes(cfg.slug)) && canCancel && <button key="cancel" className="button" onClick={() => setAction({ key: "cancel", label: "Batalkan", needsReason: true, path: `${cfg.apiBase}/${encodeURIComponent(String(doc.id))}/cancel` })}>Batalkan</button>,
        !creating && doc && !editing && cfg.slug === "purchase-orders" && status === "pending_approval" && approvalView?.canDecide && <button key="approve" className="button primary" onClick={() => setApprovalDecision("setujui")}>Setujui</button>,
        !creating && doc && !editing && cfg.slug === "purchase-orders" && status === "pending_approval" && approvalView?.canDecide && <button key="return" className="button" onClick={() => setApprovalDecision("kembalikan")}>Kembalikan</button>,
        !creating && doc && !editing && cfg.slug === "purchase-orders" && status === "pending_approval" && approvalView?.canDecide && <button key="reject" className="button" onClick={() => setApprovalDecision("tolak")}>Tolak</button>,
        !creating && doc && !editing && cfg.slug === "purchase-orders" && status === "posted" && canCreate && <button key="vendor-confirm" className="button" onClick={() => setVendorConfirmOpen(true)}>Konfirmasi pemasok</button>,
        !creating && doc && !editing && cfg.slug === "purchase-orders" && status === "posted" && (canCreate || canPost) && <button key="revise" className="button" onClick={() => setReviseOpen(true)}>Revisi baris</button>,
        !creating && doc && !editing && cfg.slug === "goods-receipts" && status === "posted" && canPost && docLines.some((l) => l.inspectionStatus === "menunggu") && <button key="inspect" className="button primary" onClick={() => setInspectOpen(true)}>Inspeksi</button>,
        isOrder && canPost && user.branchIds.includes(String(doc.branchId)) && ["approved", "posted"].includes(status) && <button key="order-hold" className="button" onClick={() => {
          const operation = doc.onHold === true ? "release" : "hold";
          setAction({ key: operation, label: operation === "hold" ? "Tahan pesanan" : "Lepas tahanan", needsReason: true,
            path: cfg.apiBase + "/" + encodeURIComponent(String(doc.id)) + "/" + operation });
        }}>{doc.onHold === true ? "Lepas tahanan" : "Tahan pesanan"}</button>,
        !creating && doc && !editing && extraActions.map((a) => <button key={a.key} className="button" onClick={() => setAction(a)}>{a.key === "copy" ? "Duplikat" : a.label}</button>)
      ].flat() : undefined}
      primary={editing ? <button className="button primary" disabled={saving || linkedOrderHeld} onClick={() => void save()}>{saving ? "Menyimpan…" : "Simpan"}</button> : nextStep ? <Link className="button primary" href={nextStep.href}>{nextStep.label}</Link>
        : submitDraft ? <button className="button primary" onClick={() => setAction({ key: "submit", label: "Ajukan", path: `${cfg.apiBase}/${sourceId}/submit` })}>Ajukan</button>
        : !creating && doc && !editing && (status === "draft" || status === "approved") && canPost && !linkedOrderHeld && <button className="button primary" onClick={() => setAction({ key: "post", label: "Posting", idempotent: true, path: `${cfg.apiBase}/${encodeURIComponent(String(doc.id))}/post` })}>Posting</button>}>
    <div className="document-content">
      {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
      {linkedOrderHeld && <p className="notice" role="alert">Pesanan pembelian ditahan. Penerimaan dan penagihan menunggu pelepasan tahanan.</p>}
      {doc?.onHold === true && <p className="notice" role="status">Pesanan ditahan. {String(doc.holdReason ?? "")}</p>}
      {typeof doc?.fxVatWarning === "string" && <p className="notice" role="status">{doc.fxVatWarning}</p>}
      {emptySource && <p className="notice" role="status">{emptySource}</p>}
      <Toast message={notice} onShown={clearNotice} />
      <section className={["cash-transfers", "cash-transactions"].includes(cfg.slug) ? "document-section cash-document-section" : "document-section"} aria-label="Rincian dokumen">
        {editing ? <>
          <DocTabs fields={fields} values={header}
            lockedFields={isOrder ? [...(id || header.sourceRfqQuoteId ? ["branchId"] : []), ...(header.sourceRfqQuoteId ? ["vendorId", "purchaseRequestId"] : [])] : []}
            onChange={(next) => {
              if (next.paymentTermId !== header.paymentTermId && schedule.length) void confirmDialog("Gunakan jadwal dari termin yang baru?").then((ok) => { if (ok) setSchedule([]); });
              const selectedReceipt = cfg.slug === "purchase-returns" && next.receiptId !== header.receiptId
                ? opts?.receipts.find((r) => r.value === next.receiptId)
                : undefined;
              setHeader({
                ...next,
                ...(next.branchId !== header.branchId ? { warehouseId: "", bankAccountId: "", fromBankAccountId: "", toBankAccountId: "", poId: "" } : {}),
                ...(next.vendorId !== header.vendorId ? { poId: "", vendorAddressSnapshot: "", vendorContactSnapshot: "" } : {}),
                ...(selectedReceipt?.vendorId ? { vendorId: selectedReceipt.vendorId } : {}),
                ...(selectedReceipt?.branchId && !next.branchId ? { branchId: selectedReceipt.branchId } : {}),
                ...(next.docDate !== header.docDate ? { poRate: "" } : {}),
                ...(next.bankAccountId !== header.bankAccountId ? { offsetAccountId: "" } : {}),
                ...(next.fromBranchId !== header.fromBranchId ? { fromWarehouseId: "" } : {}),
                ...(next.toBranchId !== header.toBranchId ? { toWarehouseId: "" } : {}),
              });
            }}
            decimal={(value, set, label) => <DecimalInput value={value} onChange={set} label={label} />}>
          {isOrder && <>
            <DetailSection title="Penawaran pemasok" closed>
              {header.sourceRfqQuoteId && <p className="muted">Pesanan memakai penawaran pemasok.</p>}
              {quotePicker ? <OrderQuotePicker key={header.branchId} branchId={header.branchId} onImport={importQuote} />
                : <button type="button" className="button" disabled={!header.branchId} onClick={() => setQuotePicker(true)}>Ambil baris penawaran</button>}
            </DetailSection>
            <DetailSection title="Alamat dan narahubung" closed>
              <p className="muted">Isian kosong memakai alamat dan narahubung utama yang tersedia saat pesanan dibuat.</p>
              <div className="form-fields">
                {vendorDirectory?.id === header.vendorId && Boolean(vendorDirectory?.addresses?.length) && <label className="form-field">Alamat dari kontak pemasok
                  <Select value={header.vendorAddressId || ""} onChange={(event) => setHeader({ ...header, vendorAddressId: event.target.value })}>
                    <option value="">Ikuti isian atau alamat utama</option>
                    {(vendorDirectory?.addresses ?? []).map((address) => <option key={address.id} value={address.id}>{address.label || address.address}</option>)}
                  </Select>
                </label>}
                {vendorDirectory?.id === header.vendorId && Boolean(vendorDirectory?.contacts?.length) && <label className="form-field">Narahubung dari kontak pemasok
                  <Select value={header.vendorContactId || ""} onChange={(event) => setHeader({ ...header, vendorContactId: event.target.value })}>
                    <option value="">Ikuti isian atau narahubung utama</option>
                    {(vendorDirectory?.contacts ?? []).map((contact) => <option key={contact.id} value={contact.id}>{contact.name}</option>)}
                  </Select>
                </label>}
                {orderAddresses.map(([name, label]) => <label key={name} className="form-field">{label}
                <textarea rows={2} disabled={(name === "vendorAddressSnapshot" && !!header.vendorAddressId) || (name === "vendorContactSnapshot" && !!header.vendorContactId)} value={header[name] || ""} onChange={(event) => setHeader({ ...header, [name]: event.target.value })} />
              </label>)}</div>
            </DetailSection>
            <DetailSection title="Jadwal bayar" closed><OrderSchedule lines={schedule} onChange={setSchedule} /></DetailSection>
            <DetailSection title="Mata uang, diskon, dan pembulatan">
              <div className="form-fields">
                <label className="form-field">Mata uang
                  {currencies.length ? <Select value={poCurrency} onChange={(event) => setHeader({ ...header, currency: event.target.value || "IDR", poRate: "" })}>
                    {!currencies.some((entry) => entry.code === "IDR") && <option value="IDR">IDR · Rupiah</option>}
                    {poCurrency !== "IDR" && !currencies.some((entry) => entry.code === poCurrency) && <option value={poCurrency}>{poCurrency}</option>}
                    {currencies.map((entry) => <option key={entry.code} value={entry.code}>{entry.code} · {entry.name}</option>)}
                  </Select> : <input maxLength={3} value={header.currency ?? "IDR"} onChange={(event) => setHeader({ ...header, currency: event.target.value.toUpperCase(), poRate: "" })} />}
                </label>
                {poCurrency !== "IDR" && <label className="form-field">Kurs ke rupiah
                  <input inputMode="decimal" value={header.poRate || ""} onChange={(event) => setHeader({ ...header, poRate: event.target.value })} />
                  <span className="form-note">{rate ? "Kurs " + formatDecimal(rate.rate) + " berlaku " + showDate(rate.rateDate) + "."
                    : rateProblem || currencyProblem || "Kosongkan agar sistem mencari kurs sesuai tanggal dokumen."}</span>
                </label>}
                {([["poDiscountPercent", "Diskon dokumen (%)"], ["poDiscountAmount", "Diskon dokumen (nominal)"], ["poRounding", "Penyesuaian pembulatan"]] as const).map(([name, label]) => {
                  const raw = header[name] || "";
                  const discErr = name === "poDiscountPercent" && raw.trim() !== ""
                    ? validateDiscountPercent(parseIdrQty(raw, 4) ?? raw)
                    : name === "poDiscountAmount" && raw.trim() !== ""
                      ? validateDiscountAmount(parseIdrAmount(raw) ?? raw, rows.reduce((sum, row) => addDecimal(sum, calculateLineAmounts({
                        qty: row.qty ?? "0", price: row.unitPrice ?? "0", discountPercent: row.discountPercent,
                      }).net, 2), "0"))?.replace("nilai baris", "total baris") ?? null
                      : null;
                  return <label key={name} className="form-field">{label}
                    <input inputMode="decimal" aria-invalid={Boolean(discErr) || undefined} value={raw} onChange={(event) => setHeader({ ...header, [name]: event.target.value })} />
                    {discErr && <span className="field-error" role="alert">{discErr}</span>}
                  </label>;
                })}
              </div>
            </DetailSection>
          </>}
          {isOrder && <form className="inline-actions" onSubmit={(event) => { event.preventDefault(); void addBarcode(); }}>
            <input aria-label="Barcode barang" placeholder="Pindai barcode" value={barcode} disabled={scanning} onChange={(event) => setBarcode(event.target.value)} />
            <button type="submit" className="button" disabled={!barcode.trim() || scanning}>{scanning ? "Mencari…" : "Tambah dari barcode"}</button>
          </form>}
          {showLines && <div>
            <LineTableRegion label="Baris pembelian">
            <table className="data-table document-line-table edit-lines" aria-label="Baris pembelian">
              <thead><tr>{lineActions.header}<th className="line-index">#</th>{cfg.columns.map((c) => <th key={c.key} className={`line-${c.key === "discountPercent" ? "discount" : c.kind}`}>{c.label}</th>)}<th className="line-actions" scope="col"><span className="sr-only">Aksi</span></th></tr></thead>
              <tbody>
                {rows.map((row, idx) => <tr key={idx}>
                  {lineActions.checkbox(idx)}<td>{idx + 1}</td>
                  {cfg.columns.map((c) => <td key={c.key}>{cellEditor(c, row, idx)}</td>)}
                  <td>{lineActions.editButton(idx)}<button type="button" className="button icon-button" aria-label="Hapus baris" onClick={() => { lineActions.clear(); setRows(rows.length > 1 ? rows.filter((_, i) => i !== idx) : [cfg.emptyRow ? cfg.emptyRow() : {}]); }}><Trash2 /></button></td>
                </tr>)}
              </tbody>
            </table>
            </LineTableRegion>
            {lineActions.toolbar}
            <LineSummary quantities={cfg.columns.some((column) => column.key === "qty") ? rows.map((row) => row.qty ?? "0") : undefined}
              amounts={cfg.columns.some((column) => column.key === "unitPrice") ? rows.map((row) => calculateLineAmounts({
                qty: row.qty ?? "0", price: row.unitPrice ?? "0", discountPercent: row.discountPercent,
              }).net) : undefined} />
            {cfg.slug === "purchase-orders" && (() => {
              const totals = calculateDocumentTotals(rows.map((row) => {
                const line = calculateLineAmounts({ qty: row.qty ?? "0", price: row.unitPrice ?? "0", discountPercent: row.discountPercent });
                const tax = opts.taxCodes.find((t) => t.value === row.taxCodeId);
                const rule = effectiveTaxRule(tax?.rates, header.docDate ?? today());
                const taxable = !["zero_rated", "exempt", "non_object"].includes(tax?.treatment ?? "");
                return { ...line, taxRate: taxable ? rule?.ratePercent : undefined, taxInclusive: tax?.priceInclusive,
                  dppNumerator: rule?.dppNumerator, dppDenominator: rule?.dppDenominator };
              }));
              const hasOrderDiscount = !isZeroDecimalString(parseIdrQty(header.poDiscountPercent || "0", 4) ?? "0")
                || !isZeroDecimalString(parseIdrAmount(header.poDiscountAmount || "0") ?? "0");
              const rounding = parseSignedIdrAmount(header.poRounding || "0") ?? "0";
              const payableCharges = sumDecimals(charges.filter((charge) => charge.addsToPayable === "true").map((charge) => charge.amount || "0"));
              const total = addDecimal(addDecimal(totals.total, rounding), payableCharges);
              const terbilang = poCurrency === "IDR" && !hasOrderDiscount ? formatTerbilangIdr(total) : "";
              return <div className="inline-actions line-summary" style={{ flexWrap: "wrap", marginTop: 4 }}>
                <span>Subtotal <strong>{formatDecimal(totals.subtotal)}</strong></span>
                {!isZeroDecimalString(totals.discount) && <span>Diskon <strong>{formatDecimal(totals.discount)}</strong></span>}
                {hasOrderDiscount ? <span className="muted">Pajak dan total setelah diskon dokumen dihitung saat disimpan.</span> : <>
                  <span>Pajak (est.) <strong>{formatDecimal(totals.tax)}</strong></span>
                  <span>Total akhir (est.) <strong>{poCurrency} {formatDecimal(total)}</strong></span>
                </>}
                {terbilang && <span className="muted" style={{ flexBasis: "100%" }}>Terbilang: {terbilang}</span>}
              </div>;
            })()}
            {lineActions.dialogs((index) => cfg.columns.map((column) => ({ label: column.label, input: cellEditor(column, rows[index], index) })))}
          </div>}
          {cfg.chargeColumns && <div style={{ marginTop: 16 }}>
            <h2>{cfg.chargeTitle ?? "Biaya tambahan"}</h2>
            <div className="table-wrap">
              <table className="data-table">
                <thead><tr><th>#</th>{cfg.chargeColumns.map((c) => <th key={c.key}>{c.label}</th>)}<th /></tr></thead>
                <tbody>
                  {charges.map((row, idx) => <tr key={idx}>
                    <td>{idx + 1}</td>
                    {cfg.chargeColumns!.map((c) => <td key={c.key} style={c.width ? { minWidth: c.width } : undefined}>
                      {c.kind === "select" ? <Select value={row[c.key] ?? ""} onChange={(e) => updateCharge(idx, c.key, e.target.value)}>
                        <option value="">—</option>
                        {(c.options?.(opts, header, ctx) ?? []).map((opt) => <option key={opt.value} value={opt.value}>{opt.label}</option>)}
                      </Select>
                        : c.kind === "price" || c.kind === "qty" ? <DecimalInput value={row[c.key] ?? ""} qty={c.kind === "qty"} label={c.label} onChange={(v) => updateCharge(idx, c.key, v)} />
                          : c.kind === "date" ? <DateInput value={row[c.key] ?? ""} onChange={(e) => updateCharge(idx, c.key, e.target.value)} />
                            : <input value={row[c.key] ?? ""} onChange={(e) => updateCharge(idx, c.key, e.target.value)} />}
                    </td>)}
                    <td><button type="button" className="button icon-button" aria-label="Hapus baris biaya" onClick={() => setCharges(charges.length > 1 ? charges.filter((_, i) => i !== idx) : [newCharge(cfg)])}><Trash2 /></button></td>
                  </tr>)}
                </tbody>
              </table>
              <button type="button" className="button" style={{ marginTop: 8 }} onClick={() => setCharges([...charges, newCharge(cfg)])}><Plus /> {cfg.chargeTitle ? "Tambah potongan" : "Tambah biaya"}</button>
            </div>
          </div>}
          <CustomFields state={custom} />
          </DocTabs>
        </> : doc && <>
          <CustomFieldsView state={custom} />
          <DetailSection title="Informasi dokumen"><dl className="detail-grid document-fields">
            {fields.filter((f) => h[f.name] && f.kind !== "check").map((f) => <div key={f.name}><dt>{f.label.replace(/\s*\((opsional|kosong = seluruhnya|default karantina)\)/gi, "")}</dt><dd>{f.kind === "select" ? (f.options?.find((o) => o.value === h[f.name])?.label.replace(/\s*\(sisa [^)]*\)|\s*· sisa .*$/i, "") ?? linkedName(f.name, doc)) : f.kind === "decimal" ? formatDecimal(h[f.name]) : f.kind === "date" ? showDate(h[f.name]) : h[f.name]}</dd></div>)}
            {!fields.some((f) => ["branchId", "requesterBranchId"].includes(f.name) && h[f.name]) && <div><dt>Cabang</dt><dd>{opts.branchName[String(doc.branchId ?? doc.requesterBranchId)] ?? "—"}</dd></div>}
            {doc.vendorName !== undefined && doc.vendorName !== "" && !fields.some((f) => f.label === "Pemasok" && h[f.name]) && <div><dt>Pemasok</dt><dd>{String(doc.vendorName)}</dd></div>}
            {doc.receiveStatus !== undefined && <div><dt>Status diterima</dt><dd>{statusLabel[String(doc.receiveStatus)] ?? String(doc.receiveStatus)}</dd></div>}
            {doc.billStatus !== undefined && <div><dt>Status ditagih</dt><dd>{statusLabel[String(doc.billStatus)] ?? String(doc.billStatus)}</dd></div>}
            {doc.paymentStatus !== undefined && <div><dt>Status pembayaran</dt><dd>{statusLabel[String(doc.paymentStatus)] ?? String(doc.paymentStatus)}</dd></div>}
            {doc.inspectionRequired === true && <div><dt>Inspeksi masuk</dt><dd>Wajib (karantina)</dd></div>}
            {doc.matchStatus !== undefined && <div><dt>Hasil cocok 3 arah</dt><dd>{statusLabel[String(doc.matchStatus)] ?? String(doc.matchStatus)} {doc.matchNotes ? "— " + String(doc.matchNotes) : ""}</dd></div>}
            {doc.paymentHold === true && <div><dt>Tahan pembayaran</dt><dd>Ya {doc.paymentHoldReason ? "— " + String(doc.paymentHoldReason) : ""}</dd></div>}
            {doc.subtotal !== undefined && <div><dt>Subtotal</dt><dd className="numeric">{formatDecimal(String(doc.subtotal))}</dd></div>}
            {doc.discountTotal !== undefined && !isZeroDecimalString(String(doc.discountTotal)) && <div><dt>Diskon</dt><dd className="numeric">{formatDecimal(String(doc.discountTotal))}</dd></div>}
            {doc.taxTotal !== undefined && <div><dt>Pajak</dt><dd className="numeric">{formatDecimal(String(doc.taxTotal))}</dd></div>}
            {doc.chargesTotal !== undefined && !isZeroDecimalString(String(doc.chargesTotal)) && <div><dt>Biaya tambahan</dt><dd className="numeric">{formatDecimal(String(doc.chargesTotal))}</dd></div>}
            {isOrder && <>
              {Boolean(doc.sourceRfqQuoteId) && <div><dt>Sumber baris</dt><dd>Penawaran pemasok</dd></div>}
              {Boolean(doc.currency) && <div><dt>Mata uang</dt><dd>{String(doc.currency)}</dd></div>}
              {Boolean(doc.currency && doc.currency !== "IDR") && <div><dt>Kurs ke rupiah</dt><dd>{formatDecimal(String(doc.exchangeRate ?? ""))}</dd></div>}
              {Boolean(doc.headerDiscountAmount && !isZeroDecimalString(String(doc.headerDiscountAmount))) && <div><dt>Diskon dokumen</dt><dd>{formatDecimal(String(doc.headerDiscountAmount))}</dd></div>}
              {Boolean(doc.roundingAdjustment && !isZeroDecimalString(String(doc.roundingAdjustment))) && <div><dt>Penyesuaian pembulatan</dt><dd>{formatDecimal(String(doc.roundingAdjustment))}</dd></div>}
              {Boolean(doc.releaseReason) && doc.onHold !== true && <div><dt>Alasan lepas tahanan</dt><dd>{String(doc.releaseReason)}</dd></div>}
            </>}
            {doc.grandTotal !== undefined && <div><dt>Total</dt><dd className="numeric">{formatDecimal(String(doc.grandTotal))}</dd></div>}
            {doc.withholdingAmount !== undefined && <div><dt>Potongan PPh</dt><dd className="numeric">{formatDecimal(String(doc.withholdingAmount))}</dd></div>}
            {doc.amountPayable !== undefined && <div><dt>Total yang harus dibayar</dt><dd className="numeric">{formatDecimal(String(doc.amountPayable))}</dd></div>}
            {Boolean(doc.paidAmount) && <div><dt>Sudah dibayar</dt><dd className="numeric">{formatDecimal(String(doc.paidAmount))}</dd></div>}
            {Boolean(doc.outstandingAmount) && <div><dt>Sisa utang</dt><dd className="numeric">{formatDecimal(String(doc.outstandingAmount))}</dd></div>}
            {doc.bankAmount !== undefined && <div><dt>Kas/bank keluar</dt><dd className="numeric">{formatDecimal(String(doc.bankAmount))}</dd></div>}
            {Boolean(doc.unallocatedAmount) && <div><dt>Belum dialokasikan</dt><dd className="numeric">{formatDecimal(String(doc.unallocatedAmount))}</dd></div>}
            {doc.dispatchStatus !== undefined && <div><dt>Status pengiriman</dt><dd>{statusLabel[String(doc.dispatchStatus)] ?? String(doc.dispatchStatus)}</dd></div>}
            {approval && approval.requiredRole ? <div><dt>Persetujuan</dt><dd>{statusLabel[String(approval.status)] ?? String(approval.status)} — peran {String(approval.requiredRole)}</dd></div> : null}
            {Boolean(doc.vendorConfirmationNo) && <div><dt>No. konfirmasi pemasok</dt><dd>{String(doc.vendorConfirmationNo)}</dd></div>}
            {Boolean(doc.vendorConfirmationDate) && <div><dt>Tgl. konfirmasi pemasok</dt><dd>{showDate(String(doc.vendorConfirmationDate))}</dd></div>}
            {Boolean(doc.termsText || doc.termsSnapshot || doc.termsContent) && <div className="wide"><dt>Syarat &amp; ketentuan</dt><dd style={{ whiteSpace: "pre-wrap" }}>{String(doc.termsText ?? doc.termsSnapshot ?? doc.termsContent)}</dd></div>}
          </dl></DetailSection>
          {isOrder && orderAddresses.some(([name]) => doc[name]) && <DetailSection title="Alamat dan narahubung">
            <dl className="detail-grid">{orderAddresses.filter(([name]) => doc[name]).map(([name, label]) =>
              <div key={name}><dt>{label}</dt><dd style={{ whiteSpace: "pre-wrap" }}>{String(doc[name])}</dd></div>)}</dl>
          </DetailSection>}
          {isOrder && Array.isArray(doc.paymentSchedule) && doc.paymentSchedule.length > 0 && <DetailSection title="Jadwal bayar">
            <DataTable title="Jadwal bayar" rows={doc.paymentSchedule as (Row & { id: string })[]} columns={[
              { key: "dueDate", label: "Jatuh tempo", render: (line) => showDate(String(line.dueDate)) },
              { key: "portionPercent", label: "Porsi (%)", numeric: true, render: (line) => formatQty(String(line.portionPercent)) },
              { key: "amount", label: "Nilai", numeric: true, render: (line) => formatDecimal(String(line.amount)) },
              { key: "description", label: "Keterangan", render: (line) => String(line.description || "—") },
            ]} />
          </DetailSection>}
          {showLines && docLines.length > 0 && <LineTableRegion label="Baris pembelian">
            <table className="data-table document-line-table" aria-label="Baris pembelian">
              <thead><tr>{readColumns.map((c) => <th scope="col" key={c.key}>{c.key === "taxCodeId" ? "Kode pajak" : c.label.replace(/\s*\(opsional\)/, "")}</th>)}
                {cfg.slug === "goods-receipts" && <th>Inspeksi</th>}
                {cfg.slug === "purchase-orders" && <><th>Diterima</th><th>Ditagih</th><th>Diretur</th><th>Diskon dok.</th></>}
                {(cfg.slug === "purchase-orders" || cfg.slug === "vendor-bills") && <><th>DPP</th><th>Nilai pajak</th></>}
                {cfg.slug === "purchase-orders" && <th>Total</th>}
              </tr></thead>
              <tbody>
                {docLines.map((l, i) => <tr key={String(l.id ?? i)}>
                  {readColumns.map((c) => <td key={c.key} className={c.key === "itemId" ? "document-line-item" : c.kind === "qty" || c.kind === "price" ? "numeric" : undefined}>{cellDisplay(c, l)}</td>)}
                  {cfg.slug === "goods-receipts" && <td>{statusLabel[String(l.inspectionStatus ?? "")] ?? String(l.inspectionStatus ?? "—").replace(/^./, (initial) => initial.toUpperCase())}</td>}
                  {cfg.slug === "purchase-orders" && <>
                    <td className="numeric">{l.qtyReceived !== undefined ? formatQty(String(l.qtyReceived)) : "—"}</td>
                    <td className="numeric">{l.qtyBilled !== undefined ? formatQty(String(l.qtyBilled)) : "—"}</td>
                    <td className="numeric">{l.qtyReturned !== undefined ? formatQty(String(l.qtyReturned)) : "—"}</td>
                    <td className="numeric">{l.allocatedHeaderDiscount !== undefined ? formatDecimal(String(l.allocatedHeaderDiscount)) : "—"}</td>
                  </>}
                  {(cfg.slug === "purchase-orders" || cfg.slug === "vendor-bills") && <>
                    <td className="numeric">{l.taxBase !== undefined ? formatDecimal(String(l.taxBase)) : "—"}</td>
                    <td className="numeric">{l.taxAmount !== undefined ? formatDecimal(String(l.taxAmount)) : "—"}</td>
                  </>}
                  {cfg.slug === "purchase-orders" && <td className="numeric">{l.lineTotal !== undefined ? formatDecimal(String(l.lineTotal)) : "—"}</td>}
                </tr>)}
              </tbody>
            </table>
          </LineTableRegion>}
          {docCharges.length > 0 && <div className="table-wrap" style={{ marginTop: 12 }}>
            <table className="data-table">
              <thead><tr><th>Biaya tambahan</th><th>Nilai</th><th>Tambah nilai stok</th><th>Tambah utang</th></tr></thead>
              <tbody>
                {docCharges.map((c, i) => <tr key={String(c.id ?? i)}>
                  <td>{String(c.description ?? "—")}</td><td className="numeric">{formatDecimal(String(c.amount ?? "0"))}</td>
                  <td>{c.addsToStock ? "Ya" : "Tidak"}</td><td>{c.addsToPayable ? "Ya" : "Tidak"}</td>
                </tr>)}
              </tbody>
            </table>
          </div>}
          {cfg.slug === "payments" && ((doc.deductions as Row[] | undefined) ?? []).length > 0 && <div className="table-wrap" style={{ marginTop: 12 }}>
            <table className="data-table">
              <thead><tr><th>Potongan</th><th>Nilai</th><th>Akun</th><th>Keterangan</th></tr></thead>
              <tbody>
                {(doc.deductions as Row[]).map((d, i) => <tr key={String(d.id ?? i)}>
                  <td>{deductionTypes.find((t) => t.value === d.type)?.label ?? "—"}</td><td className="numeric">{formatDecimal(String(d.amount ?? "0"))}</td>
                  <td>{opts.accounts.find((a) => a.value === d.accountId)?.label ?? "—"}</td><td>{String(d.description ?? "—")}</td>
                </tr>)}
              </tbody>
            </table>
          </div>}
          {cfg.slug === "payments" && <PaymentAllocations doc={doc} opts={opts} onDone={(msg) => reloadDoc(msg)} />}

        </>}
      </section>
    </div>
    </DetailLayout>
    {confirmAdvance && <DocumentForm title="Simpan tanpa alokasi tagihan?"
      description="Pembayaran ini berjenis Pembayaran tagihan, tetapi belum ada tagihan yang dialokasikan. Sistem akan mencatatnya sebagai uang muka pemasok sampai dialokasikan. Lanjutkan?"
      submitLabel="Lanjut sebagai uang muka" fields={[]}
      onClose={() => setConfirmAdvance(false)}
      onSave={async () => { setConfirmAdvance(false); await save(true); }} />}
    {action && <DocumentForm title={action.label}
      description={action.key === "post" && docUnallocatedPayment
        ? "Pembayaran ini berjenis Pembayaran tagihan, tetapi belum ada tagihan yang dialokasikan. Sistem akan mencatatnya sebagai uang muka pemasok."
        : "Tindakan ini dicatat dalam audit."}
      submitLabel={action.key === "post" && docUnallocatedPayment ? "Posting sebagai uang muka" : action.label}
      fields={action.needsReason ? [reasonField(true)] : []}
      onClose={() => setAction(undefined)}
      onSave={async (values) => { await runAction(values); }} />}
    {inspectOpen && doc && <DocumentForm title="Inspeksi barang masuk" description="Putuskan lulus atau tolak untuk baris yang menunggu inspeksi." submitLabel="Simpan inspeksi"
      fields={[
        { name: "postingDate", label: "Tanggal posting", kind: "date", required: true, value: today() },
        { name: "decision", label: "Keputusan", kind: "select", required: true, value: "lulus", options: [{ value: "lulus", label: "Lulus (pindah ke gudang tujuan)" }, { value: "tolak", label: "Tolak (keluarkan stok)" }] },
        reasonField(true),
      ]}
      onClose={() => setInspectOpen(false)}
      onSave={async (values) => {
        const pending = docLines.filter((l) => l.inspectionStatus === "menunggu");
        const { data } = await api<{ data: Row }>(`/goods-receipts/${encodeURIComponent(String(doc.id))}/inspect`, {
          method: "POST",
          body: JSON.stringify({
            version: Number(doc.version ?? 1),
            postingDate: String(values.postingDate ?? today()),
            lines: pending.map((l) => ({ lineId: String(l.id), decision: String(values.decision ?? "lulus"), reason: String(values.reason ?? "") })),
          }),
        });
        setDoc(data);
        setInspectOpen(false);
        setNotice("Hasil inspeksi tersimpan.");
      }} />}
    {reviseOpen && doc && <RevisePOLinesDialog doc={doc} lines={docLines} warehouses={opts.warehouses.filter((w) => !doc.branchId || w.branchId === String(doc.branchId))}
      onClose={() => setReviseOpen(false)}
      onSaved={(updated) => {
        setDoc(updated);
        setReviseOpen(false);
        setNotice(updated.status === "pending_approval" ? "Revisi diajukan untuk persetujuan ulang." : "Revisi baris PO tersimpan.");
      }} />}
    {approvalDecision && approvalView && doc && <DocumentForm
      title={approvalDecision === "setujui" ? "Setujui pesanan pembelian" : approvalDecision === "kembalikan" ? "Kembalikan pesanan pembelian" : "Tolak pesanan pembelian"}
      description="Keputusan persetujuan dicatat dalam audit."
      submitLabel={approvalDecision === "setujui" ? "Setujui" : approvalDecision === "kembalikan" ? "Kembalikan" : "Tolak"}
      fields={[reasonField(approvalDecision !== "setujui")]}
      onClose={() => setApprovalDecision(undefined)}
      onSave={async (values) => {
        const text = String(values.reason ?? "").trim();
        await api(`/approvals/${encodeURIComponent(approvalView.id)}/decide`, {
          method: "POST",
          body: JSON.stringify({ decision: approvalDecision, reason: text || approvalDecision }),
        });
        setApprovalDecision(undefined);
        reloadDoc(approvalDecision === "setujui" ? "Keputusan persetujuan tersimpan." : "Dokumen diperbarui sesuai keputusan persetujuan.");
      }} />}
    {vendorConfirmOpen && doc && <DocumentForm
      title="Konfirmasi pemasok"
      description="Catat nomor dan tanggal konfirmasi dari pemasok."
      submitLabel="Simpan konfirmasi"
      fields={[
        { name: "vendorConfirmationNo", label: "No. konfirmasi pemasok", kind: "text", required: true, value: String(doc.vendorConfirmationNo ?? "") },
        { name: "vendorConfirmationDate", label: "Tanggal konfirmasi", kind: "date", required: true, value: String(doc.vendorConfirmationDate ?? today()) },
      ]}
      onClose={() => setVendorConfirmOpen(false)}
      onSave={async (values) => {
        const { data } = await api<{ data: Row }>(`/purchase-orders/${encodeURIComponent(String(doc.id))}/vendor-confirmation`, {
          method: "POST",
          body: JSON.stringify({
            version: Number(doc.version ?? 1),
            vendorConfirmationNo: String(values.vendorConfirmationNo ?? "").trim(),
            vendorConfirmationDate: String(values.vendorConfirmationDate ?? "").trim(),
          }),
        });
        setDoc(data);
        setVendorConfirmOpen(false);
        setNotice("Konfirmasi pemasok tersimpan.");
      }} />}
  </>;
}

function newCharge(cfg: DocConfig): Dict {
  return cfg.emptyCharge?.() ?? { description: "", amount: "", addsToStock: "false", addsToPayable: "false", accountId: "" };
}

// Dokumen tertaut yang tidak ada di daftar pilihan (mis. sudah ditutup): pakai nama dari respons.
function linkedName(field: string, doc: Row) {
  const key = ({ poId: "poNumber", receiptId: "receiptNumber", bankAccountId: "bankAccountName", fromBankAccountId: "fromBankAccountName", toBankAccountId: "toBankAccountName", feeAccountId: "feeAccountName", offsetAccountId: "offsetAccountName", partyId: "partyName", billId: "billNumber", vendorId: "vendorName", warehouseId: "warehouseName", fromWarehouseId: "fromWarehouseName", toWarehouseId: "toWarehouseName" } as Record<string, string>)[field];
  return String((key && doc[key]) || "—");
}

function PaymentAllocations({ doc, opts, onDone }: { doc: Row; opts: Opts; onDone: (msg: string) => void }) {
  const [problem, setProblem] = useState("");
  const [billId, setBillId] = useState("");
  const [amount, setAmount] = useState("");
  const [releasingId, setReleasingId] = useState<string>();
  const allocs = ((doc.allocations as Row[] | undefined) ?? []);
  const unallocated = String(doc.unallocatedAmount ?? "0.00");
  const posted = doc.status === "posted";
  const canAllocate = posted && !isZeroDecimalString(unallocated);

  async function allocate() {
    if (!billId || !amount) { setProblem("Pilih tagihan dan isi jumlah alokasi."); return; }
    setProblem("");
    try {
      await api(`/payments/${encodeURIComponent(String(doc.id))}/allocate`, {
        method: "POST", body: JSON.stringify({ version: Number(doc.version ?? 1), allocations: [{ billId, amount }] }),
      });
      setBillId(""); setAmount("");
      onDone("Alokasi tersimpan.");
    } catch (e) { setProblem(e instanceof ApiError ? e.message : "Gagal mengalokasikan pembayaran."); }
  }

  return <div style={{ marginTop: 16 }}>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {canAllocate && <div className="form-fields" style={{ marginBottom: 12 }}>
      <label className="form-field"><span>Alokasikan ke tagihan</span>
        <Select value={billId} onChange={(e) => setBillId(e.target.value)}>
          <option value="">Pilih tagihan</option>
          {opts.bills.map((b) => <option key={b.value} value={b.value}>{b.label}</option>)}
        </Select></label>
      <label className="form-field"><span>Jumlah alokasi</span>
        <DecimalInput value={amount} label="Jumlah alokasi" onChange={setAmount} /></label>
      <div className="form-field"><span>&nbsp;</span><button type="button" className="button primary" onClick={() => void allocate()}>Alokasikan</button></div>
    </div>}
    {allocs.length > 0 && <DataTable title="Alokasi pembayaran" rows={allocs.map((a): Record<string, unknown> & { id: string } => ({ ...a, id: String(a.id) }))} columns={[
      { key: "billNumber", label: "Tagihan", render: (r) => String(r.billNumber || (r.targetType === "advance" ? "Uang muka" : "—")) },
      { key: "amount", label: "Jumlah", numeric: true, render: (r) => formatDecimal(String(r.amount ?? "0")) },
      { key: "status", label: "Status", render: (r) => <Status tone={r.status === "aktif" ? "good" : undefined}>{String(r.status === "aktif" ? "Aktif" : "Dilepas")}</Status> },
      { key: "id", label: "Aksi", render: (r) => r.status === "aktif" && r.billId ? <button className="button" onClick={() => setReleasingId(String(r.id))}>Lepas alokasi</button> : null },
    ]} />}
    {releasingId && <DocumentForm title="Lepas alokasi pembayaran" description="Sisa utang tagihan akan kembali dan nilai dicatat sebagai uang muka pemasok." submitLabel="Lepas alokasi"
      fields={[reasonField(true)]}
      onClose={() => setReleasingId(undefined)}
      onSave={async (values) => {
        await api(`/payment-allocations/${encodeURIComponent(releasingId)}/release`, {
          method: "POST",
          body: JSON.stringify({ reason: String(values.reason ?? "") }),
        });
        setReleasingId(undefined);
        onDone("Alokasi dilepas.");
      }} />}
  </div>;
}
