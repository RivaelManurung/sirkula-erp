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

export const company = pgTable("company", {
  id: text("id").primaryKey(),
  name: text("name").notNull(),
  legalName: text("legal_name").notNull(),
  npwp: text("npwp"),
  isPkp: boolean("is_pkp").notNull().default(true),
  taxRegime: text("tax_regime").notNull().default("umum"),
  address: text("address"),
  phone: text("phone"),
  email: text("email"),
  logoUrl: text("logo_url"),
  letterhead: text("letterhead"),
  baseCurrency: text("base_currency").notNull().default("IDR"),
  fiscalYearStartMonth: integer("fiscal_year_start_month").notNull().default(1),
  updatedBy: text("updated_by"),
  updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
})

export const branch = pgTable(
  "branch",
  {
    id: text("id").primaryKey(),
    code: text("code").notNull(),
    name: text("name").notNull(),
    address: text("address"),
    phone: text("phone"),
    nitku: text("nitku"),
    docSeries: text("doc_series").notNull(),
    defaultWarehouseId: text("default_warehouse_id"),
    active: boolean("active").notNull().default(true),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [uniqueIndex("branch_code_uidx").on(t.code)],
)

export const user = pgTable(
  "user",
  {
    id: text("id").primaryKey(),
    name: text("name").notNull(),
    email: text("email").notNull(),
    emailVerified: boolean("email_verified").notNull().default(false),
    image: text("image"),
    active: boolean("active").notNull().default(true),
    failedLoginAttempts: integer("failed_login_attempts").notNull().default(0),
    lockedUntil: timestamp("locked_until", { withTimezone: true }),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [uniqueIndex("user_email_uidx").on(t.email)],
)

export const session = pgTable(
  "session",
  {
    id: text("id").primaryKey(),
    expiresAt: timestamp("expires_at", { withTimezone: true }).notNull(),
    token: text("token").notNull(),
    ipAddress: text("ip_address"),
    userAgent: text("user_agent"),
    userId: text("user_id")
      .notNull()
      .references(() => user.id, { onDelete: "cascade" }),
    revokedAt: timestamp("revoked_at", { withTimezone: true }),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("session_token_uidx").on(t.token),
    index("session_user_id_idx").on(t.userId),
  ],
)

export const authAccount = pgTable(
  "auth_account",
  {
    id: text("id").primaryKey(),
    accountId: text("account_id").notNull(),
    providerId: text("provider_id").notNull(),
    userId: text("user_id")
      .notNull()
      .references(() => user.id, { onDelete: "cascade" }),
    accessToken: text("access_token"),
    refreshToken: text("refresh_token"),
    idToken: text("id_token"),
    accessTokenExpiresAt: timestamp("access_token_expires_at", { withTimezone: true }),
    refreshTokenExpiresAt: timestamp("refresh_token_expires_at", { withTimezone: true }),
    scope: text("scope"),
    password: text("password"),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [index("auth_account_user_id_idx").on(t.userId)],
)

export const verification = pgTable("verification", {
  id: text("id").primaryKey(),
  identifier: text("identifier").notNull(),
  value: text("value").notNull(),
  expiresAt: timestamp("expires_at", { withTimezone: true }).notNull(),
  createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
  updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
})

export const role = pgTable(
  "role",
  {
    id: text("id").primaryKey(),
    code: text("code").notNull(),
    name: text("name").notNull(),
    description: text("description"),
    isSystem: boolean("is_system").notNull().default(false),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [uniqueIndex("role_code_uidx").on(t.code)],
)

export const rolePermission = pgTable(
  "role_permission",
  {
    id: text("id").primaryKey(),
    roleId: text("role_id")
      .notNull()
      .references(() => role.id, { onDelete: "cascade" }),
    resource: text("resource").notNull(),
    action: text("action").notNull(),
  },
  (t) => [
    uniqueIndex("role_perm_uidx").on(t.roleId, t.resource, t.action),
    index("role_perm_role_idx").on(t.roleId),
  ],
)

export const userRole = pgTable(
  "user_role",
  {
    userId: text("user_id")
      .notNull()
      .references(() => user.id, { onDelete: "cascade" }),
    roleId: text("role_id")
      .notNull()
      .references(() => role.id, { onDelete: "cascade" }),
    assignedBy: text("assigned_by"),
    assignedAt: timestamp("assigned_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [primaryKey({ columns: [t.userId, t.roleId] })],
)

export const userBranch = pgTable(
  "user_branch",
  {
    userId: text("user_id")
      .notNull()
      .references(() => user.id, { onDelete: "cascade" }),
    branchId: text("branch_id")
      .notNull()
      .references(() => branch.id, { onDelete: "cascade" }),
    assignedBy: text("assigned_by"),
    assignedAt: timestamp("assigned_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [primaryKey({ columns: [t.userId, t.branchId] })],
)

export const auditLog = pgTable(
  "audit_log",
  {
    id: text("id").primaryKey(),
    at: timestamp("at", { withTimezone: true }).notNull().defaultNow(),
    actorId: text("actor_id"),
    actorEmail: text("actor_email"),
    action: text("action").notNull(),
    entity: text("entity").notNull(),
    entityId: text("entity_id"),
    branchId: text("branch_id"),
    before: jsonb("before"),
    after: jsonb("after"),
    reason: text("reason"),
    requestId: text("request_id"),
    ip: text("ip"),
  },
  (t) => [
    index("audit_log_at_idx").on(t.at),
    index("audit_log_entity_idx").on(t.entity, t.entityId),
    index("audit_log_branch_idx").on(t.branchId),
    index("audit_log_actor_idx").on(t.actorId),
  ],
)

export const docCounter = pgTable(
  "doc_counter",
  {
    id: text("id").primaryKey(),
    docType: text("doc_type").notNull(),
    branchId: text("branch_id")
      .notNull()
      .references(() => branch.id, { onDelete: "restrict" }),
    period: text("period").notNull(),
    prefix: text("prefix").notNull(),
    nextSeq: integer("next_seq").notNull().default(1),
    padding: integer("padding").notNull().default(4),
    format: text("format").notNull().default("{PREFIX}-{SERIES}-{PERIOD}-{SEQ}"),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("doc_counter_uidx").on(t.docType, t.branchId, t.period),
    check("doc_counter_seq_positive", sql`${t.nextSeq} >= 1`),
  ],
)

export const idempotencyKey = pgTable(
  "idempotency_key",
  {
    key: text("key").primaryKey(),
    scope: text("scope").notNull(),
    actorId: text("actor_id"),
    requestHash: text("request_hash").notNull(),
    status: text("status").notNull().default("processing"),
    responseCode: integer("response_code"),
    responseBody: jsonb("response_body"),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    expiresAt: timestamp("expires_at", { withTimezone: true }),
  },
  (t) => [index("idempotency_scope_idx").on(t.scope)],
)

export const accountingPeriod = pgTable(
  "accounting_period",
  {
    id: text("id").primaryKey(),
    code: text("code").notNull(),
    name: text("name").notNull(),
    startDate: date("start_date").notNull(),
    endDate: date("end_date").notNull(),
    status: text("status").notNull().default("open"),
    lockedAt: timestamp("locked_at", { withTimezone: true }),
    lockedBy: text("locked_by"),
    reopenedAt: timestamp("reopened_at", { withTimezone: true }),
    reopenedBy: text("reopened_by"),
    reopenReason: text("reopen_reason"),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("accounting_period_code_uidx").on(t.code),
    check("accounting_period_dates", sql`${t.endDate} >= ${t.startDate}`),
    check("accounting_period_status", sql`${t.status} IN ('open', 'locked')`),
  ],
)

export const docRecord = pgTable(
  "doc_record",
  {
    id: text("id").primaryKey(),
    docType: text("doc_type").notNull(),
    number: text("number"),
    branchId: text("branch_id")
      .notNull()
      .references(() => branch.id, { onDelete: "restrict" }),
    docDate: date("doc_date").notNull(),
    postingDate: date("posting_date").notNull(),
    periodId: text("period_id").references(() => accountingPeriod.id, { onDelete: "restrict" }),
    status: text("status").notNull().default("draft"),
    version: integer("version").notNull().default(1),
    currency: text("currency").notNull().default("IDR"),
    exchangeRate: numeric("exchange_rate", { precision: 20, scale: 8 })
      .notNull()
      .default("1.00000000"),
    totalAmount: numeric("total_amount", { precision: 20, scale: 2 })
      .notNull()
      .default("0.00"),
    notes: text("notes"),
    cancelReason: text("cancel_reason"),
    amendedFromId: text("amended_from_id"),
    createdBy: text("created_by").notNull(),
    approvedBy: text("approved_by"),
    approvedAt: timestamp("approved_at", { withTimezone: true }),
    postedBy: text("posted_by"),
    postedAt: timestamp("posted_at", { withTimezone: true }),
    cancelledBy: text("cancelled_by"),
    cancelledAt: timestamp("cancelled_at", { withTimezone: true }),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("doc_record_number_uidx").on(t.number),
    index("doc_record_branch_idx").on(t.branchId),
    index("doc_record_status_idx").on(t.status),
    check(
      "doc_record_status_chk",
      sql`${t.status} IN ('draft', 'pending_approval', 'approved', 'posted', 'cancelled')`,
    ),
    check("doc_record_version_chk", sql`${t.version} >= 1`),
  ],
)

export const docLedgerEvent = pgTable(
  "doc_ledger_event",
  {
    id: text("id").primaryKey(),
    docId: text("doc_id")
      .notNull()
      .references(() => docRecord.id, { onDelete: "restrict" }),
    docType: text("doc_type").notNull(),
    branchId: text("branch_id")
      .notNull()
      .references(() => branch.id, { onDelete: "restrict" }),
    postingDate: date("posting_date").notNull(),
    periodId: text("period_id")
      .notNull()
      .references(() => accountingPeriod.id, { onDelete: "restrict" }),
    purpose: text("purpose").notNull(),
    debit: numeric("debit", { precision: 20, scale: 2 }).notNull(),
    credit: numeric("credit", { precision: 20, scale: 2 }).notNull(),
    reversesId: text("reverses_id"),
    createdBy: text("created_by").notNull(),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("doc_ledger_event_doc_purpose_uidx").on(t.docId, t.purpose),
    index("doc_ledger_event_branch_idx").on(t.branchId),
    check("doc_ledger_event_non_negative", sql`${t.debit} >= 0 AND ${t.credit} >= 0`),
    check("doc_ledger_event_balanced", sql`${t.debit} = ${t.credit}`),
    check("doc_ledger_event_purpose_chk", sql`${t.purpose} IN ('post', 'reverse')`),
  ],
)

export const backupLog = pgTable("backup_log", {
  id: text("id").primaryKey(),
  fileName: text("file_name").notNull(),
  sizeBytes: numeric("size_bytes", { precision: 20, scale: 0 }).notNull().default("0"),
  sha256: text("sha256"),
  encrypted: boolean("encrypted").notNull().default(true),
  offsiteStatus: text("offsite_status").notNull().default("belum_dikonfigurasi"),
  restoreTestedAt: timestamp("restore_tested_at", { withTimezone: true }),
  restoreTestOk: boolean("restore_test_ok"),
  status: text("status").notNull().default("success"),
  error: text("error"),
  createdBy: text("created_by"),
  createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
})

export const jobRecord = pgTable(
  "job_record",
  {
    id: text("id").primaryKey(),
    queue: text("queue").notNull(),
    bossJobId: text("boss_job_id"),
    payload: jsonb("payload").notNull().default({}),
    status: text("status").notNull().default("queued"),
    attempts: integer("attempts").notNull().default(0),
    maxAttempts: integer("max_attempts").notNull().default(3),
    lastError: text("last_error"),
    createdBy: text("created_by"),
    createdAt: timestamp("created_at", { withTimezone: true }).notNull().defaultNow(),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    index("job_record_status_idx").on(t.status),
    index("job_record_queue_idx").on(t.queue),
  ],
)

export const appConfig = pgTable(
  "app_config",
  {
    id: text("id").primaryKey(),
    category: text("category").notNull(),
    key: text("key").notNull(),
    label: text("label").notNull(),
    value: jsonb("value").notNull(),
    effectiveFrom: date("effective_from").notNull(),
    effectiveTo: date("effective_to"),
    legalBasis: text("legal_basis"),
    verified: boolean("verified").notNull().default(false),
    note: text("note"),
    updatedBy: text("updated_by"),
    updatedAt: timestamp("updated_at", { withTimezone: true }).notNull().defaultNow(),
  },
  (t) => [
    uniqueIndex("app_config_key_eff_uidx").on(t.category, t.key, t.effectiveFrom),
    index("app_config_cat_idx").on(t.category),
  ],
)
