import assert from "node:assert/strict";
import { test } from "node:test";
import { api, ApiError } from "../lib/api.ts";
import { GET, POST } from "../app/api/[...path]/route.ts";
import {
  billRows,
  receiveRows,
  buildPaymentAllocations,
  buildPaymentDeductions,
  chainTypeToHref,
  docSlugToChainType,
  isZeroDecimalString,
  remainingQtyString,
  paymentSchedulePayload,
} from "../lib/purchasing.ts";
import { auditActionLabel } from "../lib/audit-actions.ts";
import { statementRows, statementDocumentNumber } from "../features/sales/payload.ts";
import { receivePayload } from "../features/inventory/stock-model.ts";
import {
  buildReceiptAllocations,
  buildReceiptDeductions,
  salesChainTypeToHref,
  salesSlugToChainType,
} from "../lib/sales.ts";
import {
  addDecimal,
  amountChangePercent,
  calculateDocumentTotals,
  calculateLineAmounts,
  clampNonNegative,
  compareDecimal,
  formatDecimal,
  formatUnitPrice,
  hasFractionalQuantity,
  mulDecimal,
  parseIdrAmount,
  parseIdrQty,
  parseSignedIdrAmount,
  percentOfDecimal,
  subDecimal,
  sumDecimals,
  validateDiscountAmount,
  validateDiscountPercent,
} from "../lib/decimal.ts";

test("perubahan nominal Beranda memakai persentase dua desimal dan melewati pembanding nol", () => {
  assert.equal(amountChangePercent("256500.00", "195000.00"), "31.54");
  assert.equal(amountChangePercent("99.00", "100.00"), "-1.00");
  assert.equal(amountChangePercent("-80.00", "-100.00"), "20.00");
  assert.equal(amountChangePercent("900719925474099312.50", "720575940379279450.00"), "25.00");
  assert.equal(amountChangePercent("10.00", "10.00"), "0.00");
  assert.equal(amountChangePercent("10.00", "0.00"), undefined);
});

test("rekening pelanggan memakai jenis dan nomor dokumen API tanpa membocorkan ID", () => {
  const sourceId = "mps-12345678-abcd-abcd-abcd-123456789012";
  const [opening, settlement, legacy] = statementRows({ lines: [
    { sourceType: "marketplace_settlement", sourceTypeLabel: "Pencairan marketplace", sourceId, docNumber: "MPS-JKT-2612-0001" },
    { sourceType: "marketplace_settlement", sourceId, docNumber: sourceId },
  ] });
  assert.equal(opening.debit, "0.00");
  assert.equal(opening.credit, "0.00");
  assert.equal(settlement.sourceTypeLabel, "Pencairan marketplace");
  assert.equal(settlement.docNumber, "MPS-JKT-2612-0001");
  assert.equal(legacy.sourceTypeLabel, "Settlement marketplace");
  assert.equal(legacy.docNumber, "");
  assert.equal(Object.hasOwn(settlement, "sourceId"), false);
  assert.equal(statementDocumentNumber({ docNumber: sourceId }), "");
  assert.equal(statementDocumentNumber({ docNumber: "internal-id", invoiceId: "internal-id" }), "");
});

test("format angka IDR menjaga presisi dan jumlah angka desimal", () => {
  assert.equal(formatUnitPrice("1234567890123456.000000"), "1.234.567.890.123.456,00");
  assert.equal(formatUnitPrice("1234.012300"), "1.234,0123");
  assert.equal(formatDecimal("150000.00"), "150.000,00");
  assert.equal(formatDecimal("-9007199254740993.5000"), "-9.007.199.254.740.993,5");
  assert.equal(formatDecimal("0.01"), "0,01");
  assert.equal(formatDecimal("1234567"), "1.234.567");
  assert.equal(formatDecimal("385000.000000"), "385.000");
  assert.equal(formatDecimal("4.125000"), "4,125");
});

test("parseIdrAmount menerima format Indonesia secara ketat dan menolak bentuk ambigu", () => {
  assert.equal(parseIdrAmount("150.000,50"), "150000.50");
  assert.equal(parseIdrAmount("150.000"), "150000.00");
  assert.equal(parseIdrAmount("1.500"), "1500.00");
  assert.equal(parseIdrAmount("150000,5"), "150000.50");
  assert.equal(parseIdrAmount("150000"), "150000.00");
  assert.equal(parseIdrAmount("0"), "0.00");
  assert.equal(parseIdrAmount("0,5"), "0.50");
  assert.equal(parseIdrAmount("0,01"), "0.01");
  assert.equal(parseIdrAmount(" 1.234.567,89 "), "1234567.89");
  assert.equal(parseIdrAmount("999.999.999.999.999.999,99"), "999999999999999999.99");
  assert.equal(formatDecimal(parseIdrAmount("150.000,00")), "150.000,00");

  // Bentuk ambigu, desimal titik, eksponen, negatif, >2 desimal, atau overflow numeric(20,2)
  assert.equal(parseIdrAmount(""), null);
  assert.equal(parseIdrAmount("   "), null);
  assert.equal(parseIdrAmount("150.00"), null);
  assert.equal(parseIdrAmount("10.5"), null);
  assert.equal(parseIdrAmount("0.00"), null);
  assert.equal(parseIdrAmount("150000.50"), null);
  assert.equal(parseIdrAmount("1.5000"), null);
  assert.equal(parseIdrAmount("150.000,123"), null);
  assert.equal(parseIdrAmount("1e5"), null);
  assert.equal(parseIdrAmount("-100"), null);
  assert.equal(parseIdrAmount("01"), null);
  assert.equal(parseIdrAmount("00,50"), null);
  assert.equal(parseIdrAmount("150,") , null);
  assert.equal(parseIdrAmount(",50"), null);
  assert.equal(parseIdrAmount("150..000"), null);
  assert.equal(parseIdrAmount("1.23,45"), null);
  assert.equal(parseIdrAmount("1000000000000000000"), null);
});

test("payload pembayaran F2: potongan PPh/biaya bank dan alokasi tagihan", () => {
  assert.equal(isZeroDecimalString(undefined), true);
  assert.equal(isZeroDecimalString(""), true);
  assert.equal(isZeroDecimalString("0"), true);
  assert.equal(isZeroDecimalString("0.00"), true);
  assert.equal(isZeroDecimalString("0.50"), false);
  assert.equal(isZeroDecimalString("20000.00"), false);

  assert.deepEqual(buildPaymentDeductions({ pphAmount: "0.00", bankFeeAmount: "" }), []);
  assert.deepEqual(buildPaymentDeductions({ pphAmount: "20000.00", withholdingTypeId: "wt-1", bankFeeAmount: "5000.00" }), [
    { type: "pph", amount: "20000.00", withholdingTypeId: "wt-1" },
    { type: "bank_fee", amount: "5000.00", accountId: "acc-5-9000" },
  ]);
  assert.deepEqual(buildPaymentDeductions({ pphAmount: "20000.00", withholdingTypeId: "wt-1", bankFeeAmount: "5000.00", bankFeeAccountId: "acc-fee-custom" }), [
    { type: "pph", amount: "20000.00", withholdingTypeId: "wt-1" },
    { type: "bank_fee", amount: "5000.00", accountId: "acc-fee-custom" },
  ]);
  assert.equal(remainingQtyString("10", "12", "55"), "65");
  assert.equal(remainingQtyString("10.5", "2", "1.25"), "19.75");
  assert.equal(remainingQtyString("100", "1", "100"), "0");
  assert.equal(docSlugToChainType("purchase-orders"), "purchase_order");
  assert.equal(docSlugToChainType("vendor-bills"), "vendor_bill");
  assert.equal(docSlugToChainType("unknown"), undefined);
  assert.equal(chainTypeToHref("goods_receipt", "gr-1"), "/purchasing/receipts/gr-1");
  assert.equal(chainTypeToHref("unknown", "x"), undefined);
  assert.deepEqual(buildPaymentAllocations("payment", "bill-1", "1000000.00"), [{ billId: "bill-1", amount: "1000000.00" }]);
  assert.deepEqual(buildPaymentAllocations("advance", "bill-1", "1000000.00"), []);
  assert.deepEqual(buildPaymentAllocations("payment", "", "1000000.00"), []);
});

