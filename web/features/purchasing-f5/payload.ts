// Bentuk body API RFQ dan daftar harga pemasok. Tanpa impor agar dapat diuji node --test.

type Values = Record<string, unknown>;
type Item = { id: string; sku: string; baseUomId: string };

const text = (value: unknown) => String(value ?? "").trim();

export function rfqBody(v: Values, items: Item[]) {
  const itemId = text(v.itemId);
  return {
    branchId: text(v.branchId),
    docDate: text(v.docDate),
    notes: text(v.notes),
    vendorIds: Array.isArray(v.vendorIds) ? v.vendorIds.map(String) : [],
    lines: [{ itemId, uomId: text(v.uomId) || (items.find((item) => item.id === itemId)?.baseUomId ?? ""), qty: text(v.qty) }],
  };
}

/** Harga diisi per baris RFQ dengan nama field `price_<id baris>`; baris kosong dilewati. */
export function quoteBody(v: Values, lines: { id: string }[]) {
  const leadTimeDays = Number(v.leadTimeDays ?? 0) || 0;
  return {
    vendorId: text(v.vendorId),
    quoteDate: text(v.quoteDate),
    leadTimeDays,
    paymentTerms: text(v.paymentTerms),
    notes: text(v.notes),
    lines: lines.filter((line) => text(v[`price_${line.id}`]) !== "")
      .map((line) => ({ rfqLineId: line.id, unitPrice: text(v[`price_${line.id}`]), leadTimeDays })),
  };
}

export function priceListBody(v: Values, items: Item[]) {
  const itemId = text(v.itemId);
  return {
    vendorId: text(v.vendorId),
    code: text(v.code),
    name: text(v.name),
    effectiveFrom: text(v.effectiveFrom),
    effectiveTo: text(v.effectiveTo),
    lines: [{
      itemId,
      uomId: text(v.uomId) || (items.find((item) => item.id === itemId)?.baseUomId ?? ""),
      minQty: text(v.minQty),
      unitPrice: text(v.unitPrice),
      leadTimeDays: Number(v.leadTimeDays ?? 0) || 0,
    }],
  };
}

/** Impor CSV: satu daftar harga per pemasok, SKU dan kode satuan diterjemahkan ke id. */
export function priceListImportBody(
  header: { vendorId: string; code: string; name: string; effectiveFrom: string },
  rows: { sku: string; uomCode: string; minQty: string; unitPrice: string; leadTimeDays: number }[],
  items: Item[],
  uoms: { id: string; code: string }[],
) {
  const errors: string[] = [];
  const lines = rows.flatMap((row) => {
    const item = items.find((entry) => entry.sku.toLowerCase() === row.sku.toLowerCase());
    if (!item) { errors.push(`SKU ${row.sku} tidak ditemukan.`); return []; }
    const uomId = row.uomCode ? uoms.find((entry) => entry.code.toLowerCase() === row.uomCode.toLowerCase())?.id : item.baseUomId;
    if (!uomId) { errors.push(`Satuan ${row.uomCode} tidak ditemukan.`); return []; }
    return [{ itemId: item.id, uomId, minQty: row.minQty, unitPrice: row.unitPrice, leadTimeDays: row.leadTimeDays }];
  });
  return { body: { items: [{ ...header, lines }] }, errors };
}
