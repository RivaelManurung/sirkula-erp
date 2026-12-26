import {
  pgTable,
  text,
  boolean,
  integer,
  timestamp,
  date,
  numeric,
  uniqueIndex,
  index,
  check,
} from "drizzle-orm/pg-core"
import { sql } from "drizzle-orm"
import { accountingPeriod, branch } from "./system"
import { dimension, party } from "./master"

// MD-08: Bagan Akun (COA)
export const account = pgTable(
  "account",
  {
    id: text("id").primaryKey(),
    code: text("code").notNull(),
    name: text("name").notNull(),
    type: text("type").notNull(),
    parentId: text("parent_id"),
    isGroup: boolean("is_group").notNull().default(false),
    isControl: boolean("is_control").notNull().default(false),
    controlType: text("control_type"),
    normalBalance: text("normal_balance").notNull().default("debit"),
    active: boolean("active").notNull().default(true),
    verified: boolean("verified").notNull().default(false),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("account_code_uidx").on(t.code),
    index("account_type_idx").on(t.type),
    check(
      "account_type_chk",
      sql`${t.type} IN ('asset', 'liability', 'equity', 'revenue', 'expense')`,
    ),
    check("account_normal_chk", sql`${t.normalBalance} IN ('debit', 'credit')`),
    check(
      "account_control_type_chk",
      sql`${t.controlType} IS NULL OR ${t.controlType} IN ('inventory', 'receivable', 'payable', 'grni', 'tax')`,
    ),
  ],
)