test("payload penerimaan pelanggan F3: potongan PPh/biaya bank/pembulatan, alokasi, dan rantai dokumen", () => {
  assert.deepEqual(buildReceiptDeductions({ pphAmount: "0.00", bankFeeAmount: "", roundingAmount: "0" }), []);
  assert.deepEqual(
    buildReceiptDeductions({
      pphAmount: "40000.00",
      withholdingTypeId: "wt-pph23",
      slipNo: "BP-001",
      slipDate: "2026-12-26",
      bankFeeAmount: "5000.00",
      bankFeeAccountId: "acc-fee",
      roundingAmount: "100.00",
      roundingAccountId: "acc-round",
    }),
    [
      { type: "pph", amount: "40000.00", withholdingTypeId: "wt-pph23", slipNo: "BP-001", slipDate: "2026-12-26" },
      { type: "bank_fee", amount: "5000.00", accountId: "acc-fee" },
      { type: "rounding", amount: "100.00", accountId: "acc-round" },
    ],
  );
  assert.deepEqual(buildReceiptAllocations("receipt", "inv-1", "2000000.00"), [{ invoiceId: "inv-1", amount: "2000000.00" }]);
  assert.deepEqual(buildReceiptAllocations("advance", "inv-1", "2000000.00"), []);
  assert.deepEqual(buildReceiptAllocations("receipt", "inv-1", "0.00"), []);
  assert.equal(salesSlugToChainType("sales-orders"), "sales_order");
  assert.equal(salesSlugToChainType("delivery-notes"), "delivery_note");
  assert.equal(salesSlugToChainType("sales-invoices"), "sales_invoice");
  assert.equal(salesSlugToChainType("stock-disposals"), "stock_disposal");
  assert.equal(salesSlugToChainType("unknown"), undefined);
  assert.equal(salesChainTypeToHref("sales_order", "so-1"), "/sales/orders/so-1");
  assert.equal(salesChainTypeToHref("delivery_note", "dn-1"), "/sales/deliveries/dn-1");
  assert.equal(salesChainTypeToHref("sales_invoice", "inv-1"), "/sales/invoices/inv-1");
  assert.equal(salesChainTypeToHref("credit_note", "cn-1"), "/sales/credit-notes/cn-1");
  assert.equal(salesChainTypeToHref("unknown", "x"), undefined);
});

test("proxy membaca alamat upstream saat runtime dan meneruskan sesi & idempotensi", async (t) => {
  const original = process.env.API_INTERNAL_URL;
  process.env.API_INTERNAL_URL = "http://api:4600";
  t.after(() => {
    if (original === undefined) delete process.env.API_INTERNAL_URL;
    else process.env.API_INTERNAL_URL = original;
  });

  const cookie = "sirkula_session=test; Path=/; HttpOnly; SameSite=Lax";
  const body = '{"version":2,"totalAmount":"150000.00"}';
  const backend = t.mock.method(globalThis, "fetch", async (url, options) => {
    assert.equal(String(url), "http://api:4600/api/documents/one/post?branchId=jkt");
    assert.equal(options.method, "POST");
    assert.equal(options.headers.get("cookie"), "sirkula_session=previous");
    assert.equal(options.headers.get("idempotency-key"), "retry-key");
    assert.equal(options.headers.get("origin"), "http://127.0.0.1:4500");
    assert.equal(options.headers.get("x-forwarded-for"), null);
    assert.equal(new TextDecoder().decode(options.body), body);
    return new Response('{"data":{"status":"posted"}}', {
      headers: { "Content-Type": "application/json", "Set-Cookie": cookie, "X-Request-Id": "test-id" },
    });
  });
  const response = await POST(new Request("http://web:4500/api/documents/one/post?branchId=jkt", {
    method: "POST",
    body,
    headers: {
      "Content-Type": "application/json",
      "Cookie": "sirkula_session=previous",
      "Idempotency-Key": "retry-key",
      "Origin": "http://127.0.0.1:4500",
    },
  }));
  assert.equal(backend.mock.callCount(), 1);
  assert.equal(response.status, 200);
  assert.deepEqual(response.headers.getSetCookie(), [cookie]);
  assert.equal(response.headers.get("x-request-id"), "test-id");
  assert.equal((await response.json()).data.status, "posted");
});

test("proxy menjaga status akses dan header ekspor serta memberi galat bila upstream mati", async (t) => {
  const backend = t.mock.method(globalThis, "fetch", async () => new Response("Kode,Nama\nJKT,Jakarta\n", {
    headers: { "Content-Type": "text/csv", "Content-Disposition": 'attachment; filename="cabang.csv"', "X-Export-Count": "1" },
  }));
  const request = new Request("http://web:4500/api/branches/jkt/export");
  const csv = await GET(request);
  assert.equal(csv.headers.get("content-disposition"), 'attachment; filename="cabang.csv"');
  assert.equal(csv.headers.get("x-export-count"), "1");
  assert.match(await csv.text(), /^Kode,Nama/);

  backend.mock.mockImplementation(async () => Response.json({ error: { code: "FORBIDDEN" } }, { status: 403 }));
  const denied = await GET(request);
  assert.equal(denied.status, 403);
  assert.equal((await denied.json()).error.code, "FORBIDDEN");

  backend.mock.mockImplementation(async () => { throw new Error("upstream down"); });
  const unavailable = await GET(request);
  assert.equal(unavailable.status, 502);
  assert.equal((await unavailable.json()).error.code, "INTERNAL_ERROR");
});

