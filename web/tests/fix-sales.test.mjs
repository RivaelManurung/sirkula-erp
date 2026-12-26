import assert from "node:assert/strict";
import { test } from "node:test";
import { bundleBody, repackBody } from "../features/catalog-f5/payload.ts";
import { returnableLines, returnBody } from "../features/pos/payload.ts";
import { priceListBody, priceListImportBody, quoteBody, rfqBody } from "../features/purchasing-f5/payload.ts";
import {
  invoiceRowsFromDelivery, mergeReceiptDeductions, receiptAllocations, receiptFormFromDoc,
  remainingQty, statementRows, trimDecimal,
} from "../features/sales/payload.ts";

const items = [{ id: "i1", sku: "BRG-1", baseUomId: "u1" }, { id: "i2", sku: "BRG-2", baseUomId: "u2" }];

test("desimal panjang dipangkas tanpa float", () => {
  assert.equal(trimDecimal("15000.000000"), "15000.00");
  assert.equal(trimDecimal("0.0000"), "0.00");
  assert.equal(trimDecimal("1.234500"), "1.2345");
  assert.equal(trimDecimal("INV-1"), "INV-1");
});

test("sisa qty memakai faktor konversi", () => {
  assert.equal(remainingQty({ baseQty: "24.000000", conversionFactor: "12", used: "12.000000" }, "used"), "1.00");
  assert.equal(remainingQty({ baseQty: "5", used: "5" }, "used"), "0");
});

test("faktur dari surat jalan membawa tautan baris dan harga pesanan", () => {
  const rows = invoiceRowsFromDelivery(
    { id: "dn1", lines: [
      { id: "dl1", salesOrderLineId: "sl1", itemId: "i1", warehouseId: "w1", uomId: "u1", baseQty: "4", conversionFactor: "1", qtyInvoicedBase: "1", qtyReturnedBase: "0" },
      { id: "dl2", itemId: "i2", warehouseId: "w1", uomId: "u2", baseQty: "1", qtyInvoicedBase: "1" },
    ] },
    [{ id: "sl1", uomId: "u1", qty: "4", unitPrice: "1000.000000", discountAmount: "100.00", taxCodeId: "t1" }],
  );
  assert.equal(rows.length, 1);
  assert.deepEqual(rows[0], {
    deliveryNoteId: "dn1", deliveryNoteLineId: "dl1", salesOrderLineId: "sl1", itemId: "i1", warehouseId: "w1", uomId: "u1",
    qty: "3.00", unitPrice: "1000.00", discountPercent: "", discountAmount: "75.00", taxCodeId: "t1",
  });
});

test("simpan ulang draft pembayaran mempertahankan potongan dan alokasi", () => {
  const doc = {
    deductions: [
      { type: "pph", amount: "2000.00", withholdingTypeId: "wt", slipNo: "BP-1", slipDate: "2026-01-02", notes: "catatan" },
      { type: "other", amount: "10.0000", accountId: "a9" },
    ],
    allocations: [{ invoiceId: "f1", amount: "100.000000" }, { invoiceId: "f2", amount: "50.00" }, { invoiceId: "f3", amount: "1", status: "dilepas" }],
  };
  const form = receiptFormFromDoc(doc);
  assert.equal(form.pphAmount, "2000.00");
  assert.equal(form.invoiceId, "f1");
  assert.equal(form.allocationAmount, "100.00");
  const merged = mergeReceiptDeductions([{ type: "pph", amount: "2500.00" }], doc);
  assert.deepEqual(merged.map((entry) => [entry.type, entry.amount]), [["pph", "2500.00"], ["other", "10.00"]]);
  assert.equal(merged[0].notes, "catatan");
  assert.deepEqual(receiptAllocations({ kind: "invoice", amount: "150", ...form }, doc), [{ invoiceId: "f1", amount: "100.00" }, { invoiceId: "f2", amount: "50.00" }]);
  assert.deepEqual(receiptAllocations({ kind: "advance", amount: "150" }, doc), []);
});

test("rekening koran diawali saldo awal", () => {
  const rows = statementRows({ from: "2026-01-01", openingBalance: "10", lines: [{ sourceType: "sales_invoice", docNumber: "INV-1" }] });
  assert.deepEqual(rows.map((row) => row.description), ["Saldo awal", "Faktur penjualan"]);
});

test("body retur POS hanya berisi baris ber-qty", () => {
  const lines = returnableLines([{ itemId: "i1", uomId: "u1", qty: "2", sku: "A", itemName: "Satu" }, { itemId: "i2", uomId: "u2", qty: "1" }]);
  assert.deepEqual(returnBody({ qty_i1: "1.00", qty_i2: "", reason: "rusak" }, lines, "s1"), {
    sessionId: "s1", notes: "rusak", lines: [{ itemId: "i1", uomId: "u1", qty: "1.00" }],
  });
});

test("body paket jual dan repack", () => {
  assert.deepEqual(bundleBody({ itemId: "i1", name: "Paket", componentItemId: "i2", componentQty: "2.00" }, items), {
    itemId: "i1", name: "Paket", components: [{ componentItemId: "i2", uomId: "u2", qty: "2.00" }],
  });
  const body = repackBody({ warehouseId: "w1", postingDate: "2026-01-02", inItemId: "i1", inQty: "1", outItemId: "i2", outQty: "10" }, items, [{ id: "w1", branchId: "b1" }]);
  assert.equal(body.branchId, "b1");
  assert.deepEqual(body.lines.map((line) => [line.direction, line.itemId, line.warehouseId, line.uomId]), [["in", "i1", "w1", "u1"], ["out", "i2", "w1", "u2"]]);
});

test("body RFQ, penawaran, dan daftar harga", () => {
  const rfq = rfqBody({ branchId: "b1", docDate: "2026-01-02", vendorIds: ["v1"], itemId: "i1", uomId: "", qty: "10" }, items);
  assert.deepEqual(rfq.vendorIds, ["v1"]);
  assert.deepEqual(rfq.lines, [{ itemId: "i1", uomId: "u1", qty: "10" }]);
  const quote = quoteBody({ vendorId: "v1", leadTimeDays: 3, price_l1: "500.00", price_l2: "" }, [{ id: "l1" }, { id: "l2" }]);
  assert.deepEqual(quote.lines, [{ rfqLineId: "l1", unitPrice: "500.00", leadTimeDays: 3 }]);
  const list = priceListBody({ vendorId: "v1", code: "DH-1", name: "Harga", itemId: "i2", minQty: "1", unitPrice: "5", leadTimeDays: 2 }, items);
  assert.equal(list.lines[0].uomId, "u2");
  const imported = priceListImportBody({ vendorId: "v1", code: "DH-2", name: "Impor", effectiveFrom: "2026-01-02" },
    [{ sku: "brg-1", uomCode: "", minQty: "1", unitPrice: "5.00", leadTimeDays: 0 }, { sku: "X", uomCode: "", minQty: "1", unitPrice: "1", leadTimeDays: 0 }], items, []);
  assert.equal(imported.body.items[0].lines.length, 1);
  assert.equal(imported.errors.length, 1);
});
