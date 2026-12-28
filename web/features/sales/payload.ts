// Pemetaan murni layar penjualan. Tanpa impor agar dapat diuji langsung oleh node --test.

type Row = Record<string, unknown>;

const text = (value: unknown) => String(value ?? "");

/** API menyimpan 4–6 desimal tetapi parser uangnya hanya menerima 2: buang nol di ekor. */
export function trimDecimal(value: string): string {
  const match = /^(-?\d+)\.(\d{3,})$/.exec(value);
  if (!match) return value;
  return `${match[1]}.${match[2].replace(/0+$/, "").padEnd(2, "0")}`;
}

export function scalarFields(source: Row): Record<string, string> {
  const out: Record<string, string> = {};
  for (const [key, value] of Object.entries(source)) {
    if (value === null || value === undefined) out[key] = "";
    else if (typeof value === "string" || typeof value === "number" || typeof value === "boolean") out[key] = trimDecimal(String(value));
  }
  return out;
}

function scaled(value: unknown, scale: number): bigint {
  const match = /^(-?)(\d+)(?:\.(\d*))?$/.exec(text(value).trim());
  if (!match) return BigInt(0);
  const digits = BigInt(match[2] + (match[3] ?? "").slice(0, scale).padEnd(scale, "0"));
  return match[1] ? -digits : digits;
}

function unscaled(value: bigint, scale: number): string {
  const digits = value.toString().padStart(scale + 1, "0");
  return trimDecimal(`${digits.slice(0, -scale)}.${digits.slice(-scale)}`);
}

/** Sisa qty (satuan baris) = (qty dasar - qty dasar terpakai) / faktor konversi. */
export function remainingQty(line: Row, ...usedKeys: string[]): string {
  let base = scaled(line.baseQty, 9);
  for (const key of usedKeys) base -= scaled(line[key], 9);
  const factor = scaled(line.conversionFactor || "1", 9);
  if (base <= BigInt(0) || factor <= BigInt(0)) return "0";
  return unscaled((base * BigInt(1_000_000)) / factor, 6);
}

/**
 * Baris faktur dari surat jalan (SAL-07): tautan baris SJ dan SO dikirim ke API,
 * harga/diskon/pajak diambil dari pesanan penjualan bila satuannya sama.
 */
export function invoiceRowsFromDelivery(delivery: Row, orderLines: Row[]): Record<string, string>[] {
  const lines = Array.isArray(delivery.lines) ? (delivery.lines as Row[]) : [];
  return lines.flatMap((line) => {
    const qty = remainingQty(line, "qtyInvoicedBase", "qtyReturnedBase");
    if (qty === "0") return [];
    const order = orderLines.find((entry) => entry.id === line.salesOrderLineId);
    const sameUom = !!order && order.uomId === line.uomId;
    const percent = sameUom && scaled(order.discountPercent, 6) > BigInt(0) ? trimDecimal(text(order.discountPercent)) : "";
    let discount = "";
    const orderQty = sameUom ? scaled(order.qty, 6) : BigInt(0);
    if (sameUom && !percent && orderQty > BigInt(0) && scaled(order.discountAmount, 2) > BigInt(0)) {
      const prorated = (scaled(order.discountAmount, 2) * scaled(qty, 6) + orderQty / BigInt(2)) / orderQty;
      discount = unscaled(prorated, 2);
    }
    return [{
      deliveryNoteId: text(delivery.id),
      deliveryNoteLineId: text(line.id),
      salesOrderLineId: text(line.salesOrderLineId),
      itemId: text(line.itemId),
      warehouseId: text(line.warehouseId),
      uomId: text(line.uomId),
      qty,
      unitPrice: sameUom ? trimDecimal(text(order.unitPrice)) : "",
      discountPercent: percent,
      discountAmount: discount,
      taxCodeId: sameUom ? text(order.taxCodeId) : "",
    }];
  });
}

const editableDeductions = [
  { type: "pph", amount: "pphAmount" },
  { type: "bank_fee", amount: "bankFeeAmount" },
  { type: "rounding", amount: "roundingAmount" },
] as const;