test("aritmetika desimal eksak berbasis BigInt tanpa float untuk uang dan qty", () => {
  assert.equal(parseSignedIdrAmount("-150.000,50"), "-150000.50");
  assert.equal(parseSignedIdrAmount("-0,00"), "0.00");
  assert.equal(parseSignedIdrAmount("25.000"), "25000.00");
  assert.equal(parseSignedIdrAmount("1e5"), null);

  assert.equal(parseIdrQty("12"), "12");
  assert.equal(parseIdrQty("1.250,25"), "1250.25");
  assert.equal(parseIdrQty("0,1234"), "0.1234");
  assert.equal(parseIdrQty("0,12345", 4), null);
  assert.equal(parseIdrQty("1,5", 0), null);

  // Presisi melampaui Number.MAX_SAFE_INTEGER
  assert.equal(addDecimal("9007199254740993.01", "0.02"), "9007199254740993.03");
  assert.equal(subDecimal("100.00", "33.33"), "66.67");
  assert.equal(mulDecimal("3", "33333.335"), "100000.01");
  assert.equal(percentOfDecimal("150000.00", "11"), "16500.00");
  assert.equal(sumDecimals(["0.10", "0.20", "0.30"]), "0.60");
  assert.equal(compareDecimal("10.01", "10.009"), 1);
  assert.equal(compareDecimal("10.00", "10"), 0);
  assert.equal(compareDecimal("-1.50", "0"), -1);

  const line = calculateLineAmounts({ qty: "20", price: "75000.00", discountPercent: "10" });
  assert.deepEqual(line, { gross: "1500000.00", discount: "150000.00", net: "1350000.00" });

  // Pajak belum termasuk harga (PPN 11%)
  const excl = calculateDocumentTotals([{ ...line, taxRate: "11", taxInclusive: false }]);
  assert.deepEqual(excl, {
    subtotal: "1500000.00",
    discount: "150000.00",
    dpp: "1350000.00",
    tax: "148500.00",
    total: "1498500.00",
  });

  // Pajak termasuk harga (PPN 11%)
  const incl = calculateDocumentTotals([{ gross: "111000.00", discount: "0.00", net: "111000.00", taxRate: "11", taxInclusive: true }]);
  assert.deepEqual(incl, {
    subtotal: "111000.00",
    discount: "0.00",
    dpp: "100000.00",
    tax: "11000.00",
    total: "111000.00",
  });
});

test("helper F4: CSV mutasi bank, aritmetika desimal eksak, dan payload batch pembayaran", async () => {
  const {
    parseBankStatementCsv,
    sumDecimalStrings,
    subDecimalString,
    computeShortageQty,
    formatPeriodLabel,
    buildPaymentBatchPayload,
  } = await import("../lib/finance-labels.ts");

  const parsed = parseBankStatementCsv([
    "tanggal,keterangan,referensi,nominal,arah,saldo",
    "2026-12-01,Setoran pelanggan,REF-1,1500000.50,credit,5500000.50",
    "2026-12-02,Bayar listrik,REF-2,250000.00,debit,5250000.50",
    "bukan-tanggal,Salah,,100,credit,",
  ].join("\n"));
  assert.equal(parsed.lines.length, 2);
  assert.equal(parsed.errors.length, 1);
  assert.equal(parsed.lines[0].direction, "credit");
  assert.equal(parsed.lines[0].amount, "1500000.50");
  assert.equal(parsed.lines[1].direction, "debit");

  assert.equal(sumDecimalStrings(["9007199254740993.10", "0.90"]), "9007199254740994.00");
  assert.equal(subDecimalString("1000.00", "333.33"), "666.67");
  assert.equal(computeShortageQty("10.000000", "4.500000"), "5.500000");
  assert.equal(computeShortageQty("10.000000", "12.000000"), "0.000000");
  assert.equal(formatPeriodLabel("2026-12"), "Desember 2026");

  const batch = buildPaymentBatchPayload({
    branchId: "branch-jkt",
    bankAccountId: "bank-bca",
    paymentDate: "2026-12-26",
    notes: " Batch minggu 4 ",
    items: [
      { billId: "b1", vendorId: "v1", amount: "100000.00" },
      { billId: "b2", vendorId: "v2", amount: "0.00" },
    ],
  });
  assert.equal(batch.notes, "Batch minggu 4");
  assert.equal(batch.items.length, 1);
  assert.equal(batch.items[0].billId, "b1");
});

test("helper F5: kas sesi POS, checkout, subtotal baris, dan parser CSV harga pemasok", async () => {
  const {
    computePosExpectedCash,
    computePosCashVariance,
    computePosLineSubtotal,
    computePosCheckoutBalance,
    parseVendorPriceListCsv,
    mulQtyPrice,
  } = await import("../lib/distribution-labels.ts");

  assert.equal(mulQtyPrice("2.5", "10000.00"), "25000.00");
  assert.equal(computePosLineSubtotal({ qty: "3", unitPrice: "50000.00", discountPercent: "10" }), "135000.00");
  assert.equal(computePosLineSubtotal({ qty: "2", unitPrice: "25000.00", discountAmount: "5000.00" }), "45000.00");

  const expected = computePosExpectedCash({
    openingFloat: "500000.00",
    cashSales: "1250000.50",
    cashIn: "100000.00",
    cashOut: "250000.00",
  });
  assert.equal(expected, "1600000.50");
  assert.equal(computePosCashVariance("1590000.50", expected), "-10000.00");

  assert.deepEqual(computePosCheckoutBalance("150000.00", ["100000.00", "70000.00"]), {
    paid: "170000.00",
    remaining: "0.00",
    change: "20000.00",
  });
  assert.deepEqual(computePosCheckoutBalance("150000.00", ["100000.00"]), {
    paid: "100000.00",
    remaining: "50000.00",
    change: "0.00",
  });

  const parsed = parseVendorPriceListCsv([
    "sku,uomCode,minQty,unitPrice,leadTimeDays",
    "BRG-001,PCS,10,25000.50,3",
    "BRG-002,DUS,1,120000,7",
    ",PCS,1,1000,1",
  ].join("\n"));
  assert.equal(parsed.items.length, 2);
  assert.equal(parsed.errors.length, 1);
  assert.equal(parsed.items[0].sku, "BRG-001");
  assert.equal(parsed.items[0].unitPrice, "25000.50");
  assert.equal(parsed.items[1].leadTimeDays, 7);
});

test("helper F6: settlement marketplace, pelepasan aset, ambang UMKM, dan custom field", async () => {
  const {
    computeSettlementExpectedNet,
    computeSettlementDiff,
    computeDisposalGainLoss,
    computeUmkmThresholdStatus,
    computeBulkApprovalTotal,
    isValidCustomFieldKey,
    parseCustomFieldOptions,
    sumF6Decimals,
  } = await import("../lib/asset-budget-labels.ts");

  assert.equal(sumF6Decimals(["9007199254740993.10", "0.90"]), "9007199254740994.00");

  const settlementInput = {
    grossAmount: "1000000.00",
    feeAmount: "50000.00",
    shippingAmount: "20000.00",
    taxAmount: "11000.00",
    pph22Amount: "5000.00",
  };
  assert.equal(computeSettlementExpectedNet(settlementInput), "914000.00");
  assert.deepEqual(computeSettlementDiff({ ...settlementInput, netPayout: "914000.00" }), {
    expectedNet: "914000.00",
    variance: "0.00",
    balanced: true,
  });
  assert.deepEqual(computeSettlementDiff({ ...settlementInput, netPayout: "910000.00" }), {
    expectedNet: "914000.00",
    variance: "-4000.00",
    balanced: false,
  });

  assert.deepEqual(
    computeDisposalGainLoss({ acquisitionCost: "10000000.00", accumulatedDep: "6000000.00", proceedsAmount: "5500000.00" }),
    { bookValue: "4000000.00", gainLoss: "1500000.00" },
  );
  assert.deepEqual(computeUmkmThresholdStatus("3500000000.00"), { remaining: "1300000000.00", exceeded: false });
  assert.deepEqual(computeUmkmThresholdStatus("5000000000.00"), { remaining: "0.00", exceeded: true });

  assert.equal(computeBulkApprovalTotal([{ amount: "150000.25" }, { amount: "249999.75" }]), "400000.00");
  assert.equal(isValidCustomFieldKey("no_bpom"), true);
  assert.equal(isValidCustomFieldKey("No-BPOM"), false);
  assert.equal(isValidCustomFieldKey("1abc"), false);
  assert.deepEqual(parseCustomFieldOptions("A, B\nC, A"), ["A", "B", "C"]);
});

