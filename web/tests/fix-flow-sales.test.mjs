import assert from "node:assert/strict";
import { test } from "node:test";
import { dropDerivedDiscounts, invoiceDocDiscount, pickItem, pickOrderLine, priceItemsBody } from "../features/sales/payload.ts";

test("nominal diskon turunan persen tidak dikirim balik", () => {
  assert.deepEqual(dropDerivedDiscounts({ discountPercent: "5.00", discountAmount: "6000.00" }, "discountPercent", "discountAmount"),
    { discountPercent: "5.00", discountAmount: "" });
  assert.equal(dropDerivedDiscounts({ discountPercent: "0.00", discountAmount: "100.00" }, "discountPercent", "discountAmount").discountAmount, "100.00");
});

test("memilih barang memakai satuan dasarnya untuk mencari harga", () => {
  assert.deepEqual(pickItem({ qty: "2" }, "i1", "u1"), { qty: "2", itemId: "i1", uomId: "u1" });
  assert.equal(pickItem({ itemId: "i0", uomId: "u0" }, "i1", "u1").uomId, "u1");
});

test("memilih baris SO mengisi barang, gudang, satuan, dan sisa qty", () => {
  const line = { id: "sl1", itemId: "i1", uomId: "u1", warehouseId: "w1", remaining: "3.00" };
  assert.deepEqual(pickOrderLine({ batchNo: "B1" }, line), { batchNo: "B1", salesOrderLineId: "sl1", itemId: "i1", uomId: "u1", warehouseId: "w1", qty: "3.00" });
  assert.equal(pickOrderLine({ warehouseId: "w9" }, { ...line, warehouseId: "" }).warehouseId, "w9");
});

const order = (id, percent, amount, invoiced = "0") => ({
  id, docDiscountPercent: percent, docDiscountAmount: amount,
  lines: [{ id: `${id}-l`, uomId: "u1", qty: "3", baseQty: "3", qtyInvoicedBase: invoiced, lineSubtotal: "300.00" }],
});
const row = (id, qty) => ({ salesOrderLineId: `${id}-l`, itemId: "i1", uomId: "u1", qty });

test("diskon dokumen pesanan ikut ke faktur", () => {
  assert.deepEqual(invoiceDocDiscount([order("a", "2.0000", "6.00")], [row("a", "1")]), { docDiscountPercent: "2.00", docDiscountAmount: "" });
  assert.equal(invoiceDocDiscount([order("a", "0", "0")], [row("a", "1")]), null);
});

test("diskon nominal dibagi per faktur dan jumlahnya tepat sebesar pesanan", () => {
  const parts = ["0", "1", "2"].map((invoiced) => invoiceDocDiscount([order("a", "0", "100.00", invoiced)], [row("a", "1")]).docDiscountAmount);
  assert.deepEqual(parts, ["33.33", "33.33", "33.34"]);
  assert.equal(invoiceDocDiscount([order("a", "0", "100.00")], [row("a", "3")]).docDiscountAmount, "100.00");
});

test("baris di luar pesanan tidak ikut terkena persen diskonnya", () => {
  assert.deepEqual(invoiceDocDiscount([order("a", "10", "30.00")], [row("a", "3"), { itemId: "i2", qty: "1" }]),
    { docDiscountPercent: "", docDiscountAmount: "30.00" });
});

test("body barang daftar harga membuang baris kosong", () => {
  assert.deepEqual(priceItemsBody([{ itemId: "i1", uomId: "u1", minQty: "", unitPrice: "5.00" }, { itemId: "", uomId: "", minQty: "", unitPrice: "" }]),
    { items: [{ itemId: "i1", uomId: "u1", minQty: "1", unitPrice: "5.00" }] });
});