const list = (value: unknown): Row[] => (Array.isArray(value) ? (value as Row[]) : []);
const activeAllocations = (doc: Row | undefined) => list(doc?.allocations).filter((entry) => entry.status !== "dilepas");

/** Isi form pembayaran dari draft tersimpan agar simpan ulang tidak menghapus apa pun. */
export function receiptFormFromDoc(doc: Row): Record<string, string> {
  const out: Record<string, string> = {};
  for (const { type, amount } of editableDeductions) {
    const found = list(doc.deductions).find((entry) => entry.type === type);
    if (!found) continue;
    out[amount] = trimDecimal(text(found.amount));
    if (type === "pph") {
      out.withholdingTypeId = text(found.withholdingTypeId);
      out.slipNo = text(found.slipNo);
      out.slipDate = text(found.slipDate);
    } else {
      out[type === "bank_fee" ? "bankFeeAccountId" : "roundingAccountId"] = text(found.accountId);
    }
  }
  const first = activeAllocations(doc)[0];
  if (first) {
    out.invoiceId = text(first.invoiceId);
    out.allocationAmount = trimDecimal(text(first.amount));
  }
  return out;
}

/** Gabungkan potongan dari form dengan potongan tersimpan yang tidak punya isian (dan catatannya). */
export function mergeReceiptDeductions<T extends { type: string }>(fromForm: T[], doc: Row | undefined): Row[] {
  const rest = [...list(doc?.deductions)];
  const merged: Row[] = [];
  for (const { type } of editableDeductions) {
    const index = rest.findIndex((entry) => entry.type === type);
    const previous = index >= 0 ? rest.splice(index, 1)[0] : undefined;
    const next = fromForm.find((entry) => entry.type === type);
    if (next) merged.push({ ...next, notes: text(previous?.notes) });
  }
  for (const entry of rest) {
    merged.push({
      type: entry.type, amount: trimDecimal(text(entry.amount)), withholdingTypeId: text(entry.withholdingTypeId),
      accountId: text(entry.accountId), slipNo: text(entry.slipNo), slipDate: text(entry.slipDate), notes: text(entry.notes),
    });
  }
  return merged;
}

export function receiptAllocations(header: Record<string, string>, doc: Row | undefined) {
  if (header.kind === "advance") return [];
  const out: { invoiceId: string; amount: string }[] = [];
  const amount = header.allocationAmount || header.amount;
  if (header.invoiceId && amount && !/^0(\.0+)?$/.test(amount)) out.push({ invoiceId: header.invoiceId, amount });
  for (const entry of activeAllocations(doc).slice(1)) {
    out.push({ invoiceId: text(entry.invoiceId), amount: trimDecimal(text(entry.amount)) });
  }
  return out;
}

export const statementSourceLabels: Record<string, string> = {
  sales_invoice: "Faktur penjualan",
  sales_invoice_cancel: "Pembatalan faktur penjualan",
  customer_receipt: "Penerimaan pelanggan",
  customer_receipt_cancel: "Pembatalan penerimaan pelanggan",
  customer_receipt_release: "Pelepasan alokasi penerimaan",
  credit_note: "Nota kredit",
  credit_note_cancel: "Pembatalan nota kredit",
  credit_note_alloc: "Alokasi nota kredit",
  credit_note_refund: "Pengembalian dana nota kredit",
  ar_ap_offset: "Kompensasi AR/AP",
  ar_ap_offset_cancel: "Pembatalan kompensasi AR/AP",
  marketplace_settlement: "Settlement marketplace",
  marketplace_settlement_cancel: "Pembatalan settlement marketplace",
  finance_opening: "Saldo awal",
  bad_debt_writeoff: "Penghapusan piutang",
  bad_debt_writeoff_cancel: "Pembatalan penghapusan piutang",
  fx_realized: "Selisih kurs terealisasi",
  fx_revaluation: "Revaluasi kurs",
};

export function statementDocumentNumber(row: Row) {
  const number = text(row.docNumber).trim();
  if (number === row.sourceId || number === row.targetId || number === row.invoiceId
    || /[0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12}$/i.test(number)) return "";
  return number;
}