test("prefill penerimaan dan tagihan dari PO memakai sisa yang belum diterima / ditagih", () => {
  const poLines = [
    { id: "l1", itemId: "i1", itemType: "stock", uomId: "box", conversionFactor: "12", qty: "10.000000", qtyReceived: "36.000000", qtyBilled: "0", unitPrice: "12000.000000", discountPercent: "0.0000", taxCodeId: "ppn" },
    { id: "l2", itemId: "i2", itemType: "service", uomId: "pcs", conversionFactor: "1", qty: "2", qtyReceived: "0", qtyBilled: "0", unitPrice: "5000.000000", taxCodeId: null },
  ];
  assert.deepEqual(receiveRows(poLines).map((r) => [r.poLineId, r.qtyReceived]), [["l1", "7"]]);
  const received = [
    { id: "g1", poLineId: "l1", baseQty: "24.000000", qtyBilled: "12.000000", qtyReturned: "0", inspectionStatus: "lulus" },
    { id: "g2", poLineId: "l1", baseQty: "12.000000", qtyBilled: "0", qtyReturned: "12.000000", inspectionStatus: "lulus" },
    { id: "g3", poLineId: "l1", baseQty: "12.000000", qtyBilled: "0", qtyReturned: "0", inspectionStatus: "menunggu" },
  ];
  assert.deepEqual(
    billRows(poLines, received).map((r) => [r.poLineId, r.receiptLineId, r.qty, r.unitPrice, r.taxCodeId]),
    [["l1", "g1", "1", "12000", "ppn"], ["l2", "", "2", "5000", ""]],
  );
});

test("impor prakiraan memetakan SKU, mempertahankan presisi, dan menolak duplikat", async () => {
  const { forecastImportRows } = await import("../features/production/forecast-import.ts");
  const items = new Map([["FG", "item-fg"]]);
  assert.deepEqual(
    forecastImportRows('\uFEFFsku,periode,kuantitas,catatan\r\nFG,2027-01,12345678901234.123456,"Promo, ""Januari""\nlanjutan"\r\n', items),
    [{ itemId: "item-fg", period: "2027-01", forecastQty: "12345678901234.123456", notes: 'Promo, "Januari"\nlanjutan' }],
  );
  assert.throws(() => forecastImportRows("sku,periode,kuantitas\nFG,2027-01,10\nFG,2027-01,20", items), /sudah muncul/);
  assert.throws(() => forecastImportRows("sku,periode,kuantitas\nFG,2027-13,10", items), /YYYY-MM/);
  assert.throws(() => forecastImportRows('sku,periode,kuantitas\nFG,2027-01,"10', items), /belum ditutup/);
});

test("tanggal bisnis berganti saat tengah malam di Jakarta", async () => {
  const { today, currentMonthStart, showDate, displayDateValue } = await import("../lib/business-date.ts");
  assert.equal(showDate("2026-12-27"), "27-12-2026");
  assert.match(showDate("2026-12-26T17:30:00Z", true), /^27-12-2026 00[.:]30 WIB$/);
  assert.equal(displayDateValue("INV-2026-12-27"), "INV-2026-12-27");
  assert.equal(today(new Date("2026-12-26T17:30:00Z")), "2026-12-27");
  assert.equal(today(new Date("2026-12-31T16:59:59Z")), "2026-12-31");
  assert.equal(currentMonthStart(new Date("2026-12-31T17:00:00Z")), "2027-01-01");
});

test("impor meneruskan FormData tanpa menimpa boundary multipart", async (t) => {
  const body = new FormData();
  body.set("kind", "items");
  body.set("mode", "update");
  body.set("file", new File(["sku,name\nTEST-01,Nama uji"], "barang.csv", { type: "text/csv" }));
  t.mock.method(globalThis, "fetch", async (url, init) => {
    assert.equal(url, "/api/imports/preview");
    const request = new Request(new URL(url, "http://localhost"), init);
    assert.match(request.headers.get("content-type"), /^multipart\/form-data; boundary=/);
    const uploaded = await request.formData();
    assert.equal(uploaded.get("mode"), "update");
    assert.equal(await uploaded.get("file").text(), "sku,name\nTEST-01,Nama uji");
    return Response.json({ data: { status: "preview" } });
  });
  assert.deepEqual(await api("/imports/preview", { method: "POST", body }), { data: { status: "preview" } });
});

test("galat penutupan mempertahankan rincian checklist dan permintaan JSON", async (t) => {
  const details = { checks: [{ code: "NO_PENDING_DOCS", passed: false, pendingCount: 2 }] };
  t.mock.method(globalThis, "fetch", async (_url, init) => {
    assert.equal(init.headers.get("content-type"), "application/json");
    assert.deepEqual(JSON.parse(init.body), { reason: "Tutup bulan" });
    return Response.json({ error: { code: "conflict", message: "Masih ada dokumen tertunda.", details } }, { status: 409 });
  });
  await assert.rejects(
    api("/periods/periode-uji/lock", { method: "POST", body: JSON.stringify({ reason: "Tutup bulan" }) }),
    (error) => {
      assert.ok(error instanceof ApiError);
      assert.equal(error.status, 409);
      assert.deepEqual(error.details, details);
      return true;
    },
  );
});

test("satuan bulat menerima nol desimal di belakang dan menjaga presisi qty", () => {
  assert.equal(hasFractionalQuantity("9007199254740993.000000"), false);
  assert.equal(hasFractionalQuantity("9007199254740993.000001"), true);
  assert.equal(hasFractionalQuantity("-1.500000"), true);
});

test("penerimaan transfer menerapkan satuan dasar bulat pada jumlah dan alokasi batch", () => {
  const line = { id: "baris-uji", itemId: "barang-uji", uomId: "satuan-uji",
    baseQty: "5", receivedBaseQty: "0", resolvedBaseQty: "0" };
  const integerItems = new Set([line.itemId]);
  assert.throws(() => receivePayload([line], { [line.id]: "1,5" }, integerItems), /kuantitas bulat/);
  assert.equal(receivePayload([line], { [line.id]: "1,000000" }, integerItems)[0].receivedBaseQty, "1.000000");
  assert.equal(receivePayload([line], { [line.id]: "1,5" }, new Set())[0].receivedBaseQty, "1.5");
  const batchLine = { ...line, allocations: [{ batchNo: "BATCH-UJI" }, { batchNo: "BATCH-UJI-2" }] };
  assert.throws(() => receivePayload([batchLine], { [line.id + ":0"]: "1,5", [line.id + ":1"]: "0,5" }, integerItems), /kuantitas bulat/);
});

