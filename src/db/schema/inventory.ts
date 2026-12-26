import {
  pgTable,
  text,
  boolean,
  integer,
  timestamp,
  date,
  numeric,
  jsonb,
  primaryKey,
  uniqueIndex,
  index,
  check,
} from "drizzle-orm/pg-core"
import { sql } from "drizzle-orm"
import { accountingPeriod, branch } from "./system"
import { item, party, uom, warehouse } from "./master"

// INV-10: Batch dan Kedaluwarsa
export const batch = pgTable(
  "batch",
  {
    id: text("id").primaryKey(),
    itemId: text("item_id")
      .notNull()
      .references(() => item.id, { onDelete: "restrict" }),
    batchCode: text("batch_code").notNull(),
    manufacturedDate: date("manufactured_date"),
    expiryDate: date("expiry_date"),
    supplierId: text("supplier_id").references(() => party.id, { onDelete: "set null" }),
    status: text("status").notNull().default("active"),
    notes: text("notes"),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("batch_item_code_uidx").on(t.itemId, t.batchCode),
    index("batch_expiry_idx").on(t.expiryDate),
    check("batch_status_chk", sql`${t.status} IN ('active', 'blocked', 'expired')`),
  ],
)

// INV-11: Nomor Seri (satu unit satu nomor)
export const serialNumber = pgTable(
  "serial_number",
  {
    id: text("id").primaryKey(),
    itemId: text("item_id")
      .notNull()
      .references(() => item.id, { onDelete: "restrict" }),
    serialCode: text("serial_code").notNull(),
    warehouseId: text("warehouse_id").references(() => warehouse.id, { onDelete: "restrict" }),
    batchId: text("batch_id").references(() => batch.id, { onDelete: "set null" }),
    status: text("status").notNull().default("in_stock"),
    sourceLineId: text("source_line_id"),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("serial_code_uidx").on(t.serialCode),
    index("serial_item_wh_idx").on(t.itemId, t.warehouseId),
    check(
      "serial_status_chk",
      sql`${t.status} IN ('in_stock', 'in_transit', 'issued', 'cancelled')`,
    ),
  ],
)

// INV-01: Stock Ledger (APPEND-ONLY — hanya INSERT & SELECT oleh role aplikasi)
export const stockLedger = pgTable(
  "stock_ledger",
  {
    id: text("id").primaryKey(),
    itemId: text("item_id")
      .notNull()
      .references(() => item.id, { onDelete: "restrict" }),
    warehouseId: text("warehouse_id")
      .notNull()
      .references(() => warehouse.id, { onDelete: "restrict" }),
    branchId: text("branch_id")
      .notNull()
      .references(() => branch.id, { onDelete: "restrict" }),
    postingDate: date("posting_date").notNull(),
    postingAt: timestamp("posting_at", { withTimezone: true }).notNull().defaultNow(),
    seq: integer("seq").notNull(),
    docType: text("doc_type").notNull(),
    docId: text("doc_id").notNull(),
    sourceLineId: text("source_line_id").notNull(),
    qtyDelta: numeric("qty_delta", { precision: 20, scale: 6 }).notNull(),
    unitCost: numeric("unit_cost", { precision: 20, scale: 6 }).notNull(),
    valueDelta: numeric("value_delta", { precision: 20, scale: 2 }).notNull(),
    batchId: text("batch_id").references(() => batch.id, { onDelete: "restrict" }),
    serialId: text("serial_id").references(() => serialNumber.id, { onDelete: "restrict" }),
    purpose: text("purpose").notNull().default("post"),
    reversesId: text("reverses_id"),
    createdBy: text("created_by").notNull(),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    index("stock_ledger_item_wh_idx").on(t.itemId, t.warehouseId, t.postingDate, t.seq),
    index("stock_ledger_doc_idx").on(t.docType, t.docId),
    index("stock_ledger_batch_idx").on(t.batchId),
    index("stock_ledger_serial_idx").on(t.serialId),
    index("stock_ledger_branch_idx").on(t.branchId),
  ],
)

// INV-01 / INV-02: Proyeksi Saldo Stok (bisa dibangun ulang dari stock_ledger)
export const stockBalance = pgTable(
  "stock_balance",
  {
    itemId: text("item_id")
      .notNull()
      .references(() => item.id, { onDelete: "restrict" }),
    warehouseId: text("warehouse_id")
      .notNull()
      .references(() => warehouse.id, { onDelete: "restrict" }),
    qty: numeric("qty", { precision: 20, scale: 6 }).notNull().default("0.000000"),
    value: numeric("value", { precision: 20, scale: 2 }).notNull().default("0.00"),
    reservedQty: numeric("reserved_qty", { precision: 20, scale: 6 }).notNull().default("0.000000"),
    lastPostingDate: date("last_posting_date"),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    primaryKey({ columns: [t.itemId, t.warehouseId] }),
    check("stock_balance_qty_non_neg", sql`${t.qty} >= 0`),
    check(
      "stock_balance_reserved_chk",
      sql`${t.reservedQty} >= 0 AND ${t.reservedQty} <= ${t.qty}`,
    ),
    check("stock_balance_zero_qty_zero_val", sql`${t.qty} > 0 OR ${t.value} = 0`),
  ],
)