export function statementRows(statement: Row) {
  return [
    { id: "opening", date: text(statement.from), docNumber: "", sourceTypeLabel: "Saldo awal", debit: "0.00", credit: "0.00", runningBalance: text(statement.openingBalance ?? "0.00") },
    ...list(statement.lines).map((line, index) => ({
      id: String(index),
      date: text(line.date),
      docNumber: statementDocumentNumber(line),
      sourceTypeLabel: text(line.sourceTypeLabel).trim() || statementSourceLabels[text(line.sourceType)] || "Lainnya",
      debit: text(line.debit),
      credit: text(line.credit),
      runningBalance: text(line.runningBalance),
    })),
  ];
}

/** Bila persen diisi, nominalnya turunan: jangan disimpan di form agar tidak dikirim basi. */
export function dropDerivedDiscounts(values: Record<string, string>, percentKey: string, amountKey: string): Record<string, string> {
  return scaled(values[percentKey], 6) > BigInt(0) ? { ...values, [amountKey]: "" } : values;
}

/** Ganti barang: satuan kembali ke satuan dasar barang baru. */
export function pickItem(row: Record<string, string>, itemId: string, baseUomId: string): Record<string, string> {
  return { ...row, itemId, uomId: baseUomId };
}

export function pickOrderLine(
  row: Record<string, string>,
  line: { id: string; itemId: string; uomId: string; warehouseId?: string; remaining: string },
): Record<string, string> {
  return {
    ...row, salesOrderLineId: line.id, itemId: line.itemId, uomId: line.uomId,
    warehouseId: line.warehouseId || row.warehouseId || "", qty: line.remaining,
  };
}

/**
 * Diskon dokumen pesanan untuk baris faktur. Persen diteruskan apa adanya; nominal
 * dibagi menurut nilai yang ditagih secara kumulatif sehingga total semua faktur
 * tidak pernah melebihi diskon pesanan. null = pesanan tanpa diskon dokumen.
 */
export function invoiceDocDiscount(orders: Row[], rows: Record<string, string>[]) {
  let total = BigInt(0);
  const used: { percent: bigint; raw: unknown; rows: number }[] = [];
  for (const order of orders) {
    const discount = scaled(order.docDiscountAmount, 2);
    const percent = scaled(order.docDiscountPercent, 6);
    if (discount <= BigInt(0) && percent <= BigInt(0)) continue;
    let net = BigInt(0);
    let before = BigInt(0);
    let now = BigInt(0);
    let matched = 0;
    for (const line of list(order.lines)) {
      const value = scaled(line.lineSubtotal, 2) * BigInt(1_000_000);
      net += value;
      const baseQty = scaled(line.baseQty, 6);
      if (baseQty > BigInt(0)) before += (value * scaled(line.qtyInvoicedBase, 6)) / baseQty;
      const qty = scaled(line.qty, 6);
      for (const row of rows) {
        if (row.salesOrderLineId !== line.id || row.uomId !== line.uomId || qty <= BigInt(0)) continue;
        now += (value * scaled(row.qty, 6)) / qty;
        matched++;
      }
    }
    if (!matched || net <= BigInt(0)) continue;
    const upTo = (billed: bigint) => (discount * (billed > net ? net : billed)) / net;
    total += upTo(before + now) - upTo(before);
    used.push({ percent, raw: order.docDiscountPercent, rows: matched });
  }
  if (!used.length) return null;
  const only = used.length === 1 ? used[0] : undefined;
  if (only && only.percent > BigInt(0) && only.rows === rows.filter((row) => row.itemId).length) {
    return { docDiscountPercent: trimDecimal(text(only.raw)), docDiscountAmount: "" };
  }
  return { docDiscountPercent: "", docDiscountAmount: unscaled(total, 2) };
}

/** Body PUT /price-lists/:id/items; baris tanpa barang diabaikan. */
export function priceItemsBody(rows: Record<string, string>[]) {
  return {
    items: rows.filter((row) => row.itemId).map((row) => ({
      itemId: row.itemId, uomId: row.uomId, minQty: row.minQty || "1", unitPrice: row.unitPrice || "",
    })),
  };
}
