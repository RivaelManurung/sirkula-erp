"use client";

import { LineTableRegion } from "@/components/line-table-region";
import { useItemUnits } from "@/lib/use-item-units";
import { showDate, today } from "@/lib/business-date";
import { receiptAllocations } from "./payload";
import { DetailLayout, useDetailNeighbors } from "@/components/detail-layout";
import { LineSummary, useLineActions } from "@/components/line-actions";
import { entityForEndpoint } from "@/lib/document-links";
import { CustomFields, useCustomFields } from "@/components/custom-fields";
import { DateInput } from "@/components/date-input";
import { DocTabs } from "@/components/doc-tabs";
import Link from "next/link";
import { useRouter } from "next/navigation";
import { CircleAlert, Plus, Printer, ShieldAlert, Trash2 } from "lucide-react";
import { Fragment, useEffect, useMemo, useRef, useState, useCallback } from "react";
import { DocumentForm, type Field } from "@/components/document-form";
import { PageHeader } from "@/components/page-header";
import { useSession } from "@/components/session";
import { DataTable, EmptyState, Status } from "@/components/table";
import { clampNonNegative, compareDecimal, formatDecimal, formatUnitPrice, hasFractionalQuantity, calculateLineAmounts, mulDecimal, subDecimal, validateDiscountAmount, validateDiscountPercent, formatQty, trimZeros } from "@/lib/decimal";
import { isSalesRole, api, ApiError, has } from "@/lib/api";
import {
  isZeroDecimal,
  salesChainTypeToHref,
  salesDocRouteMap,
  salesSlugToChainType,
  salesStatusLabels,
} from "@/lib/sales";
import { reason as reasonField, statusColumn } from "@/lib/screen-fields";
import {
  loadSalesOpts,
  salesDocConfigs,
  salesDocPerms,
  type Dict,
  type Row,
  type SalesCtx,
  type SalesDocAction,
  type SalesDocConfig,
  type SalesOpts,
  type SalesReference,
} from "./model";
import {
  dropDerivedDiscounts,
  invoiceDocDiscount,
  invoiceRowsFromDelivery,
  pickItem,
  pickOrderLine,
  receiptFormFromDoc,
  remainingQty,
  scalarFields,
  trimDecimal,
} from "./payload";
import { DecimalInput } from "./decimal-input";
import "@/components/document-page.css";
import { Select } from "@/components/select";
import { toast } from "@/lib/toast";
import { Toast } from "@/components/toast";

function emptyHeader(cfg: SalesDocConfig, o: SalesOpts, ctx: SalesCtx): Dict {
  const out: Dict = {};
  for (const f of cfg.header(o, ctx)) {
    out[f.name] = typeof f.value === "string" ? f.value : "";
  }
  return out;
}

export function SalesDocPage({ slug, id }: { slug: string; id?: string }) {
  const user = useSession();
  const apiSlug = salesDocRouteMap[slug] ?? slug;
  const cfg = salesDocConfigs[apiSlug];
  const perms = cfg ? salesDocPerms[cfg.slug] : undefined;
  const canView = !!perms && has(user, perms.view);
  if (!cfg || !perms || !canView) {
    return (
      <>
        <PageHeader title="Penjualan" />
        <EmptyState
          icon={ShieldAlert}
          title="Akses ditolak"
          description="Akun Anda tidak memiliki hak untuk membuka halaman ini."
          action={
            <Link className="button" href="/">
              Kembali ke beranda
            </Link>
          }
        />
      </>
    );
  }
  if (!id && !has(user, [perms.create])) {
    return (
      <>
        <PageHeader title={cfg.title} />
        <EmptyState
          icon={ShieldAlert}
          title="Tidak bisa membuat dokumen"
          description={`Akun Anda hanya dapat melihat ${cfg.title.toLocaleLowerCase("id")}, tidak membuatnya.`}
          action={<Link className="button" href={cfg.listPath}>Kembali ke daftar</Link>}
        />
      </>
    );
  }
  return <SalesWorkspace key={(id ?? "new") + cfg.slug} cfg={cfg} id={id} />;
}

function scopedReferences(entries: SalesReference[], header: Dict, selected: string) {
  return entries.filter((entry) => entry.value === selected ||
    ((!header.branchId || !entry.branchId || entry.branchId === header.branchId) &&
     (!header.customerId || !entry.customerId || entry.customerId === header.customerId)));
}

function rowFromDocLine(line: Row): Dict {
  const allocs = Array.isArray(line.allocations) ? (line.allocations as Row[]) : [];
  const firstAlloc = allocs[0] ?? {};
  const out: Dict = dropDerivedDiscounts(scalarFields(line), "discountPercent", "discountAmount");
  if (!out.batchNo && firstAlloc.batchNo) out.batchNo = String(firstAlloc.batchNo);
  if (!out.serialNo && firstAlloc.serialNo) out.serialNo = String(firstAlloc.serialNo);
  if (!out.mfgDate && firstAlloc.mfgDate) out.mfgDate = String(firstAlloc.mfgDate);
  if (!out.expiryDate && firstAlloc.expiryDate) out.expiryDate = String(firstAlloc.expiryDate);
  if (!out.overrideReason && firstAlloc.overrideReason) out.overrideReason = String(firstAlloc.overrideReason);
  return out;
}