test("filter operator memvalidasi kolom, tanggal dan rentang angka desimal", async () => {
  const { parseRules, matchesListRules, compareListValues, apiListRules } = await import("../lib/list-filters.ts");
  const fields = [{ key: "name" }, { key: "total", kind: "number" }, { key: "dueDate", kind: "date" }, { key: "updatedAt", kind: "date" }];
  const rules = parseRules(JSON.stringify([
    { field: "name", op: "contains", value: "KOPI" },
    { field: "total", op: "between", value: "9007199254740993.00", valueTo: "9007199254740993.02" },
    { field: "dueDate", op: "is_empty" },
    { field: "dueDate", op: "eq", value: "2026-02-31" },
    { field: "total", op: "eq", value: "1e3" },
    { field: "accountId", op: "eq", value: "uji" },
  ]), fields);
  assert.equal(rules.length, 3);
  assert.equal(matchesListRules({ name: "Biji kopi", total: "9007199254740993.01", dueDate: null }, rules, fields), true);
  assert.equal(matchesListRules({ name: "Biji kopi", total: "9007199254740993.03" }, rules, fields), false);
  assert.equal(compareListValues("9007199254740993.01", "9007199254740993.02", "number"), -1);
  assert.deepEqual(parseRules("bukan JSON", fields), []);
  assert.deepEqual(apiListRules([{ field: "updatedAt", op: "eq", value: "2026-12-27" }]), [{
    field: "updatedAt", op: "between", value: "2026-12-27T00:00:00+07:00", valueTo: "2026-12-27T23:59:59.999999+07:00",
  }]);
});

async function loadComponentRenderer() {
  const { readFileSync } = await import("node:fs");
  const { createRequire } = await import("node:module");
  const { transformSync } = await import("next/dist/build/swc/index.js");
  const { createElement: h } = await import("react");
  const { renderToStaticMarkup } = await import("react-dom/server");
  const require = createRequire(import.meta.url);
  const loadComponent = (file, dependencies = {}) => {
    const source = readFileSync(new URL(file, import.meta.url), "utf8");
    const { code } = transformSync(source, {
      filename: file,
      jsc: {
        parser: { syntax: "typescript", tsx: true },
        transform: { react: { runtime: "automatic" } },
      },
      module: { type: "commonjs" },
    });
    const exports = {};
    new Function("require", "exports", code)((name) => dependencies[name] ?? require(name), exports);
    return exports;
  };
  return { h, renderToStaticMarkup, loadComponent };
}

test("menu dan kerangka detail merender navigasi, status, dan aksi yang tersedia", async () => {
  const { h, renderToStaticMarkup, loadComponent } = await loadComponentRenderer();
  const menu = loadComponent("../components/action-menu.tsx");
  const { DetailLayout, DetailSection } = loadComponent("../components/detail-layout.tsx", {
    "next/link": ({ children, ...props }) => h("a", props, children),
    "next/navigation": {},
    "./action-menu": menu,
    "./document-context": { DocumentContext: () => h("p", null, "Lampiran"), RelatedDocuments: () => h("p", null, "Dokumen terkait") },
    "./comments-panel": { CommentsPanel: () => h("p", null, "Komentar") },
    "@/lib/toast": { toast: () => {} },
    "@/components/toast": { Toast: () => null },
  });
  const props = {
    list: { label: "Barang", href: "/inventory/items" },
    title: "Kopi contoh",
    status: h("span", null, "Aktif"),
    identity: { entity: "item", id: "internal-only-id" },
  };
  const section = h(DetailSection, { title: "Informasi utama" }, h("p", null, "SKU-UJI"));
  const view = renderToStaticMarkup(h(DetailLayout, {
    ...props,
    actions: [false, h("button", { key: "copy" }, "Duplikat")],
    primary: h("button", null, "Simpan"),
    next: () => {},
  }, section));

  assert.match(view, /href="\/inventory\/items"/);
  assert.match(view, /<h1>Kopi contoh<\/h1>/);
  assert.match(view, /aria-label="Aksi"/);
  assert.match(view, /aria-label="Berikutnya"/);
  assert.match(view, /Terkait/);
  assert.match(view, /Informasi utama/);
  assert.match(view, /Komentar/);
  assert.match(view, /Lampiran/);
  assert.doesNotMatch(view, /internal-only-id|aria-label="Sebelumnya"/);

  const itemTabs = renderToStaticMarkup(h(DetailLayout, {
    ...props,
    formTabs: { labels: ["Rincian", "Persediaan", "Pembelian"], active: "Persediaan", onChange: () => {} },
  }, section));
  assert.equal((itemTabs.match(/role="tablist"/g) ?? []).length, 1);
  assert.equal((itemTabs.match(/>Rincian<\/button>/g) ?? []).length, 1);
  assert.match(itemTabs, /aria-selected="true">Persediaan/);
  assert.match(itemTabs, /role="tabpanel" aria-label="Persediaan"/);

  const draft = renderToStaticMarkup(h(DetailLayout, { ...props, editing: true, actions: [false] }, section));
  assert.doesNotMatch(draft, /aria-label="Aksi"|Lampiran|Komentar/);
});

test("tautan pencarian mengarah ke rincian yang sesuai dengan jenis data", async () => {
  const { documentHref, entityForEndpoint } = await import("../lib/document-links.ts");
  assert.equal(documentHref("employee", "uji/1"), "/hr/employees?document=uji%2F1");
  assert.equal(documentHref("vendor_bill", "uji/1"), "/purchasing/bills/uji%2F1");
  assert.equal(documentHref("journal_entry", "uji"), "/finance/journals?entry=uji");
  assert.equal(documentHref("tidak-dikenal", "uji"), undefined);
  assert.equal(entityForEndpoint("/sales-orders?status=draft"), "sales_order");
});

