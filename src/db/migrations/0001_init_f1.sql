CREATE TABLE "attachment" (
	"id" text PRIMARY KEY NOT NULL,
	"entity" text NOT NULL,
	"entity_id" text NOT NULL,
	"branch_id" text,
	"file_name" text NOT NULL,
	"storage_key" text NOT NULL,
	"mime_type" text NOT NULL,
	"size_bytes" numeric(20, 0) NOT NULL,
	"sha256" text NOT NULL,
	"uploaded_by" text NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL
);
--> statement-breakpoint
CREATE TABLE "dimension" (
	"id" text PRIMARY KEY NOT NULL,
	"type" text NOT NULL,
	"code" text NOT NULL,
	"name" text NOT NULL,
	"active" boolean DEFAULT true NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	CONSTRAINT "dimension_type_chk" CHECK ("dimension"."type" IN ('department', 'project'))
);
--> statement-breakpoint
CREATE TABLE "item" (
	"id" text PRIMARY KEY NOT NULL,
	"sku" text NOT NULL,
	"name" text NOT NULL,
	"category_id" text,
	"type" text DEFAULT 'stok' NOT NULL,
	"base_uom_id" text NOT NULL,
	"tracking_mode" text DEFAULT 'none' NOT NULL,
	"tax_code_id" text,
	"min_stock" numeric(20, 6) DEFAULT '0.000000' NOT NULL,
	"description" text,
	"base_uom_locked" boolean DEFAULT false NOT NULL,
	"active" boolean DEFAULT true NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	CONSTRAINT "item_type_chk" CHECK ("item"."type" IN ('stok', 'jasa')),
	CONSTRAINT "item_tracking_chk" CHECK ("item"."tracking_mode" IN ('none', 'batch', 'serial')),
	CONSTRAINT "item_min_stock_non_neg" CHECK ("item"."min_stock" >= 0)
);
--> statement-breakpoint
CREATE TABLE "item_barcode" (
	"id" text PRIMARY KEY NOT NULL,
	"item_id" text NOT NULL,
	"uom_id" text NOT NULL,
	"barcode" text NOT NULL,
	"is_primary" boolean DEFAULT false NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL
);
--> statement-breakpoint
CREATE TABLE "item_category" (
	"id" text PRIMARY KEY NOT NULL,
	"code" text NOT NULL,
	"name" text NOT NULL,
	"inventory_account_id" text,
	"cogs_account_id" text,
	"sales_account_id" text,
	"active" boolean DEFAULT true NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL
);
--> statement-breakpoint
CREATE TABLE "item_uom" (
	"id" text PRIMARY KEY NOT NULL,
	"item_id" text NOT NULL,
	"uom_id" text NOT NULL,
	"conversion_factor" numeric(20, 9) NOT NULL,
	"is_base" boolean DEFAULT false NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	CONSTRAINT "item_uom_factor_pos" CHECK ("item_uom"."conversion_factor" > 0)
);
--> statement-breakpoint
CREATE TABLE "party" (
	"id" text PRIMARY KEY NOT NULL,
	"code" text NOT NULL,
	"name" text NOT NULL,
	"type" text DEFAULT 'customer' NOT NULL,
	"npwp" text,
	"nik" text,
	"nitku" text,
	"tax_address" text,
	"email" text,
	"phone" text,
	"payment_term_id" text,
	"credit_limit" numeric(20, 2) DEFAULT '0.00' NOT NULL,
	"receivable_account_id" text,
	"payable_account_id" text,
	"active" boolean DEFAULT true NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	CONSTRAINT "party_type_chk" CHECK ("party"."type" IN ('customer', 'supplier', 'both')),
	CONSTRAINT "party_credit_limit_non_neg" CHECK ("party"."credit_limit" >= 0)
);
--> statement-breakpoint
CREATE TABLE "party_address" (
	"id" text PRIMARY KEY NOT NULL,
	"party_id" text NOT NULL,
	"label" text NOT NULL,
	"address" text NOT NULL,
	"city" text,
	"postal_code" text,
	"is_default_shipping" boolean DEFAULT false NOT NULL,
	"is_default_billing" boolean DEFAULT false NOT NULL
);
--> statement-breakpoint
CREATE TABLE "party_contact" (
	"id" text PRIMARY KEY NOT NULL,
	"party_id" text NOT NULL,
	"name" text NOT NULL,
	"role" text,
	"phone" text,
	"email" text,
	"is_primary" boolean DEFAULT false NOT NULL
);
--> statement-breakpoint
CREATE TABLE "payment_term" (
	"id" text PRIMARY KEY NOT NULL,
	"code" text NOT NULL,
	"name" text NOT NULL,
	"days" integer DEFAULT 0 NOT NULL,
	"installments_json" jsonb DEFAULT '[]'::jsonb NOT NULL,
	"active" boolean DEFAULT true NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	CONSTRAINT "payment_term_days_non_neg" CHECK ("payment_term"."days" >= 0)
);
--> statement-breakpoint
CREATE TABLE "tax_code" (
	"id" text PRIMARY KEY NOT NULL,
	"code" text NOT NULL,
	"name" text NOT NULL,
	"tax_type" text DEFAULT 'ppn' NOT NULL,
	"output_account_id" text,
	"input_account_id" text,
	"active" boolean DEFAULT true NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	CONSTRAINT "tax_code_type_chk" CHECK ("tax_code"."tax_type" IN ('ppn', 'pph'))
);
--> statement-breakpoint
CREATE TABLE "tax_rate" (
	"id" text PRIMARY KEY NOT NULL,
	"tax_code_id" text NOT NULL,
	"rate_percent" numeric(10, 4) NOT NULL,
	"dpp_numerator" numeric(10, 4) DEFAULT '1' NOT NULL,
	"dpp_denominator" numeric(10, 4) DEFAULT '1' NOT NULL,
	"effective_from" date NOT NULL,
	"effective_to" date,
	"legal_basis" text,
	"verified" boolean DEFAULT false NOT NULL,
	"note" text,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	CONSTRAINT "tax_rate_denom_pos" CHECK ("tax_rate"."dpp_denominator" > 0),
	CONSTRAINT "tax_rate_non_neg" CHECK ("tax_rate"."rate_percent" >= 0)
);
--> statement-breakpoint
CREATE TABLE "uom" (
	"id" text PRIMARY KEY NOT NULL,
	"code" text NOT NULL,
	"name" text NOT NULL,
	"active" boolean DEFAULT true NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL
);
--> statement-breakpoint
CREATE TABLE "warehouse" (
	"id" text PRIMARY KEY NOT NULL,
	"code" text NOT NULL,
	"name" text NOT NULL,
	"branch_id" text NOT NULL,
	"type" text DEFAULT 'biasa' NOT NULL,
	"address" text,
	"active" boolean DEFAULT true NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	CONSTRAINT "warehouse_type_chk" CHECK ("warehouse"."type" IN ('biasa', 'transit', 'karantina'))
);
--> statement-breakpoint
CREATE TABLE "account" (
	"id" text PRIMARY KEY NOT NULL,
	"code" text NOT NULL,
	"name" text NOT NULL,
	"type" text NOT NULL,
	"parent_id" text,
	"is_group" boolean DEFAULT false NOT NULL,
	"is_control" boolean DEFAULT false NOT NULL,
	"control_type" text,
	"normal_balance" text DEFAULT 'debit' NOT NULL,
	"active" boolean DEFAULT true NOT NULL,
	"verified" boolean DEFAULT false NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	CONSTRAINT "account_type_chk" CHECK ("account"."type" IN ('asset', 'liability', 'equity', 'revenue', 'expense')),
	CONSTRAINT "account_normal_chk" CHECK ("account"."normal_balance" IN ('debit', 'credit')),
	CONSTRAINT "account_control_type_chk" CHECK ("account"."control_type" IS NULL OR "account"."control_type" IN ('inventory', 'receivable', 'payable', 'grni', 'tax'))
);
--> statement-breakpoint
CREATE TABLE "account_mapping" (
	"id" text PRIMARY KEY NOT NULL,
	"key" text NOT NULL,
	"label" text NOT NULL,
	"account_id" text NOT NULL,
	"description" text,
	"verified" boolean DEFAULT false NOT NULL,
	"updated_by" text,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL
);
--> statement-breakpoint
CREATE TABLE "journal_draft" (
	"id" text PRIMARY KEY NOT NULL,
	"doc_type" text DEFAULT 'JOURNAL' NOT NULL,
	"number" text,
	"branch_id" text NOT NULL,
	"doc_date" date NOT NULL,
	"posting_date" date NOT NULL,
	"period_id" text,
	"status" text DEFAULT 'draft' NOT NULL,
	"version" integer DEFAULT 1 NOT NULL,
	"description" text NOT NULL,
	"journal_entry_id" text,
	"reversal_entry_id" text,
	"cancel_reason" text,
	"created_by" text NOT NULL,
	"posted_by" text,
	"posted_at" timestamp with time zone,
	"cancelled_by" text,
	"cancelled_at" timestamp with time zone,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	CONSTRAINT "journal_draft_status_chk" CHECK ("journal_draft"."status" IN ('draft', 'posted', 'cancelled')),
	CONSTRAINT "journal_draft_type_chk" CHECK ("journal_draft"."doc_type" IN ('JOURNAL', 'OPENING_BALANCE'))
);
--> statement-breakpoint
CREATE TABLE "journal_draft_line" (
	"id" text PRIMARY KEY NOT NULL,
	"draft_id" text NOT NULL,
	"line_no" integer NOT NULL,
	"account_id" text NOT NULL,
	"branch_id" text NOT NULL,
	"party_id" text,
	"department_id" text,
	"project_id" text,
	"description" text,
	"debit" numeric(20, 2) DEFAULT '0.00' NOT NULL,
	"credit" numeric(20, 2) DEFAULT '0.00' NOT NULL,
	CONSTRAINT "journal_draft_line_chk" CHECK ("journal_draft_line"."debit" >= 0 AND "journal_draft_line"."credit" >= 0 AND ("journal_draft_line"."debit" = 0) <> ("journal_draft_line"."credit" = 0))
);
--> statement-breakpoint
CREATE TABLE "journal_entry" (
	"id" text PRIMARY KEY NOT NULL,
	"number" text NOT NULL,
	"branch_id" text NOT NULL,
	"posting_date" date NOT NULL,
	"period_id" text NOT NULL,
	"source_type" text NOT NULL,
	"source_id" text NOT NULL,
	"purpose" text NOT NULL,
	"description" text NOT NULL,
	"reverses_id" text,
	"created_by" text NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL
);
--> statement-breakpoint
CREATE TABLE "journal_line" (
	"id" text PRIMARY KEY NOT NULL,
	"entry_id" text NOT NULL,
	"line_no" integer NOT NULL,
	"account_id" text NOT NULL,
	"branch_id" text NOT NULL,
	"party_id" text,
	"department_id" text,
	"project_id" text,
	"currency" text DEFAULT 'IDR' NOT NULL,
	"exchange_rate" numeric(20, 8) DEFAULT '1.00000000' NOT NULL,
	"amount_currency" numeric(20, 2) NOT NULL,
	"debit" numeric(20, 2) DEFAULT '0.00' NOT NULL,
	"credit" numeric(20, 2) DEFAULT '0.00' NOT NULL,
	"description" text,
	CONSTRAINT "journal_line_balance_chk" CHECK ("journal_line"."debit" >= 0 AND "journal_line"."credit" >= 0 AND ("journal_line"."debit" = 0) <> ("journal_line"."credit" = 0))
);
--> statement-breakpoint
CREATE TABLE "opening_ar_ap" (
	"id" text PRIMARY KEY NOT NULL,
	"type" text NOT NULL,
	"party_id" text NOT NULL,
	"branch_id" text NOT NULL,
	"doc_number" text NOT NULL,
	"doc_date" date NOT NULL,
	"due_date" date NOT NULL,
	"amount" numeric(20, 2) NOT NULL,
	"remaining_amount" numeric(20, 2) NOT NULL,
	"journal_entry_id" text,
	"status" text DEFAULT 'open' NOT NULL,
	"created_by" text NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	CONSTRAINT "opening_ar_ap_type_chk" CHECK ("opening_ar_ap"."type" IN ('receivable', 'payable')),
	CONSTRAINT "opening_ar_ap_amt_pos" CHECK ("opening_ar_ap"."amount" > 0 AND "opening_ar_ap"."remaining_amount" >= 0)
);
--> statement-breakpoint
CREATE TABLE "batch" (
	"id" text PRIMARY KEY NOT NULL,
	"item_id" text NOT NULL,
	"batch_code" text NOT NULL,
	"manufactured_date" date,
	"expiry_date" date,
	"supplier_id" text,
	"status" text DEFAULT 'active' NOT NULL,
	"notes" text,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	CONSTRAINT "batch_status_chk" CHECK ("batch"."status" IN ('active', 'blocked', 'expired'))
);
--> statement-breakpoint
CREATE TABLE "import_batch" (
	"id" text PRIMARY KEY NOT NULL,
	"entity" text NOT NULL,
	"branch_id" text,
	"file_name" text NOT NULL,
	"file_hash" text NOT NULL,
	"status" text DEFAULT 'previewed' NOT NULL,
	"total_rows" integer DEFAULT 0 NOT NULL,
	"valid_rows" integer DEFAULT 0 NOT NULL,
	"error_rows" integer DEFAULT 0 NOT NULL,
	"preview_json" jsonb DEFAULT '[]'::jsonb NOT NULL,
	"errors_json" jsonb DEFAULT '[]'::jsonb NOT NULL,
	"created_doc_id" text,
	"created_by" text NOT NULL,
	"committed_by" text,
	"committed_at" timestamp with time zone,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	CONSTRAINT "import_batch_status_chk" CHECK ("import_batch"."status" IN ('previewed', 'committed', 'failed'))
);
--> statement-breakpoint
CREATE TABLE "serial_number" (
	"id" text PRIMARY KEY NOT NULL,
	"item_id" text NOT NULL,
	"serial_code" text NOT NULL,
	"warehouse_id" text,
	"batch_id" text,
	"status" text DEFAULT 'in_stock' NOT NULL,
	"source_line_id" text,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	CONSTRAINT "serial_status_chk" CHECK ("serial_number"."status" IN ('in_stock', 'in_transit', 'issued', 'cancelled'))
);
--> statement-breakpoint
CREATE TABLE "stock_balance" (
	"item_id" text NOT NULL,
	"warehouse_id" text NOT NULL,
	"qty" numeric(20, 6) DEFAULT '0.000000' NOT NULL,
	"value" numeric(20, 2) DEFAULT '0.00' NOT NULL,
	"reserved_qty" numeric(20, 6) DEFAULT '0.000000' NOT NULL,
	"last_posting_date" date,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	CONSTRAINT "stock_balance_item_id_warehouse_id_pk" PRIMARY KEY("item_id","warehouse_id"),
	CONSTRAINT "stock_balance_qty_non_neg" CHECK ("stock_balance"."qty" >= 0),
	CONSTRAINT "stock_balance_reserved_chk" CHECK ("stock_balance"."reserved_qty" >= 0 AND "stock_balance"."reserved_qty" <= "stock_balance"."qty"),
	CONSTRAINT "stock_balance_zero_qty_zero_val" CHECK ("stock_balance"."qty" > 0 OR "stock_balance"."value" = 0)
);
--> statement-breakpoint
CREATE TABLE "stock_batch_balance" (
	"item_id" text NOT NULL,
	"warehouse_id" text NOT NULL,
	"batch_id" text NOT NULL,
	"qty" numeric(20, 6) DEFAULT '0.000000' NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	CONSTRAINT "stock_batch_balance_item_id_warehouse_id_batch_id_pk" PRIMARY KEY("item_id","warehouse_id","batch_id"),
	CONSTRAINT "stock_batch_balance_qty_non_neg" CHECK ("stock_batch_balance"."qty" >= 0)
);
--> statement-breakpoint
CREATE TABLE "stock_document" (
	"id" text PRIMARY KEY NOT NULL,
	"doc_type" text NOT NULL,
	"number" text,
	"branch_id" text NOT NULL,
	"warehouse_id" text NOT NULL,
	"doc_date" date NOT NULL,
	"posting_date" date NOT NULL,
	"period_id" text,
	"status" text DEFAULT 'draft' NOT NULL,
	"version" integer DEFAULT 1 NOT NULL,
	"reason" text,
	"blind_count" boolean DEFAULT false NOT NULL,
	"journal_entry_id" text,
	"reversal_journal_entry_id" text,
	"cancel_reason" text,
	"notes" text,
	"created_by" text NOT NULL,
	"posted_by" text,
	"posted_at" timestamp with time zone,
	"cancelled_by" text,
	"cancelled_at" timestamp with time zone,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	CONSTRAINT "stock_document_type_chk" CHECK ("stock_document"."doc_type" IN ('OPENING_STOCK', 'STOCK_ADJUSTMENT', 'STOCK_COUNT')),
	CONSTRAINT "stock_document_status_chk" CHECK ("stock_document"."status" IN ('draft', 'counting', 'reviewed', 'posted', 'cancelled'))
);
--> statement-breakpoint
CREATE TABLE "stock_document_line" (
	"id" text PRIMARY KEY NOT NULL,
	"doc_id" text NOT NULL,
	"line_no" integer NOT NULL,
	"item_id" text NOT NULL,
	"uom_id" text NOT NULL,
	"conversion_factor" numeric(20, 9) DEFAULT '1.000000000' NOT NULL,
	"qty" numeric(20, 6) DEFAULT '0.000000' NOT NULL,
	"base_qty" numeric(20, 6) DEFAULT '0.000000' NOT NULL,
	"system_qty" numeric(20, 6),
	"counted_qty" numeric(20, 6),
	"unit_cost" numeric(20, 6) DEFAULT '0.000000' NOT NULL,
	"total_value" numeric(20, 2) DEFAULT '0.00' NOT NULL,
	"batch_id" text,
	"batch_code" text,
	"expiry_date" date,
	"supplier_id" text,
	"serial_codes_json" jsonb DEFAULT '[]'::jsonb NOT NULL,
	"reason" text,
	"notes" text
);
--> statement-breakpoint
CREATE TABLE "stock_ledger" (
	"id" text PRIMARY KEY NOT NULL,
	"item_id" text NOT NULL,
	"warehouse_id" text NOT NULL,
	"branch_id" text NOT NULL,
	"posting_date" date NOT NULL,
	"posting_at" timestamp with time zone DEFAULT now() NOT NULL,
	"seq" integer NOT NULL,
	"doc_type" text NOT NULL,
	"doc_id" text NOT NULL,
	"source_line_id" text NOT NULL,
	"qty_delta" numeric(20, 6) NOT NULL,
	"unit_cost" numeric(20, 6) NOT NULL,
	"value_delta" numeric(20, 2) NOT NULL,
	"batch_id" text,
	"serial_id" text,
	"purpose" text DEFAULT 'post' NOT NULL,
	"reverses_id" text,
	"created_by" text NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL
);
--> statement-breakpoint
CREATE TABLE "stock_transfer" (
	"id" text PRIMARY KEY NOT NULL,
	"number" text,
	"branch_id" text NOT NULL,
	"from_warehouse_id" text NOT NULL,
	"transit_warehouse_id" text NOT NULL,
	"to_warehouse_id" text NOT NULL,
	"doc_date" date NOT NULL,
	"dispatch_date" date,
	"receive_date" date,
	"period_id" text,
	"status" text DEFAULT 'draft' NOT NULL,
	"version" integer DEFAULT 1 NOT NULL,
	"dispatch_journal_id" text,
	"receive_journal_id" text,
	"cancel_reason" text,
	"notes" text,
	"created_by" text NOT NULL,
	"dispatched_by" text,
	"dispatched_at" timestamp with time zone,
	"received_by" text,
	"received_at" timestamp with time zone,
	"cancelled_by" text,
	"cancelled_at" timestamp with time zone,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	CONSTRAINT "stock_transfer_status_chk" CHECK ("stock_transfer"."status" IN ('draft', 'in_transit', 'partially_received', 'received', 'cancelled'))
);
--> statement-breakpoint
CREATE TABLE "stock_transfer_line" (
	"id" text PRIMARY KEY NOT NULL,
	"transfer_id" text NOT NULL,
	"line_no" integer NOT NULL,
	"item_id" text NOT NULL,
	"uom_id" text NOT NULL,
	"conversion_factor" numeric(20, 9) DEFAULT '1.000000000' NOT NULL,
	"qty" numeric(20, 6) NOT NULL,
	"base_qty" numeric(20, 6) NOT NULL,
	"received_qty" numeric(20, 6) DEFAULT '0.000000' NOT NULL,
	"discrepancy_qty" numeric(20, 6) DEFAULT '0.000000' NOT NULL,
	"unit_cost" numeric(20, 6) DEFAULT '0.000000' NOT NULL,
	"batch_id" text,
	"serial_codes_json" jsonb DEFAULT '[]'::jsonb NOT NULL,
	"notes" text
);
--> statement-breakpoint
ALTER TABLE "attachment" ADD CONSTRAINT "attachment_branch_id_branch_id_fk" FOREIGN KEY ("branch_id") REFERENCES "public"."branch"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "item" ADD CONSTRAINT "item_category_id_item_category_id_fk" FOREIGN KEY ("category_id") REFERENCES "public"."item_category"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "item" ADD CONSTRAINT "item_base_uom_id_uom_id_fk" FOREIGN KEY ("base_uom_id") REFERENCES "public"."uom"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "item" ADD CONSTRAINT "item_tax_code_id_tax_code_id_fk" FOREIGN KEY ("tax_code_id") REFERENCES "public"."tax_code"("id") ON DELETE set null ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "item_barcode" ADD CONSTRAINT "item_barcode_item_id_item_id_fk" FOREIGN KEY ("item_id") REFERENCES "public"."item"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "item_barcode" ADD CONSTRAINT "item_barcode_uom_id_uom_id_fk" FOREIGN KEY ("uom_id") REFERENCES "public"."uom"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "item_uom" ADD CONSTRAINT "item_uom_item_id_item_id_fk" FOREIGN KEY ("item_id") REFERENCES "public"."item"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "item_uom" ADD CONSTRAINT "item_uom_uom_id_uom_id_fk" FOREIGN KEY ("uom_id") REFERENCES "public"."uom"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "party" ADD CONSTRAINT "party_payment_term_id_payment_term_id_fk" FOREIGN KEY ("payment_term_id") REFERENCES "public"."payment_term"("id") ON DELETE set null ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "party_address" ADD CONSTRAINT "party_address_party_id_party_id_fk" FOREIGN KEY ("party_id") REFERENCES "public"."party"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "party_contact" ADD CONSTRAINT "party_contact_party_id_party_id_fk" FOREIGN KEY ("party_id") REFERENCES "public"."party"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "tax_rate" ADD CONSTRAINT "tax_rate_tax_code_id_tax_code_id_fk" FOREIGN KEY ("tax_code_id") REFERENCES "public"."tax_code"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "warehouse" ADD CONSTRAINT "warehouse_branch_id_branch_id_fk" FOREIGN KEY ("branch_id") REFERENCES "public"."branch"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "account_mapping" ADD CONSTRAINT "account_mapping_account_id_account_id_fk" FOREIGN KEY ("account_id") REFERENCES "public"."account"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "journal_draft" ADD CONSTRAINT "journal_draft_branch_id_branch_id_fk" FOREIGN KEY ("branch_id") REFERENCES "public"."branch"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "journal_draft" ADD CONSTRAINT "journal_draft_period_id_accounting_period_id_fk" FOREIGN KEY ("period_id") REFERENCES "public"."accounting_period"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "journal_draft_line" ADD CONSTRAINT "journal_draft_line_draft_id_journal_draft_id_fk" FOREIGN KEY ("draft_id") REFERENCES "public"."journal_draft"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "journal_draft_line" ADD CONSTRAINT "journal_draft_line_account_id_account_id_fk" FOREIGN KEY ("account_id") REFERENCES "public"."account"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "journal_draft_line" ADD CONSTRAINT "journal_draft_line_branch_id_branch_id_fk" FOREIGN KEY ("branch_id") REFERENCES "public"."branch"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "journal_draft_line" ADD CONSTRAINT "journal_draft_line_party_id_party_id_fk" FOREIGN KEY ("party_id") REFERENCES "public"."party"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "journal_draft_line" ADD CONSTRAINT "journal_draft_line_department_id_dimension_id_fk" FOREIGN KEY ("department_id") REFERENCES "public"."dimension"("id") ON DELETE set null ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "journal_draft_line" ADD CONSTRAINT "journal_draft_line_project_id_dimension_id_fk" FOREIGN KEY ("project_id") REFERENCES "public"."dimension"("id") ON DELETE set null ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "journal_entry" ADD CONSTRAINT "journal_entry_branch_id_branch_id_fk" FOREIGN KEY ("branch_id") REFERENCES "public"."branch"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "journal_entry" ADD CONSTRAINT "journal_entry_period_id_accounting_period_id_fk" FOREIGN KEY ("period_id") REFERENCES "public"."accounting_period"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "journal_line" ADD CONSTRAINT "journal_line_entry_id_journal_entry_id_fk" FOREIGN KEY ("entry_id") REFERENCES "public"."journal_entry"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "journal_line" ADD CONSTRAINT "journal_line_account_id_account_id_fk" FOREIGN KEY ("account_id") REFERENCES "public"."account"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "journal_line" ADD CONSTRAINT "journal_line_branch_id_branch_id_fk" FOREIGN KEY ("branch_id") REFERENCES "public"."branch"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "journal_line" ADD CONSTRAINT "journal_line_party_id_party_id_fk" FOREIGN KEY ("party_id") REFERENCES "public"."party"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "journal_line" ADD CONSTRAINT "journal_line_department_id_dimension_id_fk" FOREIGN KEY ("department_id") REFERENCES "public"."dimension"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "journal_line" ADD CONSTRAINT "journal_line_project_id_dimension_id_fk" FOREIGN KEY ("project_id") REFERENCES "public"."dimension"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "opening_ar_ap" ADD CONSTRAINT "opening_ar_ap_party_id_party_id_fk" FOREIGN KEY ("party_id") REFERENCES "public"."party"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "opening_ar_ap" ADD CONSTRAINT "opening_ar_ap_branch_id_branch_id_fk" FOREIGN KEY ("branch_id") REFERENCES "public"."branch"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "opening_ar_ap" ADD CONSTRAINT "opening_ar_ap_journal_entry_id_journal_entry_id_fk" FOREIGN KEY ("journal_entry_id") REFERENCES "public"."journal_entry"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "batch" ADD CONSTRAINT "batch_item_id_item_id_fk" FOREIGN KEY ("item_id") REFERENCES "public"."item"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "batch" ADD CONSTRAINT "batch_supplier_id_party_id_fk" FOREIGN KEY ("supplier_id") REFERENCES "public"."party"("id") ON DELETE set null ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "import_batch" ADD CONSTRAINT "import_batch_branch_id_branch_id_fk" FOREIGN KEY ("branch_id") REFERENCES "public"."branch"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "serial_number" ADD CONSTRAINT "serial_number_item_id_item_id_fk" FOREIGN KEY ("item_id") REFERENCES "public"."item"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "serial_number" ADD CONSTRAINT "serial_number_warehouse_id_warehouse_id_fk" FOREIGN KEY ("warehouse_id") REFERENCES "public"."warehouse"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "serial_number" ADD CONSTRAINT "serial_number_batch_id_batch_id_fk" FOREIGN KEY ("batch_id") REFERENCES "public"."batch"("id") ON DELETE set null ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "stock_balance" ADD CONSTRAINT "stock_balance_item_id_item_id_fk" FOREIGN KEY ("item_id") REFERENCES "public"."item"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "stock_balance" ADD CONSTRAINT "stock_balance_warehouse_id_warehouse_id_fk" FOREIGN KEY ("warehouse_id") REFERENCES "public"."warehouse"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "stock_batch_balance" ADD CONSTRAINT "stock_batch_balance_item_id_item_id_fk" FOREIGN KEY ("item_id") REFERENCES "public"."item"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "stock_batch_balance" ADD CONSTRAINT "stock_batch_balance_warehouse_id_warehouse_id_fk" FOREIGN KEY ("warehouse_id") REFERENCES "public"."warehouse"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "stock_batch_balance" ADD CONSTRAINT "stock_batch_balance_batch_id_batch_id_fk" FOREIGN KEY ("batch_id") REFERENCES "public"."batch"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "stock_document" ADD CONSTRAINT "stock_document_branch_id_branch_id_fk" FOREIGN KEY ("branch_id") REFERENCES "public"."branch"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "stock_document" ADD CONSTRAINT "stock_document_warehouse_id_warehouse_id_fk" FOREIGN KEY ("warehouse_id") REFERENCES "public"."warehouse"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "stock_document" ADD CONSTRAINT "stock_document_period_id_accounting_period_id_fk" FOREIGN KEY ("period_id") REFERENCES "public"."accounting_period"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "stock_document_line" ADD CONSTRAINT "stock_document_line_doc_id_stock_document_id_fk" FOREIGN KEY ("doc_id") REFERENCES "public"."stock_document"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "stock_document_line" ADD CONSTRAINT "stock_document_line_item_id_item_id_fk" FOREIGN KEY ("item_id") REFERENCES "public"."item"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "stock_document_line" ADD CONSTRAINT "stock_document_line_uom_id_uom_id_fk" FOREIGN KEY ("uom_id") REFERENCES "public"."uom"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "stock_document_line" ADD CONSTRAINT "stock_document_line_batch_id_batch_id_fk" FOREIGN KEY ("batch_id") REFERENCES "public"."batch"("id") ON DELETE set null ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "stock_document_line" ADD CONSTRAINT "stock_document_line_supplier_id_party_id_fk" FOREIGN KEY ("supplier_id") REFERENCES "public"."party"("id") ON DELETE set null ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "stock_ledger" ADD CONSTRAINT "stock_ledger_item_id_item_id_fk" FOREIGN KEY ("item_id") REFERENCES "public"."item"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "stock_ledger" ADD CONSTRAINT "stock_ledger_warehouse_id_warehouse_id_fk" FOREIGN KEY ("warehouse_id") REFERENCES "public"."warehouse"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "stock_ledger" ADD CONSTRAINT "stock_ledger_branch_id_branch_id_fk" FOREIGN KEY ("branch_id") REFERENCES "public"."branch"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "stock_ledger" ADD CONSTRAINT "stock_ledger_batch_id_batch_id_fk" FOREIGN KEY ("batch_id") REFERENCES "public"."batch"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "stock_ledger" ADD CONSTRAINT "stock_ledger_serial_id_serial_number_id_fk" FOREIGN KEY ("serial_id") REFERENCES "public"."serial_number"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "stock_transfer" ADD CONSTRAINT "stock_transfer_branch_id_branch_id_fk" FOREIGN KEY ("branch_id") REFERENCES "public"."branch"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "stock_transfer" ADD CONSTRAINT "stock_transfer_from_warehouse_id_warehouse_id_fk" FOREIGN KEY ("from_warehouse_id") REFERENCES "public"."warehouse"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "stock_transfer" ADD CONSTRAINT "stock_transfer_transit_warehouse_id_warehouse_id_fk" FOREIGN KEY ("transit_warehouse_id") REFERENCES "public"."warehouse"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "stock_transfer" ADD CONSTRAINT "stock_transfer_to_warehouse_id_warehouse_id_fk" FOREIGN KEY ("to_warehouse_id") REFERENCES "public"."warehouse"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "stock_transfer" ADD CONSTRAINT "stock_transfer_period_id_accounting_period_id_fk" FOREIGN KEY ("period_id") REFERENCES "public"."accounting_period"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "stock_transfer_line" ADD CONSTRAINT "stock_transfer_line_transfer_id_stock_transfer_id_fk" FOREIGN KEY ("transfer_id") REFERENCES "public"."stock_transfer"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "stock_transfer_line" ADD CONSTRAINT "stock_transfer_line_item_id_item_id_fk" FOREIGN KEY ("item_id") REFERENCES "public"."item"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "stock_transfer_line" ADD CONSTRAINT "stock_transfer_line_uom_id_uom_id_fk" FOREIGN KEY ("uom_id") REFERENCES "public"."uom"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "stock_transfer_line" ADD CONSTRAINT "stock_transfer_line_batch_id_batch_id_fk" FOREIGN KEY ("batch_id") REFERENCES "public"."batch"("id") ON DELETE set null ON UPDATE no action;--> statement-breakpoint
CREATE INDEX "attachment_entity_idx" ON "attachment" USING btree ("entity","entity_id");--> statement-breakpoint
CREATE INDEX "attachment_branch_idx" ON "attachment" USING btree ("branch_id");--> statement-breakpoint
CREATE UNIQUE INDEX "dimension_type_code_uidx" ON "dimension" USING btree ("type","code");--> statement-breakpoint
CREATE UNIQUE INDEX "item_sku_uidx" ON "item" USING btree ("sku");--> statement-breakpoint
CREATE INDEX "item_category_idx" ON "item" USING btree ("category_id");--> statement-breakpoint
CREATE UNIQUE INDEX "item_barcode_uidx" ON "item_barcode" USING btree ("barcode");--> statement-breakpoint
CREATE INDEX "item_barcode_item_idx" ON "item_barcode" USING btree ("item_id");--> statement-breakpoint
CREATE UNIQUE INDEX "item_category_code_uidx" ON "item_category" USING btree ("code");--> statement-breakpoint
CREATE UNIQUE INDEX "item_uom_uidx" ON "item_uom" USING btree ("item_id","uom_id");--> statement-breakpoint
CREATE UNIQUE INDEX "party_code_uidx" ON "party" USING btree ("code");--> statement-breakpoint
CREATE INDEX "party_type_idx" ON "party" USING btree ("type");--> statement-breakpoint
CREATE INDEX "party_address_party_idx" ON "party_address" USING btree ("party_id");--> statement-breakpoint
CREATE INDEX "party_contact_party_idx" ON "party_contact" USING btree ("party_id");--> statement-breakpoint
CREATE UNIQUE INDEX "payment_term_code_uidx" ON "payment_term" USING btree ("code");--> statement-breakpoint
CREATE UNIQUE INDEX "tax_code_code_uidx" ON "tax_code" USING btree ("code");--> statement-breakpoint
CREATE INDEX "tax_rate_code_eff_idx" ON "tax_rate" USING btree ("tax_code_id","effective_from");--> statement-breakpoint
CREATE UNIQUE INDEX "uom_code_uidx" ON "uom" USING btree ("code");--> statement-breakpoint
CREATE UNIQUE INDEX "warehouse_code_uidx" ON "warehouse" USING btree ("code");--> statement-breakpoint
CREATE INDEX "warehouse_branch_idx" ON "warehouse" USING btree ("branch_id");--> statement-breakpoint
CREATE UNIQUE INDEX "account_code_uidx" ON "account" USING btree ("code");--> statement-breakpoint
CREATE INDEX "account_type_idx" ON "account" USING btree ("type");--> statement-breakpoint
CREATE UNIQUE INDEX "account_mapping_key_uidx" ON "account_mapping" USING btree ("key");--> statement-breakpoint
CREATE UNIQUE INDEX "journal_draft_number_uidx" ON "journal_draft" USING btree ("number");--> statement-breakpoint
CREATE INDEX "journal_draft_branch_idx" ON "journal_draft" USING btree ("branch_id");--> statement-breakpoint
CREATE INDEX "journal_draft_status_idx" ON "journal_draft" USING btree ("status");--> statement-breakpoint
CREATE INDEX "journal_draft_line_draft_idx" ON "journal_draft_line" USING btree ("draft_id");--> statement-breakpoint
CREATE UNIQUE INDEX "journal_entry_number_uidx" ON "journal_entry" USING btree ("number");--> statement-breakpoint
CREATE UNIQUE INDEX "journal_entry_source_uidx" ON "journal_entry" USING btree ("source_type","source_id","purpose");--> statement-breakpoint
CREATE INDEX "journal_entry_posting_date_idx" ON "journal_entry" USING btree ("posting_date");--> statement-breakpoint
CREATE INDEX "journal_entry_branch_idx" ON "journal_entry" USING btree ("branch_id");--> statement-breakpoint
CREATE INDEX "journal_entry_reverses_idx" ON "journal_entry" USING btree ("reverses_id");--> statement-breakpoint
CREATE INDEX "journal_line_entry_idx" ON "journal_line" USING btree ("entry_id");--> statement-breakpoint
CREATE INDEX "journal_line_account_idx" ON "journal_line" USING btree ("account_id");--> statement-breakpoint
CREATE INDEX "journal_line_branch_idx" ON "journal_line" USING btree ("branch_id");--> statement-breakpoint
CREATE UNIQUE INDEX "opening_ar_ap_doc_uidx" ON "opening_ar_ap" USING btree ("type","party_id","doc_number");--> statement-breakpoint
CREATE INDEX "opening_ar_ap_branch_idx" ON "opening_ar_ap" USING btree ("branch_id");--> statement-breakpoint
CREATE UNIQUE INDEX "batch_item_code_uidx" ON "batch" USING btree ("item_id","batch_code");--> statement-breakpoint
CREATE INDEX "batch_expiry_idx" ON "batch" USING btree ("expiry_date");--> statement-breakpoint
CREATE UNIQUE INDEX "import_batch_entity_hash_uidx" ON "import_batch" USING btree ("entity","file_hash");--> statement-breakpoint
CREATE INDEX "import_batch_entity_idx" ON "import_batch" USING btree ("entity");--> statement-breakpoint
CREATE UNIQUE INDEX "serial_code_uidx" ON "serial_number" USING btree ("serial_code");--> statement-breakpoint
CREATE INDEX "serial_item_wh_idx" ON "serial_number" USING btree ("item_id","warehouse_id");--> statement-breakpoint
CREATE UNIQUE INDEX "stock_document_number_uidx" ON "stock_document" USING btree ("number");--> statement-breakpoint
CREATE INDEX "stock_document_branch_idx" ON "stock_document" USING btree ("branch_id");--> statement-breakpoint
CREATE INDEX "stock_document_type_idx" ON "stock_document" USING btree ("doc_type","status");--> statement-breakpoint
CREATE INDEX "stock_document_line_doc_idx" ON "stock_document_line" USING btree ("doc_id");--> statement-breakpoint
CREATE INDEX "stock_ledger_item_wh_idx" ON "stock_ledger" USING btree ("item_id","warehouse_id","posting_date","seq");--> statement-breakpoint
CREATE INDEX "stock_ledger_doc_idx" ON "stock_ledger" USING btree ("doc_type","doc_id");--> statement-breakpoint
CREATE INDEX "stock_ledger_batch_idx" ON "stock_ledger" USING btree ("batch_id");--> statement-breakpoint
CREATE INDEX "stock_ledger_serial_idx" ON "stock_ledger" USING btree ("serial_id");--> statement-breakpoint
CREATE INDEX "stock_ledger_branch_idx" ON "stock_ledger" USING btree ("branch_id");--> statement-breakpoint
CREATE UNIQUE INDEX "stock_transfer_number_uidx" ON "stock_transfer" USING btree ("number");--> statement-breakpoint
CREATE INDEX "stock_transfer_branch_idx" ON "stock_transfer" USING btree ("branch_id");--> statement-breakpoint
CREATE INDEX "stock_transfer_status_idx" ON "stock_transfer" USING btree ("status");--> statement-breakpoint
CREATE INDEX "stock_transfer_line_transfer_idx" ON "stock_transfer_line" USING btree ("transfer_id");