function SalesWorkspace({ cfg, id }: { cfg: SalesDocConfig; id?: string }) {
  const router = useRouter();
  const user = useSession();
  const perms = salesDocPerms[cfg.slug];
  const canCost = has(user, ["costing:view"]);
  const [opts, setOpts] = useState<SalesOpts>();
  const [doc, setDoc] = useState<Row>();
  const [header, setHeader] = useState<Dict>({});
  const [rows, setRows] = useState<Dict[]>([]);
  const entity = entityForEndpoint(cfg.apiBase);
  const neighbors = useDetailNeighbors(cfg.listPath, id);
  const lineActions = useLineActions(rows.length, (count) => setRows((current) => [
    ...current, ...Array.from({ length: count }, () => ({})),
  ]), (ids) => setRows((current) => current.filter((_, index) => !ids.includes(index))));
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [saving, setSaving] = useState(false);
  const [editing, setEditing] = useState(!id);
  const unitsByItem = useItemUnits(editing ? rows.map((row) => row.itemId) : []);
  const [ready, setReady] = useState(false);
  const [activeAction, setActiveAction] = useState<SalesDocAction>();
  const [confirmAdvance, setConfirmAdvance] = useState<"save" | "post">();
  const [confirmPost, setConfirmPost] = useState(false);
  const [reasonAction, setReasonAction] = useState<"cancel">();
  const [reviseOpen, setReviseOpen] = useState(false);
  const [releaseOpen, setReleaseOpen] = useState(false);
  const [exposure, setExposure] = useState<Row>();
  const [chain, setChain] = useState<Row[]>([]);
  const [invoiceDeliveries, setInvoiceDeliveries] = useState<{ key: string; rows: Row[]; failures: boolean }>();
  const appliedOrder = useRef("");
  const [orderLines, setOrderLines] = useState<SalesCtx["orderLines"]>([]);
  const [deliveryLines, setDeliveryLines] = useState<SalesCtx["deliveryLines"]>([]);
  const readyRef = useRef(false);
  const rowsRef = useRef<Dict[]>([]);
  rowsRef.current = rows;
  const invoiceOrders = useRef(new Map<string, Row>());
  const [addresses, setAddresses] = useState<SalesCtx["addresses"]>([]);
  const creating = !id;
  const custom = useCustomFields(cfg.slug === "sales-orders" ? "sales_order" : undefined, id);

  const ctx = useMemo<SalesCtx>(
    () => ({ orderLines, deliveryLines, invoiceLines: [], addresses }),
    [addresses, orderLines, deliveryLines],
  );

  const deliveryScope = `${header.branchId ?? ""}:${header.customerId ?? ""}`;
  useEffect(() => {
    if (!editing || cfg.slug !== "sales-invoices" || !opts) return;
    const controller = new AbortController();
    const candidates = opts.deliveryRows.filter((note) => (!header.branchId || note.branchId === header.branchId)
      && (!header.customerId || note.customerId === header.customerId));
    async function loadCandidates() {
      const available: Row[] = [];
      let failures = false;
      for (let start = 0; start < candidates.length && !controller.signal.aborted; start += 8) {
        const results = await Promise.allSettled(candidates.slice(start, start + 8).map(async (note) => {
          const { data } = await api<{ data: Row }>(`/delivery-notes/${encodeURIComponent(String(note.id))}`, { signal: controller.signal });
          const lines = Array.isArray(data.lines) ? data.lines as Row[] : [];
          return lines.some((line) => compareDecimal(remainingQty(line, "qtyInvoicedBase", "qtyReturnedBase"), "0") > 0) ? note : undefined;
        }));
        for (const result of results) {
          if (result.status === "rejected") failures = true;
          else if (result.value) available.push(result.value);
        }
      }
      if (!controller.signal.aborted) setInvoiceDeliveries({ key: deliveryScope, rows: available, failures });
    }
    void loadCandidates();
    return () => controller.abort();
  }, [cfg.slug, deliveryScope, editing, header.branchId, header.customerId, opts]);

  // Daftar /parties tidak memuat alamat; ambil dari detail pelanggan terpilih.
  useEffect(() => {
    setAddresses([]);
    if (!header.customerId) return;
    let alive = true;
    api<{ data: Row }>(`/parties/${encodeURIComponent(header.customerId)}`)
      .then((r) => {
        if (!alive) return;
        const list = Array.isArray(r.data.addresses) ? (r.data.addresses as Row[]) : [];
        setAddresses(list.map((a) => ({
          value: String(a.id ?? ""),
          label: [a.label, a.address, a.city].filter(Boolean).join(" — ") || "Alamat",
        })));
      })
      .catch(() => undefined);
    return () => { alive = false; };
  }, [header.customerId]);

  async function addFromDelivery(deliveryId: string) {
    setProblem("");
    setNotice("");
    try {
      const dn = (await api<{ data: Row }>(`/delivery-notes/${encodeURIComponent(deliveryId)}`)).data;
      const orderId = String(dn.salesOrderId ?? "");
      const order = orderId ? (await api<{ data: Row }>(`/sales-orders/${encodeURIComponent(orderId)}`)).data : undefined;
      const added = invoiceRowsFromDelivery(dn, Array.isArray(order?.lines) ? (order.lines as Row[]) : []);
      if (!added.length) {
        setProblem("Semua barang pada surat jalan ini sudah difaktur atau diretur.");
        return;
      }
      for (const row of added) {
        if (row.unitPrice) continue;
        const params = new URLSearchParams({ customerId: String(dn.customerId), itemId: row.itemId, uomId: row.uomId, qty: row.qty });
        const price = await api<{ data: { unitPrice?: string } }>(`/price-lists/resolve?${params}`).catch(() => undefined);
        row.unitPrice = trimDecimal(String(price?.data?.unitPrice ?? ""));
      }
      // Diskon dokumen dihitung ulang dari semua baris, bukan ditambahkan per surat jalan.
      const merged = [
        ...rowsRef.current.filter((r) => r.itemId && !added.some((a) => a.deliveryNoteLineId === r.deliveryNoteLineId)),
        ...added,
      ];
      rowsRef.current = merged;
      if (order) invoiceOrders.current.set(orderId, order);
      if (header.salesOrderId && !invoiceOrders.current.has(header.salesOrderId)) {
        const first = (await api<{ data: Row }>(`/sales-orders/${encodeURIComponent(header.salesOrderId)}`)).data;
        invoiceOrders.current.set(header.salesOrderId, first);
      }
      const discount = invoiceDocDiscount([...invoiceOrders.current.values()], merged);
      setHeader((h) => ({
        ...h,
        ...discount,
        branchId: String(dn.branchId ?? ""),
        customerId: String(dn.customerId ?? ""),
        salesOrderId: h.salesOrderId || orderId,
        salespersonId: h.salespersonId || String(order?.salespersonId ?? ""),
        paymentTermId: h.paymentTermId || String(order?.paymentTermId ?? ""),
        updateStock: "false",
      }));
      setRows(merged);
      setNotice(`Baris dari surat jalan ${String(dn.docNumber ?? "")} ditambahkan.`);
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal memuat surat jalan.");
    }
  }

  // Tombol "Buat faktur" di surat jalan membuka /sales/invoices/new?deliveryNoteId=…
  useEffect(() => {
    if (!ready || !creating || cfg.slug !== "sales-invoices") return;
    const deliveryId = new URLSearchParams(window.location.search).get("deliveryNoteId");
    if (deliveryId) void addFromDelivery(deliveryId);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [ready]);

  useEffect(() => {
    loadSalesOpts(user.branches, user.permissions, isSalesRole(user))
      .then(setOpts)
      .catch((e: unknown) => setProblem(e instanceof Error ? e.message : "Gagal memuat data master."));
  }, [user.branches, user.permissions]);

  useEffect(() => {
    if (!opts) return;
    if (creating) {
      if (!readyRef.current) {
        readyRef.current = true;
        const initial = { ...emptyHeader(cfg, opts, ctx), branchId: user.branches[0]?.id ?? "" };
        const params = new URLSearchParams(window.location.search);
        if (cfg.slug === "delivery-notes") {
          const order = opts.orders.find((entry) => entry.value === params.get("salesOrderId"));
          if (order) Object.assign(initial, { salesOrderId: order.value, branchId: order.branchId ?? initial.branchId, customerId: order.customerId ?? "" });
        }
        if (cfg.slug === "customer-receipts") {
          const invoice = opts.invoices.find((entry) => entry.value === params.get("invoiceId") && compareDecimal(entry.outstandingAmount ?? "0", "0") > 0);
          if (invoice) Object.assign(initial, { invoiceId: invoice.value, branchId: invoice.branchId ?? initial.branchId,
            customerId: invoice.customerId ?? "", amount: invoice.outstandingAmount ?? "" });
        }
        setHeader(initial);
        setRows(cfg.columns.length ? [{}] : []);
        setReady(true);
      }
      return;
    }
    let alive = true;
    api<{ data: Row }>(`${cfg.apiBase}/${encodeURIComponent(id!)}`)
      .then((res) => {
        if (!alive) return;
        const d = res.data;
        setDoc(d);
        const h: Dict = dropDerivedDiscounts(scalarFields(d), "docDiscountPercent", "docDiscountAmount");
        if (h.docDiscountPercent) h.docDiscountPercent = trimZeros(h.docDiscountPercent);
        if (cfg.slug === "customer-receipts") Object.assign(h, receiptFormFromDoc(d));
        if (cfg.slug === "sales-orders") {
          h.overrideCreditReason = h.creditOverrideReason ?? "";
          h.overrideDiscountReason = h.discountOverrideReason ?? "";
          h.overridePriceReason = h.priceOverrideReason ?? "";
        }
        setHeader(h);
        const docLines = Array.isArray(d.lines) ? (d.lines as Row[]) : [];
        setRows(docLines.map(rowFromDocLine));
        setEditing(false);
        setReady(true);
      })
      .catch((e: unknown) => {
        if (!alive) return;
        setProblem(e instanceof Error ? e.message : "Gagal memuat dokumen.");
        setReady(true);
      });
    return () => {
      alive = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [opts, cfg.apiBase, id, creating]);

  // Load document chain & history for existing documents.
  useEffect(() => {
    if (!id) return;
    const chainType = salesSlugToChainType(cfg.slug);
    if (chainType) {
      api<{ data: Row[] }>(`/document-chain/${encodeURIComponent(chainType)}/${encodeURIComponent(id)}`)
        .then((r) => setChain(Array.isArray(r.data) ? r.data : []))
        .catch(() => setChain([]));

    }
  }, [id, cfg.slug, doc?.version, doc?.status]);

  // Load credit exposure on Sales Orders.
  useEffect(() => {
    if (cfg.slug !== "sales-orders" || !header.customerId) {
      setExposure(undefined);
      return;
    }
    const params = new URLSearchParams();
    if (id) params.set("excludeOrderId", id);
    if (header.branchId) params.set("branchId", header.branchId);
    api<{ data: Row }>(`/customers/${encodeURIComponent(header.customerId)}/credit-exposure?${params.toString()}`)
      .then((r) => setExposure(r.data))
      .catch(() => setExposure(undefined));
  }, [cfg.slug, header.customerId, header.branchId, id]);

  // Load source SO lines for delivery notes.
  useEffect(() => {
    if (cfg.slug !== "delivery-notes" || !header.salesOrderId) {
      setOrderLines([]);
      return;
    }
    let live = true;
    api<{ data: Row }>(`/sales-orders/${encodeURIComponent(header.salesOrderId)}`)
      .then(({ data }) => {
        if (!live) return;
        const lines = Array.isArray(data.lines) ? data.lines as Row[] : [];
        const options = lines.map((line) => {
          const remaining = remainingQty(line, "qtyDeliveredBase", "qtyShortClosedBase");
          return {
            id: String(line.id ?? ""), itemId: String(line.itemId ?? ""), uomId: String(line.uomId ?? ""),
            conversionFactor: String(line.conversionFactor ?? ""),
            warehouseId: String(line.warehouseId ?? ""), remaining,
            label: `${String(line.itemName ?? "Barang")} (sisa ${formatQty(remaining)})`,
          };
        });
        setOrderLines(options);
        if (editing && appliedOrder.current !== header.salesOrderId) {
          appliedOrder.current = header.salesOrderId;
          setHeader((current) => ({
            ...current, branchId: String(data.branchId ?? ""), customerId: String(data.customerId ?? ""),
            shippingAddressId: String(data.shippingAddressId ?? ""),
          }));
          setRows(options.filter((line) => line.remaining !== "0").map((line) => pickOrderLine({}, line)));
        }
      })
      .catch(() => { if (live) setOrderLines([]); });
    return () => { live = false; };
  }, [cfg.slug, header.salesOrderId, editing]);

  useEffect(() => {
    if (cfg.slug !== "sales-returns" || !header.deliveryNoteId) {
      setDeliveryLines([]);
      return;
    }
    let live = true;
    api<{ data: Row }>(`/delivery-notes/${encodeURIComponent(header.deliveryNoteId)}`)
      .then(({ data }) => {
        if (!live) return;
        if (editing) setHeader((current) => ({
          ...current, branchId: String(data.branchId ?? ""), customerId: String(data.customerId ?? ""),
        }));
        const lines = Array.isArray(data.lines) ? data.lines as Row[] : [];
        setDeliveryLines(lines.flatMap((line) => {
          const remaining = remainingQty(line, "qtyReturnedBase");
          if (compareDecimal(remaining, "0") <= 0) return [];
          return [{
            id: String(line.id ?? ""), itemId: String(line.itemId ?? ""), uomId: String(line.uomId ?? ""),
            conversionFactor: String(line.conversionFactor ?? "1"),
            allocations: line.allocations as SalesCtx["deliveryLines"][number]["allocations"],
            remaining, label: `${String(line.itemName ?? "Barang")} (sisa ${formatQty(remaining)})`,
          }];
        }));
      })
      .catch(() => { if (live) setDeliveryLines([]); });
    return () => { live = false; };
  }, [cfg.slug, header.deliveryNoteId, editing]);

  async function reload(msg?: string) {
    if (!id) return;
    const res = await api<{ data: Row }>(`${cfg.apiBase}/${encodeURIComponent(id)}`);
    setDoc(res.data);
    setEditing(false);
    if (msg) setNotice(msg);
  }

  async function saveDraft(skipAdvanceConfirm = false) {
    if (!opts) return;
    if (!header.branchId) { setProblem("Cabang wajib diisi."); return; }
    if (cfg.slug === "quotations" && header.validUntil && header.validUntil < header.docDate) {
      setProblem("Tanggal berlaku sampai harus sama dengan atau setelah tanggal dokumen."); return;
    }
    if (!skipAdvanceConfirm && cfg.slug === "customer-receipts" && (header.kind || "receipt") !== "advance" && receiptAllocations(header, doc).length === 0) {
      setConfirmAdvance("save");
      return;
    }
    setProblem("");
    setNotice("");
    setSaving(true);
    try {
      const baseBody = cfg.buildBody ? cfg.buildBody(header, opts, doc) : { ...header };
      const body: Record<string, unknown> = { ...baseBody };
      if (cfg.columns.length && cfg.lineToApi) {
        body.lines = rows
          .filter((r) => Object.values(r).some((v) => String(v ?? "").trim() !== ""))
          .map((row, index) => {
            const line = cfg.lineToApi!(row, opts, header, ctx);
            if (["quotations", "sales-orders", "delivery-notes", "sales-invoices", "sales-returns", "stock-disposals"].includes(cfg.slug)) {
              const discPctErr = line.discountPercent !== undefined ? validateDiscountPercent(String(line.discountPercent ?? "")) : null;
              if (discPctErr) throw new Error(`Baris ${index + 1}: ${discPctErr}`);
              const lineGross = mulDecimal(String(line.qty ?? "0"), String(line.unitPrice ?? "0"), 2);
              const discAmtErr = line.discountAmount !== undefined && String(line.discountAmount ?? "").trim() !== ""
                ? validateDiscountAmount(String(line.discountAmount), lineGross) : null;
              if (discAmtErr) throw new Error(`Baris ${index + 1}: ${discAmtErr}`);
              const item = opts.itemById[String(line.itemId ?? "")];
              const unit = opts.uoms.find((candidate) => candidate.value === line.uomId);
              const qty = String(line.qty ?? "");
              if ((unit?.isIntegerOnly || item?.hasSerial) && hasFractionalQuantity(qty)) {
                throw new Error(`Baris ${index + 1}: satuan ${unit?.label ?? "barang berseri"} hanya menerima kuantitas bulat.`);
              }
              const source = ctx.orderLines.find((entry) => entry.id === row.salesOrderLineId)
                ?? ctx.deliveryLines.find((entry) => entry.id === row.deliveryNoteLineId);
              const base = opts.uoms.find((candidate) => candidate.value === item?.baseUomId);
              const factor = source?.itemId === item?.id && source?.uomId === unit?.value ? source?.conversionFactor : "";
              if (base?.isIntegerOnly && factor && hasFractionalQuantity(mulDecimal(qty, factor, 6))) {
                throw new Error(`Baris ${index + 1}: hasil konversi ke ${base.label} harus bulat.`);
              }
              if (cfg.slug === "sales-returns" && item?.hasBatch && !row.batchNo?.trim() && !row.deliveryNoteLineId) {
                throw new Error(`Baris ${index + 1}: isi nomor batch atau pilih baris surat jalan.`);
              }
              if (cfg.slug === "sales-returns" && item?.hasSerial && !row.serialNo?.trim() && !row.deliveryNoteLineId) {
                throw new Error(`Baris ${index + 1}: isi nomor seri.`);
              }
            }
            return line;
          });
      }
      if (header.docDiscountPercent !== undefined && String(header.docDiscountPercent).trim() !== "") {
        const docPctErr = validateDiscountPercent(header.docDiscountPercent);
        if (docPctErr) throw new Error(`Diskon dokumen (%): ${docPctErr}`);
      }
      if (cfg.slug === "sales-invoices" && header.updateStock !== "true") {
        const ids = [header.deliveryNoteId, ...rows.map((r) => r.deliveryNoteId)].filter(Boolean);
        body.deliveryNoteIds = [...new Set(ids)];
      }
      if (custom.payload) body.custom = custom.payload;
      if (!creating && doc?.version !== undefined) {
        body.version = Number(doc.version);
      }
      const res = creating
        ? await api<{ data: Row }>(cfg.apiBase, { method: "POST", body: JSON.stringify(body) })
        : await api<{ data: Row }>(`${cfg.apiBase}/${encodeURIComponent(id!)}`, {
            method: "PUT",
            body: JSON.stringify(body),
          });
      if (creating && res.data?.id) {
        router.replace(`/sales/${cfg.route}/${encodeURIComponent(String(res.data.id))}`);
      } else {
        setDoc(res.data);
        setEditing(false);
        custom.reload();
        setNotice("Draf tersimpan.");
      }
    } catch (e: unknown) {
      setProblem(e instanceof Error && e.message ? e.message : "Gagal menyimpan dokumen.");
    } finally {
      setSaving(false);
    }
  }

  async function transition(path: string, body: unknown, idempotent = false, msg = "Berhasil diperbarui.") {
    if (!id) return;
    setProblem("");
    setNotice("");
    setSaving(true);
    try {
      const headers: Record<string, string> = {};
      if (idempotent) {
        headers["Idempotency-Key"] = `${cfg.slug}-${id}-${path}-${Date.now()}`;
      }
      const res = await api<{ data: Row }>(`${cfg.apiBase}/${encodeURIComponent(id)}${path}`, {
        method: "POST",
        headers,
        body: JSON.stringify(body),
      });
      if (path === "/copy" || path === "/to-order") {
        const nextId = String(res.data?.id ?? "");
        if (nextId) {
          const targetRoute = path === "/to-order" ? "orders" : cfg.route;
          router.push(`/sales/${targetRoute}/${encodeURIComponent(nextId)}`);
          return;
        }
      }
      if (res.data) setDoc(res.data);
      setEditing(false);
      setNotice(msg ?? "");
      if (res.data?.priceWarning) toast(String(res.data.priceWarning), "warn");
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Aksi gagal.");
    } finally {
      setSaving(false);
    }
  }

  const pricingRequests = useRef(new Map<number, symbol>());
  async function resolveLinePrice(idx: number, row: Dict, context = header) {
    if (!["quotations", "sales-orders"].includes(cfg.slug) || !context.customerId || !row.itemId || row.manualPrice === "true") return;
    const request = Symbol();
    pricingRequests.current.set(idx, request);
    const params = new URLSearchParams({
      customerId: context.customerId,
      itemId: row.itemId,
      uomId: row.uomId || "",
      qty: row.qty || "1",
      date: context.docDate || today(),
    });
    try {
      const res = await api<{ data: { unitPrice?: string } }>(`/price-lists/resolve?${params.toString()}`);
      if (res.data?.unitPrice && pricingRequests.current.get(idx) === request) {
        setRows((prev) => prev.map((r, i) => (i === idx && r.itemId === row.itemId && r.uomId === row.uomId && r.qty === row.qty && r.manualPrice !== "true" ? { ...r, unitPrice: trimDecimal(String(res.data.unitPrice)) } : r)));
      }
    } catch {
      // No matching price list; leave user price unchanged.
    }
  }

  async function suggestFefo(idx: number, row: Dict) {
    if (!row.itemId || !row.warehouseId) {
      setProblem("Pilih barang dan gudang terlebih dahulu untuk melihat saran batch.");
      return;
    }
    const params = new URLSearchParams({
      itemId: row.itemId,
      warehouseId: row.warehouseId,
      qty: row.qty || "1",
      postingDate: header.postingDate || today(),
      customerId: header.customerId || "",
    });
    try {
      const res = await api<{ data: Row[] }>(`/delivery-notes/suggest-batches?${params.toString()}`);
      const first = Array.isArray(res.data) ? res.data[0] : undefined;
      if (first?.batchNo) {
        setRows((prev) =>
          prev.map((r, i) => (i === idx ? { ...r, batchNo: String(first.batchNo) } : r)),
        );
        setNotice(`Batch dengan kedaluwarsa terdekat dipilih: ${String(first.batchNo)}.`);
      } else {
        toast("Tidak ada batch tersedia yang memenuhi syarat sisa umur.", "warn");
      }
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal memuat saran batch.");
    }
  }

  if (!opts || !ready) {
    return (
      <>
        <PageHeader title={cfg.title} />
        <p className="notice" role="status">
          Memuat dokumen…
        </p>
      </>
    );
  }

  const status = String(doc?.status ?? "draft");
  const version = Number(doc?.version ?? 1);
  const docLines: Row[] = Array.isArray(doc?.lines) ? (doc.lines as Row[]).map(scalarFields) : [];
  const docNumber = String(doc?.docNumber || (creating ? `${cfg.title} baru` : doc?.status === "cancelled" ? cfg.title : `Draf ${cfg.title.toLocaleLowerCase("id")}`));
  const canCreate = has(user, [perms.create]);
  const linkedCreditNote = cfg.slug === "credit-notes" && Boolean(doc?.salesReturnId);
  const canPost = has(user, [perms.post]);
  const canCancel = has(user, [perms.cancel]);
  const extraActions = (doc && cfg.actions ? cfg.actions(doc, opts) : [])
    .filter((a) => !a.perm || has(user, [perms[a.perm]]))
    .filter((action) => {
      switch (action.key) {
        case "outcome": case "to-order": case "mark-received": return status === "posted";
        case "hold": return status === "posted" && !doc?.isShortClosed;
        case "short-close": return status === "posted" && !doc?.isShortClosed;
        case "reopen": return status === "posted" && doc?.isShortClosed === true;
        default: return true;
      }
    });

  function renderLineCell(c: SalesDocConfig["columns"][number], r: Dict, idx: number, opts: SalesOpts) {
      const val = r[c.key] ?? "";
      const update = (v: string) =>
        {
        if (c.key === "qty" || c.key === "uomId") void resolveLinePrice(idx, { ...r, [c.key]: v });
        setRows((prev) => prev.map((row, i) => {
          if (i !== idx) return row;
          const source = c.key === "salesOrderLineId" ? orderLines.find((l) => l.id === v) : undefined;
          if (source) return pickOrderLine(row, source);
          const returned = c.key === "deliveryNoteLineId" ? deliveryLines.find((line) => line.id === v) : undefined;
          if (returned) {
            const only = returned.allocations?.length === 1 ? returned.allocations[0] : undefined;
            return { ...row, deliveryNoteLineId: returned.id, itemId: returned.itemId, uomId: returned.uomId, qty: returned.remaining,
              batchNo: only?.batchNo ?? "", serialNo: only?.serialNo ?? "", mfgDate: "", expiryDate: "" };
          }

          // Persen diubah: nominal lama tidak lagi berlaku.
          return { ...row, [c.key]: v, ...(c.key === "unitPrice" ? { manualPrice: "true" } : {}), ...(c.key === "discountPercent" && v !== (row.discountPercent ?? "") ? { discountAmount: "" } : {}) };
        }));
        };
      if (!editing && c.kind === "item") return <td className="document-line-item" key={c.key}>{String(docLines[idx]?.itemName ?? opts.itemById[val]?.name ?? "—")}</td>;
      if (!editing && c.kind === "uom") return <td key={c.key}>{opts.uoms.find((option) => option.value === val)?.label ?? "—"}</td>;
      if (!editing && c.kind === "select") return <td key={c.key}>{c.options?.(opts, header, ctx).find((option) => option.value === val)?.label.replace(/\s*\(sisa [^)]*\)|\s*· sisa .*$/i, "") ?? "—"}</td>;
      if (c.kind === "item") {
        return (
          <td key={c.key}>
            <Select
              aria-label={c.label}
              value={val}
              onChange={(e) => {
                const itemId = e.target.value;
                const item = opts.itemById[itemId];
                const picked = { ...pickItem(r, itemId, item?.baseUomId ?? ""), manualPrice: "", unitPrice: "" };
                setRows((prev) => prev.map((row, i) => (i === idx ? picked : row)));
                if (itemId && (cfg.slug === "quotations" || cfg.slug === "sales-orders")) {
                  void resolveLinePrice(idx, picked);
                }
              }}
            >
              <option value="">Pilih barang</option>
              {opts.items.map((it) => (
                <option key={it.id} value={it.id}>
                  {it.code} — {it.name}
                </option>
              ))}
            </Select>
          </td>
        );
      }
      if (c.kind === "uom") {
        return <td key={c.key}>
          <Select aria-label={c.label} value={val} onChange={(e) => update(e.target.value)}>
            <option value="">Satuan</option>
            {opts.uoms.filter((u) => !!r.itemId && (u.value === val
              || u.value === opts.itemById[r.itemId]?.baseUomId || unitsByItem[r.itemId]?.includes(u.value))).map((u) => (
              <option key={u.value} value={u.value}>
                {u.label}
              </option>
            ))}
          </Select>
        </td>;
      }
      if (c.kind === "select") {
        const optList = c.options ? c.options(opts, header, ctx) : [];
        return <td key={c.key}>
          <Select aria-label={c.label} value={val} onChange={(e) => update(e.target.value)}>
            <option value="">Pilih</option>
            {optList.map((op) => (
              <option key={op.value} value={op.value}>
                {op.label}
              </option>
            ))}
          </Select>
        </td>;
      }
      if (c.kind === "qty" || c.kind === "price") {
        const isDiscPct = c.key === "discountPercent";
        const isDiscAmt = c.key === "discountAmount";
        const lineGross = isDiscAmt ? clampNonNegative(mulDecimal(r.qty || "0", r.unitPrice || "0", 2), 2) : undefined;
        const fieldError = isDiscPct ? validateDiscountPercent(val)
          : isDiscAmt && val.trim() !== "" ? validateDiscountAmount(val, lineGross ?? "0")
          : null;
        return (
          <td key={c.key} className="numeric">
            {!editing ? (c.kind === "price" ? formatUnitPrice : formatQty)(val) || "—" : <DecimalInput
              value={val}
              qty={c.kind === "qty"}
              trim={c.kind === "qty"}
              label={c.label}
              max={isDiscPct ? "100" : isDiscAmt ? lineGross : undefined}
              maxMessage={isDiscPct ? "Diskon persen maksimal 100%." : isDiscAmt ? "Diskon tidak boleh melebihi nilai baris." : undefined}
              error={fieldError}
              onChange={update}
            />}
          </td>
        );
      }
      return (
        <td key={c.key}>
          {!editing ? c.kind === "date" ? showDate(val) : val || "—"
            : c.kind === "date"
              ? <DateInput aria-label={c.label} value={val} onChange={(e) => update(e.target.value)} />
              : <input aria-label={c.label} value={val} onChange={(e) => update(e.target.value)} />}
        </td>
      );
  }

  const lineColumns = editing ? cfg.columns : cfg.columns.filter(({ key }) => key !== "salesOrderLineId" && key !== "deliveryNoteLineId");
  const customerOptions = opts.customers.filter((entry) => entry.value === header.customerId || !header.branchId || !entry.branchId || entry.branchId === header.branchId);
  const submitDraft = status === "draft" && canCreate && ["quotations", "sales-orders"].includes(cfg.slug);
  const sourceId = encodeURIComponent(id ?? "");
  const nextStep = status !== "posted" || !doc ? undefined
    : cfg.slug === "sales-orders" && doc.isHeld !== true && !["penuh", "ditutup"].includes(String(doc.deliveryStatus)) && has(user, salesDocPerms["delivery-notes"].create)
      ? { href: `/sales/deliveries/new?salesOrderId=${sourceId}`, label: "Buat surat jalan" }
    : cfg.slug === "delivery-notes" && docLines.some((line) => compareDecimal(remainingQty(line, "qtyInvoicedBase", "qtyReturnedBase"), "0") > 0) && has(user, salesDocPerms["sales-invoices"].create)
      ? { href: `/sales/invoices/new?deliveryNoteId=${sourceId}`, label: "Buat faktur" }
    : cfg.slug === "sales-invoices" && compareDecimal(String(doc.outstandingAmount ?? "0"), "0") > 0 && has(user, salesDocPerms["customer-receipts"].create)
      ? { href: `/sales/receipts/new?invoiceId=${sourceId}`, label: "Terima pembayaran" } : undefined;

  return (
    <>
      <DetailLayout list={{ label: cfg.title, href: cfg.listPath }} title={docNumber}
        status={creating || editing ? <span className="badge warn">Belum disimpan</span> : doc && <Status tone={["posted", "approved"].includes(status) ? "good" : status === "cancelled" ? "bad" : status === "pending_approval" ? "warn" : undefined}>{salesStatusLabels[status] ?? status}</Status>}
        identity={doc && id && entity ? { entity, id, branchId: String(doc.branchId ?? ""), updatedAt: String(doc.updatedAt ?? ""), createdAt: String(doc.createdAt ?? ""), postedAt: String(doc.postedAt ?? "") } : undefined}
        editing={editing || creating} reload={id ? () => void reload().catch((error: Error) => setProblem(error.message)) : undefined}
        createHref={canCreate ? `${cfg.listPath}/new` : undefined} {...neighbors}
        reports={!editing && doc?.docDate && doc.branchId && has(user, ["financial_reports:view", "sales_orders:view"])
          ? <Link href={`/sales/reports?${new URLSearchParams({ from: String(doc.docDate), to: String(doc.docDate), branchId: String(doc.branchId) })}`}>Laporan penjualan</Link> : undefined}
        print={id && cfg.print ? <a className="button" href={`/api${cfg.print.replace(":id", encodeURIComponent(id))}`} target="_blank" rel="noreferrer"><Printer /> Cetak</a> : undefined}
        related={chain.length > 0 && (
          <div className="doc-chain" aria-label="Dokumen terkait">
            <strong>Terkait:</strong>{" "}
            {chain.map((c, idx) => {
              const href = salesChainTypeToHref(String(c.type ?? ""), String(c.id ?? ""));
              const label = `${String(c.relation || "terkait")}: ${String(c.number || "Draf")}`;
              return (
                <span key={`${String(c.type)}-${String(c.id)}-${idx}`} style={{ marginRight: 12 }}>
                  {href ? <Link href={href}>{label}</Link> : label}
                </span>
              );
            })}
          </div>
        )}
        actions={!creating && !editing ? [
          ...[id && cfg.proforma && <a key="proforma" href={`/api/sales-orders/${encodeURIComponent(id)}/proforma`} target="_blank" rel="noreferrer">Proforma</a>],
          ...extraActions.filter((action) => action.key === "copy").map((action) => <button key="copy" type="button" disabled={saving}
            onClick={() => void transition(action.path, action.body ? action.body(doc!, {}, version) : { version }, action.idempotent)}>Duplikat</button>),
          ...[
            !creating && !editing && status === "draft" && canCreate && !linkedCreditNote && (
            <button key="edit" type="button" className="button" onClick={() => {
              appliedOrder.current = header.salesOrderId ?? "";
              setEditing(true);
            }}>Ubah</button>
          ),
            !submitDraft && status === "draft" && canCreate && <button key="submit" type="button" className="button" disabled={saving}
              onClick={() => void transition("/submit", { version }, false, "Dokumen diajukan.")}>Ajukan</button>,
            !creating && !editing && (status === "posted" || (cfg.slug === "sales-orders" && ["draft", "pending_approval", "approved"].includes(status))) && canCancel && (
            <button key="cancel" type="button" className="button" disabled={saving} onClick={() => setReasonAction("cancel")}>
              Batalkan
            </button>
          ),
            !creating && !editing && id && cfg.slug === "sales-returns" && status === "posted" && has(user, ["sales:create", "invoices_payments:create"]) && (
            <button key="create-credit-note" type="button" className="button" disabled={saving} onClick={async () => {
              setSaving(true);
              setProblem("");
              try {
                const { data } = await api<{ data: Row }>(`/sales-returns/${encodeURIComponent(id)}/create-credit-note`, { method: "POST" });
                router.push(`/sales/credit-notes/${encodeURIComponent(String(data.id))}`);
              } catch (error) {
                setProblem((error as Error).message);
              } finally {
                setSaving(false);
              }
            }}>Buat nota kredit</button>
          ),
            !creating && cfg.slug === "sales-orders" && status === "posted" && canPost && (
            <Fragment key="order-lines">
              <button type="button" className="button" onClick={() => setReviseOpen(true)}>
                Revisi baris
              </button>
              <button type="button" className="button" onClick={() => setReleaseOpen(true)}>
                Lepas reservasi
              </button>
            </Fragment>
          ),
            !creating && !editing &&
            extraActions.filter((a) => a.key !== "copy").map((a) => (
              <button
                key={a.key}
                type="button"
                className="button"
                disabled={saving}
                onClick={() => {
                  if (a.needsReason || a.extraFields) setActiveAction(a);
                  else void transition(a.path, a.body ? a.body(doc!, {}, version) : { version }, a.idempotent);
                }}
              >
                {a.label}
              </button>
            )),
          ],
        ].flat() : undefined}
        primary={(creating || (editing && status === "draft")) && canCreate && (
            <button type="button" className="button primary" disabled={saving} onClick={() => void saveDraft()}>
              {saving ? "Menyimpan…" : "Simpan"}
            </button>
          ) || (!editing && nextStep && <Link className="button primary" href={nextStep.href}>{nextStep.label}</Link>)
          || (!editing && submitDraft && <button type="button" className="button primary" disabled={saving}
            onClick={() => void transition("/submit", { version }, false, "Dokumen diajukan.")}>Ajukan</button>)
          || (!creating && !editing && !doc?.isHeld && (status === "draft" || status === "approved") && canPost && (
            <button
              type="button"
              className="button primary"
              disabled={saving}
              onClick={() => {
                const unallocatedReceipt = cfg.slug === "customer-receipts" && doc?.kind !== "advance" &&
                  ((doc?.allocations as Row[] | undefined) ?? []).filter((a) => a.status === "aktif" && Boolean(a.invoiceId)).length === 0;
                if (unallocatedReceipt) { setConfirmAdvance("post"); return; }
                setConfirmPost(true);
              }}
            >
              Posting
            </button>
          ))}>
      <div className="document-content">
        {problem && (
          <div className="form-message" role="alert">
            <CircleAlert size={16} />
            <p>{problem}</p>
          </div>
        )}
        <Toast message={notice} onShown={clearNotice} />


        {cfg.slug === "sales-orders" && exposure && (
          <div className={`notice ${exposure.blocked ? "form-message" : ""}`} style={{ marginBottom: 16 }}>
            <strong>Eksposur kredit:</strong> {formatDecimal(String(exposure.totalExposure ?? "0.00"))} / limit{" "}
            {formatDecimal(String(exposure.creditLimit ?? "0.00"))} · piutang{" "}
            {formatDecimal(String(exposure.arOutstanding ?? "0.00"))} · terkirim belum faktur{" "}
            {formatDecimal(String(exposure.deliveredNotInvoiced ?? "0.00"))} · uang muka{" "}
            {formatDecimal(String(exposure.unallocatedAdvances ?? "0.00"))}
            {exposure.blocked ? " — DITAHAN (butuh override beralasan)" : ""}
          </div>
        )}

        {!editing && doc && cfg.slug === "sales-orders" && <dl className="detail-grid">
          <div><dt>Pengiriman</dt><dd>{statusColumn("deliveryStatus", "", { belum: "Belum", sebagian: "Sebagian", penuh: "Penuh", ditutup: "Ditutup" }, ["penuh"], [], ["sebagian"]).render?.({ ...doc, id: id ?? "" })}</dd></div>
          <div><dt>Penagihan</dt><dd>{statusColumn("invoiceStatus", "", { belum: "Belum", sebagian: "Sebagian", penuh: "Penuh", ditutup: "Ditutup" }, ["penuh"], [], ["sebagian"]).render?.({ ...doc, id: id ?? "" })}</dd></div>
        </dl>}
        {!editing && doc && cfg.slug === "sales-invoices" && status !== "draft" && <dl className="detail-grid">
          <div><dt>Pembayaran</dt><dd>{statusColumn("paymentStatus", "", { belum: "Belum", sebagian: "Sebagian", lunas: "Lunas" }, ["lunas"], [], ["sebagian"]).render?.({ ...doc, id: id ?? "" })}</dd></div>
          <div><dt>Sisa piutang</dt><dd>{doc.outstandingAmount == null ? "—" : formatDecimal(String(doc.outstandingAmount))}</dd></div>
        </dl>}
        {editing && cfg.header(opts, ctx).some((field) => field.name === "customerId") && customerOptions.length === 0
          && <p className="muted">Belum ada pelanggan yang dapat dipilih untuk cabang ini.</p>}
        <DocTabs
          readOnly={!editing}
          fields={cfg.header({
            ...opts,
            warehouses: opts.warehouses.filter((warehouse) => warehouse.branchId === header.branchId),
            customers: customerOptions,
            orders: scopedReferences(opts.orders, header, header.salesOrderId),
            deliveries: scopedReferences(opts.deliveries, header, header.deliveryNoteId),
            invoices: scopedReferences(opts.invoices, header, header.salesInvoiceId || header.invoiceId)
              .filter((invoice) => !editing || cfg.slug !== "customer-receipts" || invoice.value === header.invoiceId || compareDecimal(invoice.outstandingAmount ?? "0", "0") > 0)
              .map((invoice) => editing ? invoice : { ...invoice, label: invoice.label.replace(/\s*\(sisa [^)]*\)/i, "") }),
          }, ctx).map((field) => editing ? field : { ...field, label: field.label.replace(/\s*\((opsional|kosong = seluruhnya|default karantina)\)/gi, "") })}
          values={header}
          onChange={editing ? (next) => {
            if (next.branchId !== header.branchId) {
              next = { ...next, warehouseId: "" };
              setRows((current) => current.map((line) => ({ ...line, warehouseId: "" })));
            }
            if (next.salesOrderId !== header.salesOrderId && cfg.slug === "delivery-notes") {
              appliedOrder.current = "";
              setOrderLines([]);
              setRows([]);
            }
            if (next.deliveryNoteId !== header.deliveryNoteId && cfg.slug === "sales-returns") {
              setDeliveryLines([]);
              setRows([]);
            }
            if (next.docDiscountPercent !== header.docDiscountPercent) next = { ...next, docDiscountAmount: "" };
            else if (next.docDiscountAmount !== header.docDiscountAmount) next = { ...next, docDiscountPercent: "" };
            setHeader(next);
            if (next.customerId !== header.customerId || next.docDate !== header.docDate) {
              rows.forEach((line, index) => void resolveLinePrice(index, line, next));
            }
          } : () => undefined}
          decimal={(value, set, label) => <DecimalInput value={value} onChange={set} label={label} />}
        >
        <CustomFields state={custom} disabled={!editing} />
        {cfg.slug === "sales-invoices" && editing && (
          <div className="form-fields" style={{ marginTop: 20, maxWidth: 420 }}>
            <label className="form-field">
              <span>Buat faktur dari surat jalan</span>
              <Select value="" aria-label="Buat faktur dari surat jalan" onChange={(e) => { if (e.target.value) void addFromDelivery(e.target.value); }}>
                <option value="">{invoiceDeliveries?.key !== deliveryScope ? "Memeriksa sisa surat jalan…"
                  : invoiceDeliveries.rows.length ? "Pilih surat jalan" : "Tidak ada surat jalan dengan sisa"}</option>
                {(invoiceDeliveries?.key === deliveryScope ? invoiceDeliveries.rows : []).map((d) => (
                    <option key={String(d.id)} value={String(d.id)}>
                      {[d.docNumber || "Draf", d.customerName, d.docDate && showDate(String(d.docDate))].filter(Boolean).join(" — ")}
                    </option>
                  ))}
              </Select>
              {invoiceDeliveries?.key === deliveryScope && invoiceDeliveries.failures && <span className="muted">Sebagian surat jalan gagal dimuat.</span>}
            </label>
          </div>
        )}
        {cfg.columns.length > 0 && (
          <section style={{ marginTop: 20 }}>
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 8 }}>
              <h2 style={{ fontSize: 14, margin: 0 }}>Baris dokumen</h2>
              {editing && lineActions.toolbar}
            </div>
            <LineTableRegion label="Baris penjualan">
              <table aria-label="Baris penjualan" className={`data-table document-line-table${editing ? " edit-lines" : ""}`}>
                <thead>
                  <tr>
                    {editing && lineActions.header}<th className="line-index">#</th>
                    {lineColumns.map((c) => (
                      <th key={c.key} className={`line-${c.key === "discountPercent" ? "discount" : c.kind}`}>
                        {c.label}
                      </th>
                    ))}
                    {cfg.hasLineAllocations && editing && <th className="line-suggestion">Batch</th>}
                    {editing && <th className="line-actions" scope="col"><span className="sr-only">Aksi</span></th>}
                  </tr>
                </thead>
                <tbody>
                  {rows.map((r, idx) => (
                    <tr key={idx}>
                      {editing && lineActions.checkbox(idx)}<td>{idx + 1}</td>
                      {lineColumns.map((column) => renderLineCell(column, r, idx, opts))}
                      {cfg.hasLineAllocations && editing && (
                        <td>
                          <button type="button" className="button" onClick={() => void suggestFefo(idx, r)}>
                            Saran batch
                          </button>
                        </td>
                      )}
                      {editing && (
                        <td>
                          {lineActions.editButton(idx)}
                          <button
                            type="button"
                            className="button icon-button"
                            aria-label="Hapus baris"
                            onClick={() => { lineActions.clear(); setRows((prev) => prev.filter((_, i) => i !== idx)); }}
                          >
                            <Trash2 size={14} />
                          </button>
                        </td>
                      )}
                    </tr>
                  ))}
                </tbody>
              </table>
            </LineTableRegion>
            <LineSummary quantities={cfg.columns.some((column) => column.key === "qty") ? rows.map((row) => row.qty ?? "0") : undefined}
              amounts={editing && cfg.columns.some((column) => column.key === "unitPrice") ? rows.map((row) => row.discountAmount
                ? clampNonNegative(subDecimal(calculateLineAmounts({ qty: row.qty ?? "0", price: row.unitPrice ?? "0" }).gross, row.discountAmount), 2)
                : calculateLineAmounts({ qty: row.qty ?? "0", price: row.unitPrice ?? "0", discountPercent: row.discountPercent }).net) : undefined} />
            {editing && lineActions.dialogs((index) => cfg.columns.map((column) => ({
              label: column.label, input: renderLineCell(column, rows[index], index, opts),
            })))}
          </section>
        )}

        </DocTabs>

        {doc && (
          <section style={{ marginTop: 20, display: "flex", justifyContent: "flex-end" }}>
            <div style={{ width: 320, fontSize: 13 }}>
              {doc.subtotal !== undefined && (
                <div style={{ display: "flex", justifyContent: "space-between", padding: "4px 0" }}>
                  <span>Subtotal</span>
                  <span className="numeric">{formatDecimal(String(doc.subtotal))}</span>
                </div>
              )}
              {doc.discountTotal !== undefined && !isZeroDecimal(String(doc.discountTotal)) && (
                <div style={{ display: "flex", justifyContent: "space-between", padding: "4px 0" }}>
                  <span>Diskon</span>
                  <span className="numeric">{formatDecimal(String(doc.discountTotal))}</span>
                </div>
              )}
              {doc.taxTotal !== undefined && (
                <div style={{ display: "flex", justifyContent: "space-between", padding: "4px 0" }}>
                  <span>PPN</span>
                  <span className="numeric">{formatDecimal(String(doc.taxTotal))}</span>
                </div>
              )}
              {doc.grandTotal !== undefined && (
                <div style={{ display: "flex", justifyContent: "space-between", padding: "6px 0", borderTop: "1px solid var(--border)", fontWeight: 600 }}>
                  <span>Total</span>
                  <span className="numeric">{formatDecimal(String(doc.grandTotal))}</span>
                </div>
              )}
              {canCost && doc.cogsTotal !== undefined && (
                <div style={{ display: "flex", justifyContent: "space-between", padding: "4px 0" }}>
                  <span>HPP</span>
                  <span className="numeric">{formatDecimal(String(doc.cogsTotal))}</span>
                </div>
              )}
              {canCost && doc.margin !== undefined && (
                <div style={{ display: "flex", justifyContent: "space-between", padding: "4px 0" }}>
                  <span>Margin</span>
                  <span className="numeric">{formatDecimal(String(doc.margin))}</span>
                </div>
              )}
            </div>
          </section>
        )}

        {doc && cfg.slug === "customer-receipts" && (
          <ReceiptAllocationsPanel doc={doc} opts={opts} onDone={(msg) => void reload(msg)} />
        )}

        {doc && cfg.slug === "credit-notes" && (
          <CreditNoteAllocationsPanel doc={doc} opts={opts} onDone={(msg) => void reload(msg)} />
        )}


      </div>
      </DetailLayout>

      {confirmPost && (
        <DocumentForm
          title={`Posting ${cfg.title.toLocaleLowerCase("id")}?`}
          description={cfg.slug === "sales-orders"
            ? "Pesanan akan diposting dan mereservasi stok barang. Lanjutkan?"
            : cfg.slug === "delivery-notes"
              ? "Surat jalan akan memotong stok gudang dan mencatat jurnal HPP. Lanjutkan?"
              : cfg.slug === "sales-invoices"
                ? "Faktur akan mencatat piutang, penjualan, dan pajak ke buku besar. Lanjutkan?"
                : "Dokumen akan diposting ke buku besar dan tidak dapat diubah langsung. Lanjutkan?"}
          submitLabel="Posting"
          fields={[]}
          onClose={() => setConfirmPost(false)}
          onSave={async () => {
            setConfirmPost(false);
            await transition("/post", { version }, true, "Dokumen diposting.");
          }}
        />
      )}

      {confirmAdvance && (
        <DocumentForm
          title={confirmAdvance === "post" ? "Posting tanpa alokasi faktur?" : "Simpan tanpa alokasi faktur?"}
          description="Penerimaan ini berjenis Pembayaran faktur, tetapi belum ada faktur yang dialokasikan. Sistem akan mencatatnya sebagai uang muka pelanggan sampai dialokasikan. Lanjutkan?"
          submitLabel={confirmAdvance === "post" ? "Posting sebagai uang muka" : "Lanjut sebagai uang muka"}
          fields={[]}
          onClose={() => setConfirmAdvance(undefined)}
          onSave={async () => {
            const mode = confirmAdvance;
            setConfirmAdvance(undefined);
            if (mode === "save") await saveDraft(true);
            else await transition("/post", { version }, true, "Dokumen diposting.");
          }}
        />
      )}

      {reasonAction === "cancel" && doc && (
        <DocumentForm
          title="Batalkan dokumen"
          description="Pembatalan membuat entri pembalik. Alasan wajib diisi."
          submitLabel="Batalkan"
          fields={[reasonField(true)]}
          onClose={() => setReasonAction(undefined)}
          onSave={async (values) => {
            await transition("/cancel", { version, reason: String(values.reason ?? "") }, true, "Dokumen dibatalkan.");
            setReasonAction(undefined);
          }}
        />
      )}

      {activeAction && doc && (
        <DocumentForm
          title={activeAction.label}
          submitLabel="Konfirmasi"
          fields={activeAction.extraFields ?? [reasonField(!!activeAction.needsReason)]}
          onClose={() => setActiveAction(undefined)}
          onSave={async (values) => {
            const strValues: Dict = {};
            for (const [k, v] of Object.entries(values)) strValues[k] = String(v ?? "");
            await transition(
              activeAction.path,
              activeAction.body ? activeAction.body(doc, strValues, version) : { version, reason: strValues.reason ?? "" },
              activeAction.idempotent,
              `${activeAction.label} berhasil.`,
            );
            setActiveAction(undefined);
          }}
        />
      )}

      {reviseOpen && doc && (
        <DocumentForm
          title="Revisi baris pesanan penjualan"
          description="Jumlah tidak boleh di bawah terkirim atau tertagih. Persetujuan dan reservasi akan disesuaikan."
          submitLabel="Simpan revisi"
          fields={[
            {
              name: "lineId",
              label: "Baris pesanan",
              kind: "select",
              required: true,
              value: String(docLines[0]?.id ?? ""),
              options: docLines.map((l, i) => ({
                value: String(l.id),
                label: `${i + 1}. ${String(l.itemName ?? "Barang")} (${formatQty(String(l.qty ?? "0"))})`,
              })),
            },
            { name: "qty", label: "Jumlah baru", kind: "decimal", required: true, value: String(docLines[0]?.qty ?? "") },
            { name: "unitPrice", label: "Harga baru", kind: "decimal", required: true, value: String(docLines[0]?.unitPrice ?? "") },
            reasonField(true),
          ]}
          onClose={() => setReviseOpen(false)}
          onSave={async (values) => {
            const targetId = String(values.lineId ?? "");
            const lines = docLines.map((l) => ({
              id: String(l.id),
              itemId: String(l.itemId),
              warehouseId: String(l.warehouseId ?? ""),
              uomId: String(l.uomId),
              qty: String(l.id) === targetId ? String(values.qty) : String(l.qty),
              unitPrice: String(l.id) === targetId ? String(values.unitPrice) : String(l.unitPrice),
              discountPercent: String(l.discountPercent ?? "0"),
              discountAmount: isZeroDecimal(String(l.discountPercent ?? "0")) ? String(l.discountAmount ?? "") : "",
              taxCodeId: String(l.taxCodeId ?? ""),
            }));
            const res = await api<{ data: Row }>(`/sales-orders/${encodeURIComponent(id!)}/revise-lines`, {
              method: "POST",
              body: JSON.stringify({ version, reason: String(values.reason ?? ""), lines }),
            });
            setDoc(res.data);
            setReviseOpen(false);
            setNotice("Revisi baris pesanan tersimpan.");
          }}
        />
      )}

      {releaseOpen && doc && (
        <DocumentForm
          title="Lepas reservasi stok"
          description="Melepas reservasi aktif pada baris pesanan."
          submitLabel="Lepas reservasi"
          fields={[
            {
              name: "lineId",
              label: "Baris pesanan",
              kind: "select",
              required: true,
              value: String(docLines[0]?.id ?? ""),
              options: docLines.map((l, i) => ({
                value: String(l.id),
                label: `${i + 1}. ${String(l.itemName ?? "Barang")} (reservasi ${formatQty(String(l.reservedQty ?? "0"))})`,
              })),
            },
            { name: "qty", label: "Jumlah dilepas", kind: "decimal", required: true },
            reasonField(true),
          ]}
          onClose={() => setReleaseOpen(false)}
          onSave={async (values) => {
            const res = await api<{ data: Row }>(`/sales-orders/${encodeURIComponent(id!)}/release-reservations`, {
              method: "POST",
              body: JSON.stringify({
                version,
                lineId: String(values.lineId ?? ""),
                qty: String(values.qty ?? "0"),
                reason: String(values.reason ?? ""),
              }),
            });
            setDoc(res.data);
            setReleaseOpen(false);
            setNotice("Reservasi dilepas.");
          }}
        />
      )}
    </>
  );
}

