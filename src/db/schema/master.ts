import {
  pgTable,
  text,
  boolean,
  integer,
  timestamp,
  date,
  numeric,
  jsonb,
  uniqueIndex,
  index,
  check,
} from "drizzle-orm/pg-core"
import { sql } from "drizzle-orm"
import { branch } from "./system"

// MD-02: Gudang
export const warehouse = pgTable(
  "warehouse",
  {
    id: text("id").primaryKey(),
    code: text("code").notNull(),
    name: text("name").notNull(),
    branchId: text("branch_id")
      .notNull()
      .references(() => branch.id, { onDelete: "restrict" }),
    type: text("type").notNull().default("biasa"),
    address: text("address"),
    active: boolean("active").notNull().default(true),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("warehouse_code_uidx").on(t.code),
    index("warehouse_branch_idx").on(t.branchId),
    check("warehouse_type_chk", sql`${t.type} IN ('biasa', 'transit', 'karantina')`),
  ],
)

// MD-04: Satuan
export const uom = pgTable(
  "uom",
  {
    id: text("id").primaryKey(),
    code: text("code").notNull(),
    name: text("name").notNull(),
    active: boolean("active").notNull().default(true),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [uniqueIndex("uom_code_uidx").on(t.code)],
)

// MD-03: Kategori Barang (dengan pemetaan akun opsional MD-09)
export const itemCategory = pgTable(
  "item_category",
  {
    id: text("id").primaryKey(),
    code: text("code").notNull(),
    name: text("name").notNull(),
    inventoryAccountId: text("inventory_account_id"),
    cogsAccountId: text("cogs_account_id"),
    salesAccountId: text("sales_account_id"),
    active: boolean("active").notNull().default(true),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [uniqueIndex("item_category_code_uidx").on(t.code)],
)

// MD-10: Kode Pajak
export const taxCode = pgTable(
  "tax_code",
  {
    id: text("id").primaryKey(),
    code: text("code").notNull(),
    name: text("name").notNull(),
    taxType: text("tax_type").notNull().default("ppn"),
    outputAccountId: text("output_account_id"),
    inputAccountId: text("input_account_id"),
    active: boolean("active").notNull().default(true),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("tax_code_code_uidx").on(t.code),
    check("tax_code_type_chk", sql`${t.taxType} IN ('ppn', 'pph')`),
  ],
)

// MD-10 / TAX-01: Tarif pajak bertanggal efektif (tidak di kode)
export const taxRate = pgTable(
  "tax_rate",
  {
    id: text("id").primaryKey(),
    taxCodeId: text("tax_code_id")
      .notNull()
      .references(() => taxCode.id, { onDelete: "cascade" }),
    ratePercent: numeric("rate_percent", { precision: 10, scale: 4 }).notNull(),
    dppNumerator: numeric("dpp_numerator", { precision: 10, scale: 4 }).notNull().default("1"),
    dppDenominator: numeric("dpp_denominator", { precision: 10, scale: 4 }).notNull().default("1"),
    effectiveFrom: date("effective_from").notNull(),
    effectiveTo: date("effective_to"),
    legalBasis: text("legal_basis"),
    verified: boolean("verified").notNull().default(false),
    note: text("note"),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    index("tax_rate_code_eff_idx").on(t.taxCodeId, t.effectiveFrom),
    check("tax_rate_denom_pos", sql`${t.dppDenominator} > 0`),
    check("tax_rate_non_neg", sql`${t.ratePercent} >= 0`),
  ],
)

// MD-03: Barang dan Jasa
export const item = pgTable(
  "item",
  {
    id: text("id").primaryKey(),
    sku: text("sku").notNull(),
    name: text("name").notNull(),
    categoryId: text("category_id").references(() => itemCategory.id, { onDelete: "restrict" }),
    type: text("type").notNull().default("stok"),
    baseUomId: text("base_uom_id")
      .notNull()
      .references(() => uom.id, { onDelete: "restrict" }),
    trackingMode: text("tracking_mode").notNull().default("none"),
    taxCodeId: text("tax_code_id").references(() => taxCode.id, { onDelete: "set null" }),
    minStock: numeric("min_stock", { precision: 20, scale: 6 }).notNull().default("0.000000"),
    description: text("description"),
    baseUomLocked: boolean("base_uom_locked").notNull().default(false),
    active: boolean("active").notNull().default(true),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("item_sku_uidx").on(t.sku),
    index("item_category_idx").on(t.categoryId),
    check("item_type_chk", sql`${t.type} IN ('stok', 'jasa')`),
    check("item_tracking_chk", sql`${t.trackingMode} IN ('none', 'batch', 'serial')`),
    check("item_min_stock_non_neg", sql`${t.minStock} >= 0`),
  ],
)

// MD-04: Konversi Satuan per Barang
export const itemUom = pgTable(
  "item_uom",
  {
    id: text("id").primaryKey(),
    itemId: text("item_id")
      .notNull()
      .references(() => item.id, { onDelete: "cascade" }),
    uomId: text("uom_id")
      .notNull()
      .references(() => uom.id, { onDelete: "restrict" }),
    conversionFactor: numeric("conversion_factor", { precision: 20, scale: 9 }).notNull(),
    isBase: boolean("is_base").notNull().default(false),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("item_uom_uidx").on(t.itemId, t.uomId),
    check("item_uom_factor_pos", sql`${t.conversionFactor} > 0`),
  ],
)

// MD-05: Barcode per Barang/Satuan
export const itemBarcode = pgTable(
  "item_barcode",
  {
    id: text("id").primaryKey(),
    itemId: text("item_id")
      .notNull()
      .references(() => item.id, { onDelete: "cascade" }),
    uomId: text("uom_id")
      .notNull()
      .references(() => uom.id, { onDelete: "restrict" }),
    barcode: text("barcode").notNull(),
    isPrimary: boolean("is_primary").notNull().default(false),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("item_barcode_uidx").on(t.barcode),
    index("item_barcode_item_idx").on(t.itemId),
  ],
)

// MD-07: Termin Pembayaran
export const paymentTerm = pgTable(
  "payment_term",
  {
    id: text("id").primaryKey(),
    code: text("code").notNull(),
    name: text("name").notNull(),
    days: integer("days").notNull().default(0),
    installmentsJson: jsonb("installments_json").notNull().default([]),
    active: boolean("active").notNull().default(true),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("payment_term_code_uidx").on(t.code),
    check("payment_term_days_non_neg", sql`${t.days} >= 0`),
  ],
)

// MD-06: Kontak (Pelanggan/Pemasok)
export const party = pgTable(
  "party",
  {
    id: text("id").primaryKey(),
    code: text("code").notNull(),
    name: text("name").notNull(),
    type: text("type").notNull().default("customer"),
    npwp: text("npwp"),
    nik: text("nik"),
    nitku: text("nitku"),
    taxAddress: text("tax_address"),
    email: text("email"),
    phone: text("phone"),
    paymentTermId: text("payment_term_id").references(() => paymentTerm.id, {
      onDelete: "set null",
    }),
    creditLimit: numeric("credit_limit", { precision: 20, scale: 2 }).notNull().default("0.00"),
    receivableAccountId: text("receivable_account_id"),
    payableAccountId: text("payable_account_id"),
    active: boolean("active").notNull().default(true),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("party_code_uidx").on(t.code),
    index("party_type_idx").on(t.type),
    check("party_type_chk", sql`${t.type} IN ('customer', 'supplier', 'both')`),
    check("party_credit_limit_non_neg", sql`${t.creditLimit} >= 0`),
  ],
)

export const partyAddress = pgTable(
  "party_address",
  {
    id: text("id").primaryKey(),
    partyId: text("party_id")
      .notNull()
      .references(() => party.id, { onDelete: "cascade" }),
    label: text("label").notNull(),
    address: text("address").notNull(),
    city: text("city"),
    postalCode: text("postal_code"),
    isDefaultShipping: boolean("is_default_shipping").notNull().default(false),
    isDefaultBilling: boolean("is_default_billing").notNull().default(false),
  },
  (t) => [index("party_address_party_idx").on(t.partyId)],
)

export const partyContact = pgTable(
  "party_contact",
  {
    id: text("id").primaryKey(),
    partyId: text("party_id")
      .notNull()
      .references(() => party.id, { onDelete: "cascade" }),
    name: text("name").notNull(),
    role: text("role"),
    phone: text("phone"),
    email: text("email"),
    isPrimary: boolean("is_primary").notNull().default(false),
  },
  (t) => [index("party_contact_party_idx").on(t.partyId)],
)

// MD-11: Dimensi (Departemen, Proyek)
export const dimension = pgTable(
  "dimension",
  {
    id: text("id").primaryKey(),
    type: text("type").notNull(),
    code: text("code").notNull(),
    name: text("name").notNull(),
    active: boolean("active").notNull().default(true),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("dimension_type_code_uidx").on(t.type, t.code),
    check("dimension_type_chk", sql`${t.type} IN ('department', 'project')`),
  ],
)

// DOC-01: Lampiran file pada dokumen/master
export const attachment = pgTable(
  "attachment",
  {
    id: text("id").primaryKey(),
    entity: text("entity").notNull(),
    entityId: text("entity_id").notNull(),
    branchId: text("branch_id").references(() => branch.id, { onDelete: "restrict" }),
    fileName: text("file_name").notNull(),
    storageKey: text("storage_key").notNull(),
    mimeType: text("mime_type").notNull(),
    sizeBytes: numeric("size_bytes", { precision: 20, scale: 0 }).notNull(),
    sha256: text("sha256").notNull(),
    uploadedBy: text("uploaded_by").notNull(),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    index("attachment_entity_idx").on(t.entity, t.entityId),
    index("attachment_branch_idx").on(t.branchId),
  ],
)