test("PO gap: reproduksi bug & kelengkapan frontend Purchase Order", async () => {
  const { readFileSync } = await import("node:fs");
  const workspace = readFileSync(new URL("../features/purchasing/workspace.tsx", import.meta.url), "utf8");
  const reviseDialog = readFileSync(new URL("../features/purchasing/revise-po-lines-dialog.tsx", import.meta.url), "utf8");
  const index = readFileSync(new URL("../features/purchasing/index.tsx", import.meta.url), "utf8");
  const model = readFileSync(new URL("../features/purchasing/model.ts", import.meta.url), "utf8");
  const { serverListFields } = await import("../lib/list-filters.ts");

  // PO-04 (B4): lookup harga terakhir harus meneruskan uomId via poLastPriceUrl agar harga dikonversi satuan.
  assert.match(workspace, /poLastPriceUrl\(header\.vendorId,/, "PO-04: lookup harga terakhir harus memakai poLastPriceUrl dengan uomId");

  // PO-05 (B5): dialog revisi tidak boleh memaku value={docLines[0]...} di DocumentForm, harus memakai RevisePOLinesDialog.
  assert.doesNotMatch(
    workspace,
    /title="Revisi baris PO"[\s\S]{0,600}name: "qty"[\s\S]{0,120}docLines\[0\]/,
    "PO-05: qty default revisi tidak boleh tetap memakai docLines[0]",
  );
  assert.match(workspace, /<RevisePOLinesDialog\b/, "PO-05: detail harus membuka dialog revisi");
  assert.match(reviseDialog, /function RevisePOLinesDialog\(/, "PO-05: harus memakai RevisePOLinesDialog stateful");

  // PO-12 (B6): payload revisi harus mempertahankan description, notes, warehouseId, dan neededDate via buildRevisePOLinesPayload.
  const reviseIdx = reviseDialog.indexOf("/revise-lines");
  assert.ok(reviseIdx > 0, "endpoint /revise-lines harus ada");
  const reviseChunk = reviseDialog.slice(Math.max(0, reviseIdx - 700), reviseIdx + 200);
  assert.match(reviseChunk, /buildRevisePOLinesPayload\(/, "PO-12/PO-30: revisi baris harus memakai buildRevisePOLinesPayload");
  for (const field of ["description", "notes", "warehouseId", "neededDate"]) {
    assert.ok(reviseChunk.includes(field), `PO-12/PO-30: revisi baris harus menyertakan ${field}`);
  }

  // PO-17: detail PO menunggu persetujuan harus menyediakan aksi Setujui / Kembalikan / Tolak.
  assert.match(workspace, /\/approvals\/\$\{encodeURIComponent/, "PO-17: detail PO harus memanggil API persetujuan");
  assert.match(workspace, /Setujui/, "PO-17: tombol Setujui harus tersedia di detail PO");
  assert.match(workspace, /Kembalikan/, "PO-17: tombol Kembalikan harus tersedia di detail PO");
  assert.match(workspace, /Tolak/, "PO-17: tombol Tolak harus tersedia di detail PO");

  // PO-20: tabel baris detail PO menampilkan diterima, ditagih, diretur, dan total.
  assert.match(workspace, /qtyReceived/, "PO-20: detail baris PO harus menampilkan qtyReceived");
  assert.match(workspace, /qtyBilled/, "PO-20: detail baris PO harus menampilkan qtyBilled");
  assert.match(workspace, /qtyReturned/, "PO-20: detail baris PO harus menampilkan qtyReturned");
  assert.match(workspace, /lineTotal/, "PO-20: detail baris PO harus menampilkan lineTotal");

  // PO-21 (B16): detail PO membaca termsText dari API.
  assert.match(workspace, /doc\.termsText/, "PO-21: detail PO harus membaca doc.termsText");

  // PO-22 (B17): tombol batal draft sudah ada untuk purchase-orders.
  assert.match(workspace, /status !== "draft" \|\| \["purchase-orders"/, "PO-22: draft PO bisa dibatalkan");

  // PO-23: filter daftar PO memuat status approved & cancelled, q, vendorId, dan neededDate.
  const poSection = index.slice(index.indexOf('"orders": listConfig'), index.indexOf('"receipts": listConfig'));
  assert.match(poSection, /value: "approved"/, "PO-23: filter status PO harus memuat approved");
  assert.match(poSection, /value: "cancelled"/, "PO-23: filter status PO harus memuat cancelled");
  assert.match(poSection, /key: "q"/, "PO-23: daftar PO harus punya filter cari q");
  assert.match(poSection, /key: "vendorId"/, "PO-23: daftar PO harus punya filter pemasok vendorId");
  assert.match(serverListFields["/purchase-orders"].filter, /\bneededDate\b/, "PO-30: filter daftar PO mendukung neededDate");
  assert.match(serverListFields["/purchase-orders"].sort, /\bneededDate\b/, "PO-30: sort daftar PO mendukung neededDate");

  // PO-24 & PO-30: header PO memuat neededDate; kolom baris PO memuat neededDate, warehouseId, description, notes.
  const poModel = model.slice(model.indexOf('"purchase-orders": {'), model.indexOf('"goods-receipts": {'));
  assert.match(poModel, /name: "neededDate"/, "PO-30: header PO harus memuat neededDate");
  assert.match(poModel, /key: "neededDate"/, "PO-30: kolom baris PO harus memuat neededDate");
  assert.match(poModel, /key: "warehouseId"/, "PO-24: kolom baris PO harus memuat warehouseId");
  assert.match(poModel, /key: "description"/, "PO-24: kolom baris PO harus memuat description");
  assert.match(poModel, /key: "notes"/, "PO-24: kolom baris PO harus memuat notes");

  // PO-32: konfirmasi pemasok tersedia di detail PO.
  assert.match(workspace, /\/vendor-confirmation/, "PO-32: detail PO harus memanggil /vendor-confirmation");
  assert.match(workspace, /vendorConfirmationNo/, "PO-32: detail PO menampilkan vendorConfirmationNo");

  // PO-33: ringkasan form PO menghitung pajak & total akhir (dan terbilang).
  assert.match(workspace, /calculateDocumentTotals/, "PO-33: form PO harus menghitung pajak & total akhir");
  assert.match(workspace, /formatTerbilangIdr/, "PO-33: form PO harus menampilkan terbilang");
});

test("PO gap helpers: poLastPriceUrl, revisi baris, kunci harga, tarif efektif, terbilang", async () => {
  const {
    poLastPriceUrl,
    isPOLineLockedForPrice,
    buildRevisePOLinesPayload,
    effectiveTaxRate,
    formatTerbilangIdr,
  } = await import("../lib/purchasing.ts");

  assert.equal(poLastPriceUrl("v-1", "i-1", "u-pcs"), "/purchase-orders/last-price?vendorId=v-1&itemId=i-1&uomId=u-pcs");
  assert.equal(poLastPriceUrl("v-1", "i-1"), "/purchase-orders/last-price?vendorId=v-1&itemId=i-1");

  const docLines = [
    {
      id: "l1", itemId: "i1", uomId: "pcs", qty: "10", qtyReceived: "4", qtyBilled: "0",
      unitPrice: "10000.00", discountPercent: "0", taxCodeId: "ppn",
      sourceLineId: "prl-1", warehouseId: "wh-1", description: "Desc 1", notes: "Note 1", neededDate: "2026-12-30",
    },
    {
      id: "l2", itemId: "i2", uomId: "dus", qty: "5", qtyReceived: "0", qtyBilled: "0",
      unitPrice: "50000.00", discountPercent: "5", taxCodeId: "",
      sourceLineId: "", warehouseId: "wh-2", description: "Desc 2", notes: "Note 2", neededDate: "2026-12-31",
    },
  ];
  assert.equal(isPOLineLockedForPrice(docLines[0]), true);
  assert.equal(isPOLineLockedForPrice(docLines[1]), false);

  // PO-05 + PO-12 + PO-06: ubah baris 2 tanpa menimpa baris 1, tetap kirim description/notes/warehouseId/neededDate.
  const rev2 = buildRevisePOLinesPayload(docLines, "l2", { qty: "7", unitPrice: "55000.00", description: "Desc 2 baru" });
  assert.equal(rev2[0].qty, "10");
  assert.equal(rev2[0].unitPrice, "10000.00");
  assert.equal(rev2[0].warehouseId, "wh-1");
  assert.equal(rev2[0].description, "Desc 1");
  assert.equal(rev2[0].notes, "Note 1");
  assert.equal(rev2[0].neededDate, "2026-12-30");
  assert.equal(rev2[1].qty, "7");
  assert.equal(rev2[1].unitPrice, "55000.00");
  assert.equal(rev2[1].description, "Desc 2 baru");
  assert.equal(rev2[1].notes, "Note 2");
  assert.equal(rev2[1].warehouseId, "wh-2");

  // PO-06: harga pada baris yang sudah diterima tetap terkunci.
  const rev1 = buildRevisePOLinesPayload(docLines, "l1", { qty: "12", unitPrice: "99999.00" });
  assert.equal(rev1[0].qty, "12");
  assert.equal(rev1[0].unitPrice, "10000.00");

  // Tarif pajak bertanggal efektif.
  const rates = [
    { ratePercent: "10", effectiveFrom: "2020-01-01", effectiveTo: "2022-03-31" },
    { ratePercent: "11", effectiveFrom: "2022-04-01", effectiveTo: null },
  ];
  assert.equal(effectiveTaxRate(rates, "2021-05-01"), "10");
  assert.equal(effectiveTaxRate(rates, "2026-12-27"), "11");
  assert.equal(effectiveTaxRate([], "2026-12-27"), "0");

  // Terbilang berbasis BigInt (tanpa float).
  assert.equal(formatTerbilangIdr("0.00"), "Nol rupiah");
  assert.equal(formatTerbilangIdr("150000.00"), "Seratus lima puluh ribu rupiah");
  assert.equal(formatTerbilangIdr("1250000.50"), "Satu juta dua ratus lima puluh ribu rupiah lima puluh sen");
});

test("riwayat dokumen menampilkan label Indonesia untuk aksi khusus dan aksi baru", () => {
  assert.equal(auditActionLabel("item_uoms_replace"), "Konversi satuan barang diperbarui");
  assert.equal(auditActionLabel("purchase_order_hold"), "Pesanan pembelian ditahan");
  assert.equal(auditActionLabel("sales_return_post"), "Diposting");
  assert.equal(auditActionLabel("example_unmapped"), "Aktivitas tercatat");
});

test("jadwal bayar PO memeriksa porsi empat desimal tepat 100 persen", () => {
  const line = { dueDate: "2027-01-07", portionPercent: "33,3333", description: "Angsuran" };
  assert.deepEqual(paymentSchedulePayload([]), []);
  assert.deepEqual(paymentSchedulePayload([line, line, { ...line, portionPercent: "33,3334" }]).map((part) => part.portionPercent),
    ["33.3333", "33.3333", "33.3334"]);
  assert.throws(() => paymentSchedulePayload([line, line, line]), /tepat 100/);
  assert.throws(() => paymentSchedulePayload([{ ...line, portionPercent: "100,0001" }]), /porsi/i);
  assert.throws(() => paymentSchedulePayload([{ ...line, dueDate: "" }]), /jatuh tempo/);
});

test("izin baru dari registri langsung tampil dalam kelompok dan pencarian", async () => {
  const { permissionGroups } = await import("../lib/rbac.ts");
  const feature = {
    key: "inventory_cycle:recount", module: "inventory", moduleLabel: "Persediaan",
    resource: "inventory_cycle", resourceLabel: "Hitung berkala", action: "recount", actionLabel: "Hitung ulang",
    label: "Meminta hitung ulang", description: "Meninjau selisih saat opname", sensitive: true,
  };
  const catalog = {
    modules: [{ key: "inventory", label: "Persediaan", resources: [
      { key: "inventory_cycle", label: "Hitung berkala", permissions: [feature] },
    ] }],
    permissions: [feature],
  };
  for (const query of ["", " PERSEDIAAN ", "selisih", "hitung berkala", "hitung ulang"]) {
    assert.deepEqual(permissionGroups(catalog, query), [{ key: "inventory", label: "Persediaan", permissions: [feature] }]);
  }
  assert.deepEqual(permissionGroups(catalog, "inventory_cycle:recount"), []);
  assert.deepEqual(permissionGroups(catalog, "akuntansi"), []);
});

test("pemilihan izin per kelompok mempertahankan batasan dan nominal desimal besar", async () => {
  const { preparePermissions, selectPermissions } = await import("../lib/rbac.ts");
  const key = "purchase_orders:approve";
  const current = new Map([[key, {
    branchIds: ["branch-2", "branch-1"], maxAmount: "999.999.999.999.999.999,91", ownOnly: true,
  }]]);
  const all = selectPermissions(current, [key, "purchase_orders:view"], true);
  assert.deepEqual(preparePermissions(all), [
    { key, constraints: { branchIds: ["branch-1", "branch-2"], maxAmount: "999999999999999999.91", ownOnly: true } },
    { key: "purchase_orders:view" },
  ]);
  const cleared = selectPermissions(all, [key], false);
  assert.deepEqual(preparePermissions(cleared), [{ key: "purchase_orders:view" }]);
  assert.deepEqual(preparePermissions(selectPermissions(cleared, [key], true, all)), preparePermissions(all));
  assert.throws(() => preparePermissions(new Map([[key, { maxAmount: "-1" }]])), /non-negatif/);
  assert.throws(() => preparePermissions(new Map([[key, { maxAmount: "1,234" }]])), /dua angka desimal/);
  assert.deepEqual(preparePermissions(new Map([[key, { maxAmount: "0,00" }]])), [{ key, constraints: { maxAmount: "0" } }]);
});

test("menu menggunakan izin efektif dan irisan cabang tiap izin dari sesi API", async () => {
  const { hasScreenPermission } = await import("../lib/rbac.ts");
  const user = {
    id: "sample", name: "Pengguna Uji", email: "uji@example.test",
    permissions: ["purchase_orders:view", "inventory:view"], branches: [], branchIds: ["branch-1"],
    permissionConstraints: { "purchase_orders:view": { branchIds: ["branch-2"] } },
  };
  assert.equal(hasScreenPermission(user, ["purchase_orders:view"]), false);
  assert.equal(hasScreenPermission(user, ["purchase_orders:view", "inventory:view"]), true);
  assert.equal(hasScreenPermission({ ...user, branchIds: ["branch-2"] }, ["purchase_orders:view"]), true);
  assert.equal(hasScreenPermission(user, ["not_registered:view"]), false);
});

test("waktu persetujuan PostgreSQL diformat tanpa menyentuh nomor surat lembur", async () => {
  const { showDate, displayDateValue } = await import("../lib/business-date.ts");
  assert.match(displayDateValue("2026-12-26 17:30:00.123456+00"), /^27-12-2026 00[.:]30 WIB$/);
  assert.equal(showDate("2026-12-26"), "26-12-2026");
  const instruction = "SPL-2026-12-001: Stok opname akhir tahun gudang Jakarta";
  assert.equal(displayDateValue(instruction), instruction);
});

test("ringkasan izin menampilkan batasan dengan label Indonesia tanpa ID atau kunci teknis", async () => {
  const { h, renderToStaticMarkup, loadComponent } = await loadComponentRenderer();
  const decimal = await import("../lib/decimal.ts");
  const { PermissionText } = loadComponent("../features/admin/permission-display.tsx", { "@/lib/decimal": decimal });
  const permission = {
    key: "purchase_orders:approve", label: "Menyetujui pesanan pembelian", sensitive: true,
    constraints: { branchIds: ["internal-only-id"], maxAmount: "999999999999999999.91", ownOnly: true, hideCost: true },
  };
  const summary = renderToStaticMarkup(h(PermissionText, {
    permission, branches: [{ id: "internal-only-id", name: "Cabang Uji" }],
  }));
  assert.match(summary, /Menyetujui pesanan pembelian sampai Rp 999\.999\.999\.999\.999\.999,91 di Cabang Uji/);
  assert.match(summary, /untuk data sendiri dengan harga pokok dan margin disembunyikan/);
  assert.match(summary, /Sensitif/);
  assert.doesNotMatch(summary, /internal-only-id|purchase_orders:approve/);

  const unknown = renderToStaticMarkup(h(PermissionText, {
    permission: { ...permission, label: permission.key, summary: permission.key },
  }));
  assert.match(unknown, /Izin tidak tersedia/);
  assert.doesNotMatch(unknown, /internal-only-id|purchase_orders:approve/);
});

test("isSalesRole hanya membatasi akun yang seluruh perannya sales", async () => {
  const { isSalesRole } = await import("../lib/api.ts");
  const base = { id: "u1", name: "Uji", email: "u1@example.test", permissions: ["purchase_orders:view"], branches: [], branchIds: [] };
  assert.equal(isSalesRole({ ...base, roles: [{ id: "r1", code: "sales", name: "Sales" }] }), true);
  assert.equal(isSalesRole({
    ...base,
    roles: [
      { id: "r1", code: "sales", name: "Sales" },
      { id: "r2", code: "pembelian", name: "Pembelian" },
    ],
  }), false);
  assert.equal(isSalesRole({ ...base, roles: [{ id: "r3", code: "pemilik", name: "Pemilik" }] }), false);
  assert.equal(isSalesRole({ ...base, roles: [] }), false);
});

test("formatBillOptionLabel menampilkan nomor internal, nomor tagihan pemasok, pemasok, dan sisa", async () => {
  const { formatBillOptionLabel } = await import("../lib/purchasing.ts");
  assert.equal(
    formatBillOptionLabel({
      number: "VB-JKT-2612-0001",
      vendorBillNo: "INV-SUP-99",
      vendorName: "PT Sumber Jaya",
      outstandingAmount: "85000.00",
    }),
    "VB-JKT-2612-0001 (INV-SUP-99) - PT Sumber Jaya · sisa 85.000,00",
  );
  assert.equal(
    formatBillOptionLabel({
      number: "VB-JKT-2612-0002",
      vendorBillNo: "VB-JKT-2612-0002",
      vendorName: "PT Maju",
      outstandingAmount: "0.00",
    }),
    "VB-JKT-2612-0002 - PT Maju · sisa 0,00",
  );
  assert.equal(
    formatBillOptionLabel({
      vendorBillNo: "INV-ONLY-1",
      vendorName: "CV Karya",
    }),
    "INV-ONLY-1 - CV Karya",
  );
});

test("Excel menyimpan angka persis, tanggal asli, dan teks yang di-escape", async () => {
  const { workbook } = await import("../lib/xlsx.ts");
  const bytes = workbook([{ label: "Tanggal" }, { label: "Qty", numeric: true }, { label: "Nama" }],
    [["2026-01-05", "120.000000", "A & <B>"], ["2026-01-06", "1234567890123456.78", "=1+1"]]);
  const text = new TextDecoder().decode(bytes);
  assert.equal(text.slice(0, 2), "PK");
  assert.match(text, /<v>46027<\/v>/);
  assert.match(text, /<v>120\.000000<\/v>/);
  assert.match(text, /A &amp; &lt;B&gt;/);
  assert.match(text, /t="inlineStr"><is><t xml:space="preserve">1234567890123456\.78/);
  assert.doesNotMatch(text, /<f>/);
});

test("estimasi PPN mengikuti faktor DPP efektif dan mempertahankan total harga", () => {
  const line = calculateLineAmounts({ qty: "100", price: "4100" });
  const rate = { taxRate: "12.0000", dppNumerator: 11, dppDenominator: 12 };
  assert.deepEqual(calculateDocumentTotals([{ ...line, ...rate }]), {
    subtotal: "410000.00", discount: "0.00", dpp: "375833.33", tax: "45100.00", total: "455100.00",
  });
  const inclusive = calculateLineAmounts({ qty: "1", price: "455100.00" });
  assert.deepEqual(calculateDocumentTotals([{ ...inclusive, ...rate, taxInclusive: true }]), {
    subtotal: "455100.00", discount: "0.00", dpp: "375833.33", tax: "45100.00", total: "455100.00",
  });
});

test("validasi diskon 0-100%, nominal tidak melebihi baris, dan total tidak negatif tanpa float", () => {
  assert.equal(validateDiscountPercent(""), null);
  assert.equal(validateDiscountPercent("0"), null);
  assert.equal(validateDiscountPercent("100"), null);
  assert.equal(validateDiscountPercent("12.5"), null);
  assert.match(validateDiscountPercent("-1") ?? "", /negatif/i);
  assert.match(validateDiscountPercent("100.01") ?? "", /100%/);
  assert.match(validateDiscountPercent("500") ?? "", /100%/);

  assert.equal(validateDiscountAmount("", "100000.00"), null);
  assert.equal(validateDiscountAmount("0", "100000.00"), null);
  assert.equal(validateDiscountAmount("100000.00", "100000.00"), null);
  assert.match(validateDiscountAmount("-100.00", "100000.00") ?? "", /negatif/i);
  assert.match(validateDiscountAmount("100000.01", "100000.00") ?? "", /melebihi/i);

  assert.equal(clampNonNegative("-50.00"), "0.00");
  assert.equal(clampNonNegative("0.00"), "0.00");
  assert.equal(clampNonNegative("123.45"), "123.45");

  assert.deepEqual(calculateLineAmounts({ qty: "10", price: "10000.00", discountPercent: "500" }), {
    gross: "100000.00", discount: "100000.00", net: "0.00",
  });
  assert.deepEqual(calculateLineAmounts({ qty: "10", price: "10000.00", discountPercent: "-20" }), {
    gross: "100000.00", discount: "0.00", net: "100000.00",
  });
  assert.deepEqual(calculateDocumentTotals([{ gross: "100000.00", discount: "500000.00", net: "-400000.00", taxRate: "11" }]), {
    subtotal: "100000.00", discount: "100000.00", dpp: "0.00", tax: "0.00", total: "0.00",
  });
});