function ReceiptAllocationsPanel({ doc, opts, onDone }: { doc: Row; opts: SalesOpts; onDone: (msg: string) => void }) {
  const [err, setErr] = useState("");
  const [invoiceId, setInvoiceId] = useState("");
  const [amount, setAmount] = useState("");
  const [releaseId, setReleaseId] = useState<string>();
  const allocs = Array.isArray(doc.allocations) ? (doc.allocations as Row[]) : [];
  const canAllocate = doc.status === "posted" && !isZeroDecimal(String(doc.unallocatedAmount ?? "0.00"));

  return (
    <section style={{ marginTop: 20 }}>
      <h2 style={{ fontSize: 14, marginBottom: 8 }}>Alokasi pembayaran pelanggan</h2>
      {err && (
        <div className="form-message" role="alert">
          <p>{err}</p>
        </div>
      )}
      {canAllocate && (
        <div className="form-fields" style={{ marginBottom: 12 }}>
          <label className="form-field">
            <span>Alokasikan ke faktur</span>
            <Select value={invoiceId} onChange={(e) => setInvoiceId(e.target.value)}>
              <option value="">Pilih faktur</option>
              {opts.invoices.map((i) => (
                <option key={i.value} value={i.value}>
                  {i.label}
                </option>
              ))}
            </Select>
          </label>
          <label className="form-field">
            <span>Jumlah alokasi</span>
            <DecimalInput value={amount} label="Jumlah alokasi" onChange={setAmount} />
          </label>
          <div className="form-field">
            <span>&nbsp;</span>
            <button
              type="button"
              className="button primary"
              onClick={() =>
                void (async () => {
                  if (!invoiceId || !amount) {
                    setErr("Pilih faktur dan isi jumlah alokasi.");
                    return;
                  }
                  setErr("");
                  try {
                    await api(`/customer-receipts/${encodeURIComponent(String(doc.id))}/allocate`, {
                      method: "POST",
                      body: JSON.stringify({
                        version: Number(doc.version ?? 1),
                        allocations: [{ invoiceId, amount }],
                      }),
                    });
                    setInvoiceId("");
                    setAmount("");
                    onDone("Alokasi tersimpan.");
                  } catch (e: unknown) {
                    setErr(e instanceof ApiError ? e.message : "Gagal mengalokasikan pembayaran.");
                  }
                })()
              }
            >
              Alokasikan
            </button>
          </div>
        </div>
      )}
      {allocs.length > 0 && (
        <DataTable<Row & { id: string }>
          title="Alokasi pembayaran pelanggan"
          rows={allocs.map((a) => ({ ...a, id: String(a.id) }))}
          columns={[
            { key: "invoiceNumber", label: "Faktur", render: (a) => String(a.invoiceNumber || (a.invoiceId ? "Draf" : "Uang muka")) },
            { key: "amount", label: "Jumlah", numeric: true, render: (a) => formatDecimal(String(a.amount ?? "0")) },
            {
              key: "status",
              label: "Status",
              render: (a) => (
                <Status tone={a.status === "aktif" ? "good" : undefined}>
                  {a.status === "aktif" ? "Aktif" : "Dilepas"}
                </Status>
              ),
            },
            {
              key: "id",
              label: "Aksi",
              render: (a) =>
                a.status === "aktif" ? (
                  <button type="button" className="button" onClick={() => setReleaseId(String(a.id))}>
                    Lepas alokasi
                  </button>
                ) : null,
            },
          ]}
        />
      )}
      {releaseId && (
        <DocumentForm
          title="Lepas alokasi pembayaran"
          description="Sisa piutang faktur akan kembali dan nilai dicatat sebagai uang muka pelanggan."
          submitLabel="Lepas alokasi"
          fields={[reasonField(true)]}
          onClose={() => setReleaseId(undefined)}
          onSave={async (values) => {
            await api(`/customer-receipt-allocations/${encodeURIComponent(releaseId)}/release`, {
              method: "POST",
              body: JSON.stringify({ reason: String(values.reason ?? "") }),
            });
            setReleaseId(undefined);
            onDone("Alokasi dilepas.");
          }}
        />
      )}
    </section>
  );
}