// MD-09: Pemetaan Akun Default
export const accountMapping = pgTable(
  "account_mapping",
  {
    id: text("id").primaryKey(),
    key: text("key").notNull(),
    label: text("label").notNull(),
    accountId: text("account_id")
      .notNull()
      .references(() => account.id, { onDelete: "restrict" }),
    description: text("description"),
    verified: boolean("verified").notNull().default(false),
    updatedBy: text("updated_by"),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [uniqueIndex("account_mapping_key_uidx").on(t.key)],
)

// FIN-02 / FIN-04: Draft Jurnal Umum & Saldo Awal (mutable sampai posting)
export const journalDraft = pgTable(
  "journal_draft",
  {
    id: text("id").primaryKey(),
    docType: text("doc_type").notNull().default("JOURNAL"),
    number: text("number"),
    branchId: text("branch_id")
      .notNull()
      .references(() => branch.id, { onDelete: "restrict" }),
    docDate: date("doc_date").notNull(),
    postingDate: date("posting_date").notNull(),
    periodId: text("period_id").references(() => accountingPeriod.id, { onDelete: "restrict" }),
    status: text("status").notNull().default("draft"),
    version: integer("version").notNull().default(1),
    description: text("description").notNull(),
    journalEntryId: text("journal_entry_id"),
    reversalEntryId: text("reversal_entry_id"),
    cancelReason: text("cancel_reason"),
    createdBy: text("created_by").notNull(),
    postedBy: text("posted_by"),
    postedAt: timestamp("posted_at", { withTimezone: true }),
    cancelledBy: text("cancelled_by"),
    cancelledAt: timestamp("cancelled_at", { withTimezone: true }),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("journal_draft_number_uidx").on(t.number),
    index("journal_draft_branch_idx").on(t.branchId),
    index("journal_draft_status_idx").on(t.status),
    check("journal_draft_status_chk", sql`${t.status} IN ('draft', 'posted', 'cancelled')`),
    check("journal_draft_type_chk", sql`${t.docType} IN ('JOURNAL', 'OPENING_BALANCE')`),
  ],
)

export const journalDraftLine = pgTable(
  "journal_draft_line",
  {
    id: text("id").primaryKey(),
    draftId: text("draft_id")
      .notNull()
      .references(() => journalDraft.id, { onDelete: "cascade" }),
    lineNo: integer("line_no").notNull(),
    accountId: text("account_id")
      .notNull()
      .references(() => account.id, { onDelete: "restrict" }),
    branchId: text("branch_id")
      .notNull()
      .references(() => branch.id, { onDelete: "restrict" }),
    partyId: text("party_id").references(() => party.id, { onDelete: "restrict" }),
    departmentId: text("department_id").references(() => dimension.id, { onDelete: "set null" }),
    projectId: text("project_id").references(() => dimension.id, { onDelete: "set null" }),
    description: text("description"),
    debit: numeric("debit", { precision: 20, scale: 2 }).notNull().default("0.00"),
    credit: numeric("credit", { precision: 20, scale: 2 }).notNull().default("0.00"),
  },
  (t) => [
    index("journal_draft_line_draft_idx").on(t.draftId),
    check(
      "journal_draft_line_chk",
      sql`${t.debit} >= 0 AND ${t.credit} >= 0 AND (${t.debit} = 0) <> (${t.credit} = 0)`,
    ),
  ],
)

// FIN-01: Buku Besar (APPEND-ONLY — hanya INSERT & SELECT oleh role aplikasi)
export const journalEntry = pgTable(
  "journal_entry",
  {
    id: text("id").primaryKey(),
    number: text("number").notNull(),
    branchId: text("branch_id")
      .notNull()
      .references(() => branch.id, { onDelete: "restrict" }),
    postingDate: date("posting_date").notNull(),
    periodId: text("period_id")
      .notNull()
      .references(() => accountingPeriod.id, { onDelete: "restrict" }),
    sourceType: text("source_type").notNull(),
    sourceId: text("source_id").notNull(),
    purpose: text("purpose").notNull(),
    description: text("description").notNull(),
    reversesId: text("reverses_id"),
    createdBy: text("created_by").notNull(),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("journal_entry_number_uidx").on(t.number),
    uniqueIndex("journal_entry_source_uidx").on(t.sourceType, t.sourceId, t.purpose),
    index("journal_entry_posting_date_idx").on(t.postingDate),
    index("journal_entry_branch_idx").on(t.branchId),
    index("journal_entry_reverses_idx").on(t.reversesId),
  ],
)

// FIN-01: Baris Jurnal (APPEND-ONLY — trigger deferred memastikan SUM(debit)=SUM(credit))
export const journalLine = pgTable(
  "journal_line",
  {
    id: text("id").primaryKey(),
    entryId: text("entry_id")
      .notNull()
      .references(() => journalEntry.id, { onDelete: "restrict" }),
    lineNo: integer("line_no").notNull(),
    accountId: text("account_id")
      .notNull()
      .references(() => account.id, { onDelete: "restrict" }),
    branchId: text("branch_id")
      .notNull()
      .references(() => branch.id, { onDelete: "restrict" }),
    partyId: text("party_id").references(() => party.id, { onDelete: "restrict" }),
    departmentId: text("department_id").references(() => dimension.id, { onDelete: "restrict" }),
    projectId: text("project_id").references(() => dimension.id, { onDelete: "restrict" }),
    currency: text("currency").notNull().default("IDR"),
    exchangeRate: numeric("exchange_rate", { precision: 20, scale: 8 })
      .notNull()
      .default("1.00000000"),
    amountCurrency: numeric("amount_currency", { precision: 20, scale: 2 }).notNull(),
    debit: numeric("debit", { precision: 20, scale: 2 }).notNull().default("0.00"),
    credit: numeric("credit", { precision: 20, scale: 2 }).notNull().default("0.00"),
    description: text("description"),
  },
  (t) => [
    index("journal_line_entry_idx").on(t.entryId),
    index("journal_line_account_idx").on(t.accountId),
    index("journal_line_branch_idx").on(t.branchId),
    check(
      "journal_line_balance_chk",
      sql`${t.debit} >= 0 AND ${t.credit} >= 0 AND (${t.debit} = 0) <> (${t.credit} = 0)`,
    ),
  ],
)

// FIN-04: Saldo Awal Piutang/Utang Terbuka per Dokumen
export const openingArAp = pgTable(
  "opening_ar_ap",
  {
    id: text("id").primaryKey(),
    type: text("type").notNull(),
    partyId: text("party_id")
      .notNull()
      .references(() => party.id, { onDelete: "restrict" }),
    branchId: text("branch_id")
      .notNull()
      .references(() => branch.id, { onDelete: "restrict" }),
    docNumber: text("doc_number").notNull(),
    docDate: date("doc_date").notNull(),
    dueDate: date("due_date").notNull(),
    amount: numeric("amount", { precision: 20, scale: 2 }).notNull(),
    remainingAmount: numeric("remaining_amount", { precision: 20, scale: 2 }).notNull(),
    journalEntryId: text("journal_entry_id").references(() => journalEntry.id, {
      onDelete: "restrict",
    }),
    status: text("status").notNull().default("open"),
    createdBy: text("created_by").notNull(),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("opening_ar_ap_doc_uidx").on(t.type, t.partyId, t.docNumber),
    index("opening_ar_ap_branch_idx").on(t.branchId),
    check("opening_ar_ap_type_chk", sql`${t.type} IN ('receivable', 'payable')`),
    check("opening_ar_ap_amt_pos", sql`${t.amount} > 0 AND ${t.remainingAmount} >= 0`),
  ],
)