// INV-10: Saldo per Batch & Gudang
export const stockBatchBalance = pgTable(
  "stock_batch_balance",
  {
    itemId: text("item_id")
      .notNull()
      .references(() => item.id, { onDelete: "restrict" }),
    warehouseId: text("warehouse_id")
      .notNull()
      .references(() => warehouse.id, { onDelete: "restrict" }),
    batchId: text("batch_id")
      .notNull()
      .references(() => batch.id, { onDelete: "restrict" }),
    qty: numeric("qty", { precision: 20, scale: 6 }).notNull().default("0.000000"),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    primaryKey({ columns: [t.itemId, t.warehouseId, t.batchId] }),
    check("stock_batch_balance_qty_non_neg", sql`${t.qty} >= 0`),
  ],
)

// INV-03 (Saldo Awal Stok), INV-04 (Penyesuaian), INV-06 (Stok Opname)
export const stockDocument = pgTable(
  "stock_document",
  {
    id: text("id").primaryKey(),
    docType: text("doc_type").notNull(),
    number: text("number"),
    branchId: text("branch_id")
      .notNull()
      .references(() => branch.id, { onDelete: "restrict" }),
    warehouseId: text("warehouse_id")
      .notNull()
      .references(() => warehouse.id, { onDelete: "restrict" }),
    docDate: date("doc_date").notNull(),
    postingDate: date("posting_date").notNull(),
    periodId: text("period_id").references(() => accountingPeriod.id, { onDelete: "restrict" }),
    status: text("status").notNull().default("draft"),
    version: integer("version").notNull().default(1),
    reason: text("reason"),
    blindCount: boolean("blind_count").notNull().default(false),
    journalEntryId: text("journal_entry_id"),
    reversalJournalEntryId: text("reversal_journal_entry_id"),
    cancelReason: text("cancel_reason"),
    notes: text("notes"),
    createdBy: text("created_by").notNull(),
    postedBy: text("posted_by"),
    postedAt: timestamp("posted_at", { withTimezone: true }),
    cancelledBy: text("cancelled_by"),
    cancelledAt: timestamp("cancelled_at", { withTimezone: true }),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("stock_document_number_uidx").on(t.number),
    index("stock_document_branch_idx").on(t.branchId),
    index("stock_document_type_idx").on(t.docType, t.status),
    check(
      "stock_document_type_chk",
      sql`${t.docType} IN ('OPENING_STOCK', 'STOCK_ADJUSTMENT', 'STOCK_COUNT')`,
    ),
    check(
      "stock_document_status_chk",
      sql`${t.status} IN ('draft', 'counting', 'reviewed', 'posted', 'cancelled')`,
    ),
  ],
)

export const stockDocumentLine = pgTable(
  "stock_document_line",
  {
    id: text("id").primaryKey(),
    docId: text("doc_id")
      .notNull()
      .references(() => stockDocument.id, { onDelete: "cascade" }),
    lineNo: integer("line_no").notNull(),
    itemId: text("item_id")
      .notNull()
      .references(() => item.id, { onDelete: "restrict" }),
    uomId: text("uom_id")
      .notNull()
      .references(() => uom.id, { onDelete: "restrict" }),
    conversionFactor: numeric("conversion_factor", { precision: 20, scale: 9 })
      .notNull()
      .default("1.000000000"),
    qty: numeric("qty", { precision: 20, scale: 6 }).notNull().default("0.000000"),
    baseQty: numeric("base_qty", { precision: 20, scale: 6 }).notNull().default("0.000000"),
    systemQty: numeric("system_qty", { precision: 20, scale: 6 }),
    countedQty: numeric("counted_qty", { precision: 20, scale: 6 }),
    unitCost: numeric("unit_cost", { precision: 20, scale: 6 }).notNull().default("0.000000"),
    totalValue: numeric("total_value", { precision: 20, scale: 2 }).notNull().default("0.00"),
    batchId: text("batch_id").references(() => batch.id, { onDelete: "set null" }),
    batchCode: text("batch_code"),
    expiryDate: date("expiry_date"),
    supplierId: text("supplier_id").references(() => party.id, { onDelete: "set null" }),
    serialCodesJson: jsonb("serial_codes_json").notNull().default([]),
    reason: text("reason"),
    notes: text("notes"),
  },
  (t) => [index("stock_document_line_doc_idx").on(t.docId)],
)