function CreditNoteAllocationsPanel({ doc, opts, onDone }: { doc: Row; opts: SalesOpts; onDone: (msg: string) => void }) {
  const [allocateOpen, setAllocateOpen] = useState(false);
  const [refundOpen, setRefundOpen] = useState(false);
  if (doc.status !== "posted" || doc.direction !== "credit") return null;
  return (
    <section style={{ marginTop: 16, display: "flex", gap: 8 }}>
      <button type="button" className="button" onClick={() => setAllocateOpen(true)}>
        Alokasikan ke faktur
      </button>
      <button type="button" className="button" onClick={() => setRefundOpen(true)}>
        Kembalikan dana nota kredit
      </button>
      {allocateOpen && (
        <DocumentForm
          title="Alokasikan nota kredit"
          submitLabel="Alokasikan"
          fields={[
            { name: "invoiceId", label: "Faktur", kind: "select", required: true, options: opts.invoices },
            { name: "amount", label: "Jumlah", kind: "decimal", required: true },
          ]}
          onClose={() => setAllocateOpen(false)}
          onSave={async (values) => {
            await api(`/credit-notes/${encodeURIComponent(String(doc.id))}/allocate`, {
              method: "POST",
              body: JSON.stringify({
                version: Number(doc.version ?? 1),
                allocations: [{ invoiceId: String(values.invoiceId), amount: String(values.amount) }],
              }),
            });
            setAllocateOpen(false);
            onDone("Nota kredit dialokasikan.");
          }}
        />
      )}
      {refundOpen && (
        <DocumentForm
          title="Kembalikan dana nota kredit"
          submitLabel="Kembalikan dana"
          fields={[
            { name: "bankAccountId", label: "Rekening kas/bank", kind: "select", required: true, options: opts.banks },
            { name: "postingDate", label: "Tanggal posting", kind: "date", required: true, value: today() },
            { name: "amount", label: "Jumlah refund", kind: "decimal", required: true },
            reasonField(true),
          ]}
          onClose={() => setRefundOpen(false)}
          onSave={async (values) => {
            await api(`/credit-notes/${encodeURIComponent(String(doc.id))}/refund`, {
              method: "POST",
              body: JSON.stringify({
                version: Number(doc.version ?? 1),
                bankAccountId: String(values.bankAccountId),
                postingDate: String(values.postingDate),
                amount: String(values.amount),
                reason: String(values.reason ?? ""),
              }),
            });
            setRefundOpen(false);
            onDone("Kembalikan dana nota kredit tersimpan.");
          }}
        />
      )}
    </section>
  );
}
