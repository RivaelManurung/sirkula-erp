CREATE TABLE "accounting_period" (
	"id" text PRIMARY KEY NOT NULL,
	"code" text NOT NULL,
	"name" text NOT NULL,
	"start_date" date NOT NULL,
	"end_date" date NOT NULL,
	"status" text DEFAULT 'open' NOT NULL,
	"locked_at" timestamp with time zone,
	"locked_by" text,
	"reopened_at" timestamp with time zone,
	"reopened_by" text,
	"reopen_reason" text,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	CONSTRAINT "accounting_period_dates" CHECK ("accounting_period"."end_date" >= "accounting_period"."start_date"),
	CONSTRAINT "accounting_period_status" CHECK ("accounting_period"."status" IN ('open', 'locked'))
);
--> statement-breakpoint
CREATE TABLE "app_config" (
	"id" text PRIMARY KEY NOT NULL,
	"category" text NOT NULL,
	"key" text NOT NULL,
	"label" text NOT NULL,
	"value" jsonb NOT NULL,
	"effective_from" date NOT NULL,
	"effective_to" date,
	"legal_basis" text,
	"verified" boolean DEFAULT false NOT NULL,
	"note" text,
	"updated_by" text,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL
);
--> statement-breakpoint
CREATE TABLE "audit_log" (
	"id" text PRIMARY KEY NOT NULL,
	"at" timestamp with time zone DEFAULT now() NOT NULL,
	"actor_id" text,
	"actor_email" text,
	"action" text NOT NULL,
	"entity" text NOT NULL,
	"entity_id" text,
	"branch_id" text,
	"before" jsonb,
	"after" jsonb,
	"reason" text,
	"request_id" text,
	"ip" text
);
--> statement-breakpoint
CREATE TABLE "auth_account" (
	"id" text PRIMARY KEY NOT NULL,
	"account_id" text NOT NULL,
	"provider_id" text NOT NULL,
	"user_id" text NOT NULL,
	"access_token" text,
	"refresh_token" text,
	"id_token" text,
	"access_token_expires_at" timestamp with time zone,
	"refresh_token_expires_at" timestamp with time zone,
	"scope" text,
	"password" text,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL
);
--> statement-breakpoint
CREATE TABLE "backup_log" (
	"id" text PRIMARY KEY NOT NULL,
	"file_name" text NOT NULL,
	"size_bytes" numeric(20, 0) DEFAULT '0' NOT NULL,
	"sha256" text,
	"encrypted" boolean DEFAULT true NOT NULL,
	"offsite_status" text DEFAULT 'belum_dikonfigurasi' NOT NULL,
	"restore_tested_at" timestamp with time zone,
	"restore_test_ok" boolean,
	"status" text DEFAULT 'success' NOT NULL,
	"error" text,
	"created_by" text,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL
);
--> statement-breakpoint
CREATE TABLE "branch" (
	"id" text PRIMARY KEY NOT NULL,
	"code" text NOT NULL,
	"name" text NOT NULL,
	"address" text,
	"phone" text,
	"nitku" text,
	"doc_series" text NOT NULL,
	"default_warehouse_id" text,
	"active" boolean DEFAULT true NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL
);
--> statement-breakpoint
CREATE TABLE "company" (
	"id" text PRIMARY KEY NOT NULL,
	"name" text NOT NULL,
	"legal_name" text NOT NULL,
	"npwp" text,
	"is_pkp" boolean DEFAULT true NOT NULL,
	"tax_regime" text DEFAULT 'umum' NOT NULL,
	"address" text,
	"phone" text,
	"email" text,
	"logo_url" text,
	"letterhead" text,
	"base_currency" text DEFAULT 'IDR' NOT NULL,
	"fiscal_year_start_month" integer DEFAULT 1 NOT NULL,
	"updated_by" text,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL
);
--> statement-breakpoint
CREATE TABLE "doc_counter" (
	"id" text PRIMARY KEY NOT NULL,
	"doc_type" text NOT NULL,
	"branch_id" text NOT NULL,
	"period" text NOT NULL,
	"prefix" text NOT NULL,
	"next_seq" integer DEFAULT 1 NOT NULL,
	"padding" integer DEFAULT 4 NOT NULL,
	"format" text DEFAULT '{PREFIX}-{SERIES}-{PERIOD}-{SEQ}' NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	CONSTRAINT "doc_counter_seq_positive" CHECK ("doc_counter"."next_seq" >= 1)
);
--> statement-breakpoint
CREATE TABLE "doc_ledger_event" (
	"id" text PRIMARY KEY NOT NULL,
	"doc_id" text NOT NULL,
	"doc_type" text NOT NULL,
	"branch_id" text NOT NULL,
	"posting_date" date NOT NULL,
	"period_id" text NOT NULL,
	"purpose" text NOT NULL,
	"debit" numeric(20, 2) NOT NULL,
	"credit" numeric(20, 2) NOT NULL,
	"reverses_id" text,
	"created_by" text NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	CONSTRAINT "doc_ledger_event_non_negative" CHECK ("doc_ledger_event"."debit" >= 0 AND "doc_ledger_event"."credit" >= 0),
	CONSTRAINT "doc_ledger_event_balanced" CHECK ("doc_ledger_event"."debit" = "doc_ledger_event"."credit"),
	CONSTRAINT "doc_ledger_event_purpose_chk" CHECK ("doc_ledger_event"."purpose" IN ('post', 'reverse'))
);
--> statement-breakpoint
CREATE TABLE "doc_record" (
	"id" text PRIMARY KEY NOT NULL,
	"doc_type" text NOT NULL,
	"number" text,
	"branch_id" text NOT NULL,
	"doc_date" date NOT NULL,
	"posting_date" date NOT NULL,
	"period_id" text,
	"status" text DEFAULT 'draft' NOT NULL,
	"version" integer DEFAULT 1 NOT NULL,
	"currency" text DEFAULT 'IDR' NOT NULL,
	"exchange_rate" numeric(20, 8) DEFAULT '1.00000000' NOT NULL,
	"total_amount" numeric(20, 2) DEFAULT '0.00' NOT NULL,
	"notes" text,
	"cancel_reason" text,
	"amended_from_id" text,
	"created_by" text NOT NULL,
	"approved_by" text,
	"approved_at" timestamp with time zone,
	"posted_by" text,
	"posted_at" timestamp with time zone,
	"cancelled_by" text,
	"cancelled_at" timestamp with time zone,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL,
	CONSTRAINT "doc_record_status_chk" CHECK ("doc_record"."status" IN ('draft', 'pending_approval', 'approved', 'posted', 'cancelled')),
	CONSTRAINT "doc_record_version_chk" CHECK ("doc_record"."version" >= 1)
);
--> statement-breakpoint
CREATE TABLE "idempotency_key" (
	"key" text PRIMARY KEY NOT NULL,
	"scope" text NOT NULL,
	"actor_id" text,
	"request_hash" text NOT NULL,
	"status" text DEFAULT 'processing' NOT NULL,
	"response_code" integer,
	"response_body" jsonb,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"expires_at" timestamp with time zone
);
--> statement-breakpoint
CREATE TABLE "job_record" (
	"id" text PRIMARY KEY NOT NULL,
	"queue" text NOT NULL,
	"boss_job_id" text,
	"payload" jsonb DEFAULT '{}'::jsonb NOT NULL,
	"status" text DEFAULT 'queued' NOT NULL,
	"attempts" integer DEFAULT 0 NOT NULL,
	"max_attempts" integer DEFAULT 3 NOT NULL,
	"last_error" text,
	"created_by" text,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL
);
--> statement-breakpoint
CREATE TABLE "role" (
	"id" text PRIMARY KEY NOT NULL,
	"code" text NOT NULL,
	"name" text NOT NULL,
	"description" text,
	"is_system" boolean DEFAULT false NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL
);
--> statement-breakpoint
CREATE TABLE "role_permission" (
	"id" text PRIMARY KEY NOT NULL,
	"role_id" text NOT NULL,
	"resource" text NOT NULL,
	"action" text NOT NULL
);
--> statement-breakpoint
CREATE TABLE "session" (
	"id" text PRIMARY KEY NOT NULL,
	"expires_at" timestamp with time zone NOT NULL,
	"token" text NOT NULL,
	"ip_address" text,
	"user_agent" text,
	"user_id" text NOT NULL,
	"revoked_at" timestamp with time zone,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL
);
--> statement-breakpoint
CREATE TABLE "user" (
	"id" text PRIMARY KEY NOT NULL,
	"name" text NOT NULL,
	"email" text NOT NULL,
	"email_verified" boolean DEFAULT false NOT NULL,
	"image" text,
	"active" boolean DEFAULT true NOT NULL,
	"failed_login_attempts" integer DEFAULT 0 NOT NULL,
	"locked_until" timestamp with time zone,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL
);
--> statement-breakpoint
CREATE TABLE "user_branch" (
	"user_id" text NOT NULL,
	"branch_id" text NOT NULL,
	"assigned_by" text,
	"assigned_at" timestamp with time zone DEFAULT now() NOT NULL,
	CONSTRAINT "user_branch_user_id_branch_id_pk" PRIMARY KEY("user_id","branch_id")
);
--> statement-breakpoint
CREATE TABLE "user_role" (
	"user_id" text NOT NULL,
	"role_id" text NOT NULL,
	"assigned_by" text,
	"assigned_at" timestamp with time zone DEFAULT now() NOT NULL,
	CONSTRAINT "user_role_user_id_role_id_pk" PRIMARY KEY("user_id","role_id")
);
--> statement-breakpoint
CREATE TABLE "verification" (
	"id" text PRIMARY KEY NOT NULL,
	"identifier" text NOT NULL,
	"value" text NOT NULL,
	"expires_at" timestamp with time zone NOT NULL,
	"created_at" timestamp with time zone DEFAULT now() NOT NULL,
	"updated_at" timestamp with time zone DEFAULT now() NOT NULL
);
--> statement-breakpoint
ALTER TABLE "auth_account" ADD CONSTRAINT "auth_account_user_id_user_id_fk" FOREIGN KEY ("user_id") REFERENCES "public"."user"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "doc_counter" ADD CONSTRAINT "doc_counter_branch_id_branch_id_fk" FOREIGN KEY ("branch_id") REFERENCES "public"."branch"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "doc_ledger_event" ADD CONSTRAINT "doc_ledger_event_doc_id_doc_record_id_fk" FOREIGN KEY ("doc_id") REFERENCES "public"."doc_record"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "doc_ledger_event" ADD CONSTRAINT "doc_ledger_event_branch_id_branch_id_fk" FOREIGN KEY ("branch_id") REFERENCES "public"."branch"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "doc_ledger_event" ADD CONSTRAINT "doc_ledger_event_period_id_accounting_period_id_fk" FOREIGN KEY ("period_id") REFERENCES "public"."accounting_period"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "doc_record" ADD CONSTRAINT "doc_record_branch_id_branch_id_fk" FOREIGN KEY ("branch_id") REFERENCES "public"."branch"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "doc_record" ADD CONSTRAINT "doc_record_period_id_accounting_period_id_fk" FOREIGN KEY ("period_id") REFERENCES "public"."accounting_period"("id") ON DELETE restrict ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "role_permission" ADD CONSTRAINT "role_permission_role_id_role_id_fk" FOREIGN KEY ("role_id") REFERENCES "public"."role"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "session" ADD CONSTRAINT "session_user_id_user_id_fk" FOREIGN KEY ("user_id") REFERENCES "public"."user"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "user_branch" ADD CONSTRAINT "user_branch_user_id_user_id_fk" FOREIGN KEY ("user_id") REFERENCES "public"."user"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "user_branch" ADD CONSTRAINT "user_branch_branch_id_branch_id_fk" FOREIGN KEY ("branch_id") REFERENCES "public"."branch"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "user_role" ADD CONSTRAINT "user_role_user_id_user_id_fk" FOREIGN KEY ("user_id") REFERENCES "public"."user"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
ALTER TABLE "user_role" ADD CONSTRAINT "user_role_role_id_role_id_fk" FOREIGN KEY ("role_id") REFERENCES "public"."role"("id") ON DELETE cascade ON UPDATE no action;--> statement-breakpoint
CREATE UNIQUE INDEX "accounting_period_code_uidx" ON "accounting_period" USING btree ("code");--> statement-breakpoint
CREATE UNIQUE INDEX "app_config_key_eff_uidx" ON "app_config" USING btree ("category","key","effective_from");--> statement-breakpoint
CREATE INDEX "app_config_cat_idx" ON "app_config" USING btree ("category");--> statement-breakpoint
CREATE INDEX "audit_log_at_idx" ON "audit_log" USING btree ("at");--> statement-breakpoint
CREATE INDEX "audit_log_entity_idx" ON "audit_log" USING btree ("entity","entity_id");--> statement-breakpoint
CREATE INDEX "audit_log_branch_idx" ON "audit_log" USING btree ("branch_id");--> statement-breakpoint
CREATE INDEX "audit_log_actor_idx" ON "audit_log" USING btree ("actor_id");--> statement-breakpoint
CREATE INDEX "auth_account_user_id_idx" ON "auth_account" USING btree ("user_id");--> statement-breakpoint
CREATE UNIQUE INDEX "branch_code_uidx" ON "branch" USING btree ("code");--> statement-breakpoint
CREATE UNIQUE INDEX "doc_counter_uidx" ON "doc_counter" USING btree ("doc_type","branch_id","period");--> statement-breakpoint
CREATE UNIQUE INDEX "doc_ledger_event_doc_purpose_uidx" ON "doc_ledger_event" USING btree ("doc_id","purpose");--> statement-breakpoint
CREATE INDEX "doc_ledger_event_branch_idx" ON "doc_ledger_event" USING btree ("branch_id");--> statement-breakpoint
CREATE UNIQUE INDEX "doc_record_number_uidx" ON "doc_record" USING btree ("number");--> statement-breakpoint
CREATE INDEX "doc_record_branch_idx" ON "doc_record" USING btree ("branch_id");--> statement-breakpoint
CREATE INDEX "doc_record_status_idx" ON "doc_record" USING btree ("status");--> statement-breakpoint
CREATE INDEX "idempotency_scope_idx" ON "idempotency_key" USING btree ("scope");--> statement-breakpoint
CREATE INDEX "job_record_status_idx" ON "job_record" USING btree ("status");--> statement-breakpoint
CREATE INDEX "job_record_queue_idx" ON "job_record" USING btree ("queue");--> statement-breakpoint
CREATE UNIQUE INDEX "role_code_uidx" ON "role" USING btree ("code");--> statement-breakpoint
CREATE UNIQUE INDEX "role_perm_uidx" ON "role_permission" USING btree ("role_id","resource","action");--> statement-breakpoint
CREATE INDEX "role_perm_role_idx" ON "role_permission" USING btree ("role_id");--> statement-breakpoint
CREATE UNIQUE INDEX "session_token_uidx" ON "session" USING btree ("token");--> statement-breakpoint
CREATE INDEX "session_user_id_idx" ON "session" USING btree ("user_id");--> statement-breakpoint
CREATE UNIQUE INDEX "user_email_uidx" ON "user" USING btree ("email");