// INV-05: Transfer Dua Langkah (Kirim -> Dalam Perjalanan -> Terima)
export const stockTransfer = pgTable(
  "stock_transfer",
  {
    id: text("id").primaryKey(),
    number: text("number"),
    branchId: text("branch_id")
      .notNull()
      .references(() => branch.id, { onDelete: "restrict" }),
    fromWarehouseId: text("from_warehouse_id")
      .notNull()
      .references(() => warehouse.id, { onDelete: "restrict" }),
    transitWarehouseId: text("transit_warehouse_id")
      .notNull()
      .references(() => warehouse.id, { onDelete: "restrict" }),
    toWarehouseId: text("to_warehouse_id")
      .notNull()
      .references(() => warehouse.id, { onDelete: "restrict" }),
    docDate: date("doc_date").notNull(),
    dispatchDate: date("dispatch_date"),
    receiveDate: date("receive_date"),
    periodId: text("period_id").references(() => accountingPeriod.id, { onDelete: "restrict" }),
    status: text("status").notNull().default("draft"),
    version: integer("version").notNull().default(1),
    dispatchJournalId: text("dispatch_journal_id"),
    receiveJournalId: text("receive_journal_id"),
    cancelReason: text("cancel_reason"),
    notes: text("notes"),
    createdBy: text("created_by").notNull(),
    dispatchedBy: text("dispatched_by"),
    dispatchedAt: timestamp("dispatched_at", { withTimezone: true }),
    receivedBy: text("received_by"),
    receivedAt: timestamp("received_at", { withTimezone: true }),
    cancelledBy: text("cancelled_by"),
    cancelledAt: timestamp("cancelled_at", { withTimezone: true }),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("stock_transfer_number_uidx").on(t.number),
    index("stock_transfer_branch_idx").on(t.branchId),
    index("stock_transfer_status_idx").on(t.status),
    check(
      "stock_transfer_status_chk",
      sql`${t.status} IN ('draft', 'in_transit', 'partially_received', 'received', 'cancelled')`,
    ),
  ],
)

export const stockTransferLine = pgTable(
  "stock_transfer_line",
  {
    id: text("id").primaryKey(),
    transferId: text("transfer_id")
      .notNull()
      .references(() => stockTransfer.id, { onDelete: "cascade" }),
    lineNo: integer("line_no").notNull(),
    itemId: text("item_id")
      .notNull()
      .references(() => item.id, { onDelete: "restrict" }),
    uomId: text("uom_id")
      .notNull()
      .references(() => uom.id, { onDelete: "restrict" }),
    conversionFactor: numeric("conversion_factor", { precision: 20, scale: 9 })
      .notNull()
      .default("1.000000000"),
    qty: numeric("qty", { precision: 20, scale: 6 }).notNull(),
    baseQty: numeric("base_qty", { precision: 20, scale: 6 }).notNull(),
    receivedQty: numeric("received_qty", { precision: 20, scale: 6 }).notNull().default("0.000000"),
    discrepancyQty: numeric("discrepancy_qty", { precision: 20, scale: 6 })
      .notNull()
      .default("0.000000"),
    unitCost: numeric("unit_cost", { precision: 20, scale: 6 }).notNull().default("0.000000"),
    batchId: text("batch_id").references(() => batch.id, { onDelete: "set null" }),
    serialCodesJson: jsonb("serial_codes_json").notNull().default([]),
    notes: text("notes"),
  },
  (t) => [index("stock_transfer_line_transfer_idx").on(t.transferId)],
)

// ADM-11 / AC-16: Batch Impor CSV/Excel (anti dobel lewat fileHash)
export const importBatch = pgTable(
  "import_batch",
  {
    id: text("id").primaryKey(),
    entity: text("entity").notNull(),
    branchId: text("branch_id").references(() => branch.id, { onDelete: "restrict" }),
    fileName: text("file_name").notNull(),
    fileHash: text("file_hash").notNull(),
    status: text("status").notNull().default("previewed"),
    totalRows: integer("total_rows").notNull().default(0),
    validRows: integer("valid_rows").notNull().default(0),
    errorRows: integer("error_rows").notNull().default(0),
    previewJson: jsonb("preview_json").notNull().default([]),
    errorsJson: jsonb("errors_json").notNull().default([]),
    createdDocId: text("created_doc_id"),
    createdBy: text("created_by").notNull(),
    committedBy: text("committed_by"),
    committedAt: timestamp("committed_at", { withTimezone: true }),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("import_batch_entity_hash_uidx").on(t.entity, t.fileHash),
    index("import_batch_entity_idx").on(t.entity),
    check("import_batch_status_chk", sql`${t.status} IN ('previewed', 'committed', 'failed')`),
  ],
)
