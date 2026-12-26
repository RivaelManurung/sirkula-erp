import crypto from "node:crypto"
import { and, asc, desc, eq, inArray, lte, sql } from "drizzle-orm"
import { db, type DbExecutor, type DbTx } from "@/db"
import {
  account,
  accountMapping,
  journalDraft,
  journalDraftLine,
  journalEntry,
  journalLine,
  openingArAp,
} from "@/db/schema"
import { authorize, type Actor } from "../auth/authorize"
import { writeAuditLog } from "../shared/audit"
import { ConflictError, NotFoundError, ValidationError } from "../shared/errors"
import { executeIdempotent } from "../shared/idempotency"
import { addMoney, assertMoneyString, cmpDecimal, isZeroDecimal, toDecimal } from "../shared/money"
import { allocateDocumentNumber } from "../system/numbering"
import { assertPeriodOpen } from "../system/period"

// ---- MD-08: Bagan Akun (COA) ----
export async function listAccounts(actor: Actor, executor: DbExecutor = db) {
  authorize(actor, "accounting:view")
  return executor.select().from(account).orderBy(asc(account.code))
}

export async function createAccount(
  actor: Actor,
  input: {
    code: string
    name: string
    type: "asset" | "liability" | "equity" | "revenue" | "expense"
    parentId?: string | null
    isGroup?: boolean
    isControl?: boolean
    controlType?: "inventory" | "receivable" | "payable" | "grni" | "tax" | null
    normalBalance?: "debit" | "credit"
  },
) {
  authorize(actor, "accounting:create")
  const code = input.code.trim()
  if (!code || !input.name.trim()) {
    throw new ValidationError("Kode dan nama akun wajib diisi.")
  }
  const defaultNormal = input.type === "asset" || input.type === "expense" ? "debit" : "credit"

  return db.transaction(async (tx: DbTx) => {
    const id = `acc_${crypto.randomUUID()}`
    const [created] = await tx
      .insert(account)
      .values({
        id,
        code,
        name: input.name.trim(),
        type: input.type,
        parentId: input.parentId || null,
        isGroup: input.isGroup ?? false,
        isControl: input.isControl ?? false,
        controlType: input.controlType ?? null,
        normalBalance: input.normalBalance ?? defaultNormal,
        active: true,
        verified: false,
      })
      .returning()

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "account.create",
      entity: "account",
      entityId: id,
      after: created,
    })
    return created
  })
}

// ---- MD-09: Pemetaan Akun ----
export async function listAccountMappings(actor: Actor, executor: DbExecutor = db) {
  authorize(actor, "accounting:view")
  return executor
    .select({
      id: accountMapping.id,
      key: accountMapping.key,
      label: accountMapping.label,
      accountId: accountMapping.accountId,
      accountCode: account.code,
      accountName: account.name,
      description: accountMapping.description,
      verified: accountMapping.verified,
    })
    .from(accountMapping)
    .innerJoin(account, eq(account.id, accountMapping.accountId))
    .orderBy(asc(accountMapping.key))
}

export async function getMappedAccountId(
  tx: DbExecutor,
  key: string,
): Promise<string> {
  const [m] = await tx
    .select({ accountId: accountMapping.accountId })
    .from(accountMapping)
    .where(eq(accountMapping.key, key))
  if (!m) {
    throw new ValidationError(`Pemetaan akun "${key}" belum dikonfigurasi di Pengaturan > Pemetaan Akun.`)
  }
  return m.accountId
}

export async function updateAccountMapping(
  actor: Actor,
  key: string,
  accountId: string,
) {
  authorize(actor, "accounting:create")
  return db.transaction(async (tx: DbTx) => {
    const [existing] = await tx.select().from(accountMapping).where(eq(accountMapping.key, key))
    if (!existing) throw new NotFoundError(`Pemetaan akun ${key} tidak ditemukan.`)
    const [acc] = await tx.select().from(account).where(eq(account.id, accountId))
    if (!acc || acc.isGroup) {
      throw new ValidationError("Akun tujuan tidak valid atau masih berupa grup.")
    }
    const [updated] = await tx
      .update(accountMapping)
      .set({ accountId, updatedBy: actor.id, updatedAt: new Date() })
      .where(eq(accountMapping.id, existing.id))
      .returning()

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "account_mapping.update",
      entity: "account_mapping",
      entityId: existing.id,
      before: existing,
      after: updated,
    })
    return updated
  })
}

// ---- FIN-01: Internal Ledger Writer (dipanggil hanya dari src/domain/) ----
export interface JournalLineInput {
  accountId: string
  branchId: string
  partyId?: string | null
  departmentId?: string | null
  projectId?: string | null
  debit: string
  credit: string
  description?: string | null
}

export async function writeJournalEntryInTx(
  tx: DbTx,
  actor: Actor,
  input: {
    docType: string
    branchId: string
    postingDate: string
    periodId: string
    sourceType: string
    sourceId: string
    purpose: "post" | "reverse"
    description: string
    reversesId?: string | null
    lines: JournalLineInput[]
  },
) {
  if (input.lines.length < 2) {
    throw new ValidationError("Jurnal harus memiliki minimal 2 baris.")
  }

  let totalDebit = "0.00"
  let totalCredit = "0.00"
  const normalized = input.lines.map((l, idx) => {
    const d = assertMoneyString(l.debit, "debit")
    const c = assertMoneyString(l.credit, "kredit")
    const dZero = isZeroDecimal(d)
    const cZero = isZeroDecimal(c)
    if (dZero === cZero) {
      throw new ValidationError(`Baris ${idx + 1}: isi salah satu antara debit atau kredit (> 0).`)
    }
    totalDebit = addMoney(totalDebit, d)
    totalCredit = addMoney(totalCredit, c)
    return {
      ...l,
      debit: d,
      credit: c,
      amountCurrency: dZero ? c : d,
      lineNo: idx + 1,
    }
  })

  if (cmpDecimal(totalDebit, totalCredit) !== 0) {
    throw new ValidationError(
      `Jurnal tidak seimbang: total debit ${totalDebit} <> total kredit ${totalCredit}.`,
    )
  }

  const number = await allocateDocumentNumber(tx, {
    docType: input.docType,
    branchId: input.branchId,
    postingDate: input.postingDate,
  })

  const entryId = `je_${crypto.randomUUID()}`
  const [entry] = await tx
    .insert(journalEntry)
    .values({
      id: entryId,
      number,
      branchId: input.branchId,
      postingDate: input.postingDate,
      periodId: input.periodId,
      sourceType: input.sourceType,
      sourceId: input.sourceId,
      purpose: input.purpose,
      description: input.description,
      reversesId: input.reversesId ?? null,
      createdBy: actor.id,
    })
    .returning()

  await tx.insert(journalLine).values(
    normalized.map((l) => ({
      id: `jl_${crypto.randomUUID()}`,
      entryId,
      lineNo: l.lineNo,
      accountId: l.accountId,
      branchId: l.branchId,
      partyId: l.partyId ?? null,
      departmentId: l.departmentId ?? null,
      projectId: l.projectId ?? null,
      currency: "IDR",
      exchangeRate: "1.00000000",
      amountCurrency: l.amountCurrency,
      debit: l.debit,
      credit: l.credit,
      description: l.description ?? null,
    })),
  )

  return entry
}

// ---- FIN-02: Jurnal Umum Manual (BR-08: tolak akun kontrol/persediaan) ----
export async function listJournalDrafts(actor: Actor, executor: DbExecutor = db) {
  authorize(actor, "accounting:view")
  if (actor.branchIds.length === 0) return []
  return executor
    .select()
    .from(journalDraft)
    .where(inArray(journalDraft.branchId, actor.branchIds))
    .orderBy(desc(journalDraft.createdAt))
    .limit(200)
}

export async function listJournalEntries(
  actor: Actor,
  branchId?: string | null,
  executor: DbExecutor = db,
) {
  authorize(actor, "accounting:view", branchId ?? undefined)
  if (actor.branchIds.length === 0) return []
  const whereClause = branchId
    ? eq(journalEntry.branchId, branchId)
    : inArray(journalEntry.branchId, actor.branchIds)
  return executor
    .select()
    .from(journalEntry)
    .where(whereClause)
    .orderBy(desc(journalEntry.postingDate), desc(journalEntry.createdAt))
    .limit(200)
}

export async function createJournalDraft(
  actor: Actor,
  input: {
    docType?: "JOURNAL" | "OPENING_BALANCE"
    branchId: string
    docDate: string
    postingDate: string
    description: string
    lines: JournalLineInput[]
  },
) {
  authorize(actor, "accounting:create", input.branchId)
  if (!input.description.trim()) {
    throw new ValidationError("Keterangan jurnal wajib diisi.")
  }
  if (input.lines.length < 2) {
    throw new ValidationError("Jurnal minimal memiliki 2 baris.")
  }

  const docType = input.docType ?? "JOURNAL"

  return db.transaction(async (tx: DbTx) => {
    const accountIds = [...new Set(input.lines.map((l) => l.accountId))]
    const accRows = await tx.select().from(account).where(inArray(account.id, accountIds))
    const accMap = new Map(accRows.map((a) => [a.id, a]))

    let totalDebit = "0.00"
    let totalCredit = "0.00"
    for (let i = 0; i < input.lines.length; i++) {
      const l = input.lines[i]
      const acc = accMap.get(l.accountId)
      if (!acc) throw new ValidationError(`Baris ${i + 1}: akun tidak ditemukan.`)
      if (acc.isGroup) throw new ValidationError(`Baris ${i + 1}: tidak boleh memposting ke akun grup (${acc.code}).`)

      // BR-08: Jurnal manual dilarang ke akun kontrol/persediaan/piutang/utang/GRNI
      if (docType === "JOURNAL" && acc.isControl) {
        throw new ValidationError(
          `BR-08: Jurnal manual dilarang memposting ke akun kontrol/persediaan (${acc.code} ${acc.name}).`,
        )
      }

      const d = assertMoneyString(l.debit, "debit")
      const c = assertMoneyString(l.credit, "kredit")
      if (isZeroDecimal(d) === isZeroDecimal(c)) {
        throw new ValidationError(`Baris ${i + 1}: isi salah satu antara debit atau kredit (> 0).`)
      }
      totalDebit = addMoney(totalDebit, d)
      totalCredit = addMoney(totalCredit, c)
    }

    if (cmpDecimal(totalDebit, totalCredit) !== 0) {
      throw new ValidationError(
        `Jurnal tidak seimbang: debit ${totalDebit} <> kredit ${totalCredit}.`,
      )
    }

    const id = `jdr_${crypto.randomUUID()}`
    const [created] = await tx
      .insert(journalDraft)
      .values({
        id,
        docType,
        branchId: input.branchId,
        docDate: input.docDate,
        postingDate: input.postingDate,
        status: "draft",
        version: 1,
        description: input.description.trim(),
        createdBy: actor.id,
      })
      .returning()

    await tx.insert(journalDraftLine).values(
      input.lines.map((l, idx) => ({
        id: `jdl_${crypto.randomUUID()}`,
        draftId: id,
        lineNo: idx + 1,
        accountId: l.accountId,
        branchId: l.branchId || input.branchId,
        partyId: l.partyId ?? null,
        departmentId: l.departmentId ?? null,
        projectId: l.projectId ?? null,
        description: l.description ?? null,
        debit: assertMoneyString(l.debit),
        credit: assertMoneyString(l.credit),
      })),
    )

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "journal_draft.create",
      entity: "journal_draft",
      entityId: id,
      branchId: input.branchId,
      after: created,
    })
    return created
  })
}

export async function postJournalDraft(
  actor: Actor,
  draftId: string,
  idempotencyKey?: string | null,
) {
  return db.transaction(async (tx: DbTx) => {
    const result = await executeIdempotent(
      tx,
      {
        key: idempotencyKey,
        scope: `journal_draft.post:${draftId}`,
        actorId: actor.id,
        requestPayload: { draftId },
      },
      async () => {
        const [draft] = await tx
          .select()
          .from(journalDraft)
          .where(eq(journalDraft.id, draftId))
          .for("update")
        if (!draft) throw new NotFoundError("Draft jurnal tidak ditemukan.")
        authorize(actor, "accounting:post", draft.branchId)
        if (draft.status !== "draft") {
          throw new ConflictError(`Jurnal tidak bisa diposting dari status ${draft.status}.`)
        }

        const period = await assertPeriodOpen(draft.postingDate, tx)
        const lines = await tx
          .select()
          .from(journalDraftLine)
          .where(eq(journalDraftLine.draftId, draftId))
          .orderBy(asc(journalDraftLine.lineNo))

        const entry = await writeJournalEntryInTx(tx, actor, {
          docType: draft.docType,
          branchId: draft.branchId,
          postingDate: draft.postingDate,
          periodId: period.id,
          sourceType: draft.docType,
          sourceId: draft.id,
          purpose: "post",
          description: draft.description,
          lines: lines.map((l) => ({
            accountId: l.accountId,
            branchId: l.branchId,
            partyId: l.partyId,
            departmentId: l.departmentId,
            projectId: l.projectId,
            debit: l.debit,
            credit: l.credit,
            description: l.description,
          })),
        })

        const [updated] = await tx
          .update(journalDraft)
          .set({
            status: "posted",
            number: entry.number,
            periodId: period.id,
            journalEntryId: entry.id,
            version: draft.version + 1,
            postedBy: actor.id,
            postedAt: new Date(),
            updatedAt: new Date(),
          })
          .where(eq(journalDraft.id, draftId))
          .returning()

        await writeAuditLog(tx, {
          actorId: actor.id,
          actorEmail: actor.email,
          action: "journal_draft.post",
          entity: "journal_draft",
          entityId: draftId,
          branchId: draft.branchId,
          before: { status: draft.status },
          after: { status: updated.status, number: entry.number, journalEntryId: entry.id },
        })
        return updated
      },
    )
    return result.data
  })
}

// ---- FIN-14: Reversal Jurnal ----
export async function reverseJournalEntry(
  actor: Actor,
  draftId: string,
  reason: string,
) {
  const trimmedReason = reason.trim()
  if (trimmedReason.length < 3) {
    throw new ValidationError("Alasan pembalikan jurnal wajib diisi.")
  }

  return db.transaction(async (tx: DbTx) => {
    const [draft] = await tx
      .select()
      .from(journalDraft)
      .where(eq(journalDraft.id, draftId))
      .for("update")
    if (!draft) throw new NotFoundError("Jurnal tidak ditemukan.")
    authorize(actor, "accounting:cancel", draft.branchId)
    if (draft.status !== "posted" || !draft.journalEntryId) {
      throw new ConflictError("Hanya jurnal berstatus posted yang dapat dibalik.")
    }

    const period = await assertPeriodOpen(draft.postingDate, tx)
    const origLines = await tx
      .select()
      .from(journalLine)
      .where(eq(journalLine.entryId, draft.journalEntryId))
      .orderBy(asc(journalLine.lineNo))

    const reversal = await writeJournalEntryInTx(tx, actor, {
      docType: draft.docType,
      branchId: draft.branchId,
      postingDate: draft.postingDate,
      periodId: period.id,
      sourceType: draft.docType,
      sourceId: draft.id,
      purpose: "reverse",
      description: `Reversal ${draft.number}: ${trimmedReason}`,
      reversesId: draft.journalEntryId,
      lines: origLines.map((l) => ({
        accountId: l.accountId,
        branchId: l.branchId,
        partyId: l.partyId,
        departmentId: l.departmentId,
        projectId: l.projectId,
        debit: l.credit,
        credit: l.debit,
        description: `Balik: ${l.description ?? draft.description}`,
      })),
    })

    const [updated] = await tx
      .update(journalDraft)
      .set({
        status: "cancelled",
        reversalEntryId: reversal.id,
        cancelReason: trimmedReason,
        version: draft.version + 1,
        cancelledBy: actor.id,
        cancelledAt: new Date(),
        updatedAt: new Date(),
      })
      .where(eq(journalDraft.id, draftId))
      .returning()

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "journal_draft.reverse",
      entity: "journal_draft",
      entityId: draftId,
      branchId: draft.branchId,
      reason: trimmedReason,
      after: { status: "cancelled", reversalEntryId: reversal.id },
    })
    return updated
  })
}

// ---- FIN-03: Neraca Saldo (per tanggal potong & cabang) ----
export async function getTrialBalance(
  actor: Actor,
  options: { asOfDate: string; branchId?: string | null },
  executor: DbExecutor = db,
) {
  authorize(actor, "accounting:view", options.branchId ?? undefined)
  const branchFilter = options.branchId
    ? sql`AND journal_line.branch_id = ${options.branchId}`
    : actor.branchIds.length > 0
      ? sql`AND ${inArray(journalLine.branchId, actor.branchIds)}`
      : sql`AND 1=0`

  const res = await executor.execute(sql`
    SELECT a.id AS account_id,
           a.code,
           a.name,
           a.type,
           a.normal_balance,
           COALESCE(SUM(journal_line.debit), 0)::text AS total_debit,
           COALESCE(SUM(journal_line.credit), 0)::text AS total_credit
    FROM account a
    LEFT JOIN journal_line ON journal_line.account_id = a.id
    LEFT JOIN journal_entry je ON je.id = journal_line.entry_id AND je.posting_date <= ${options.asOfDate}
    WHERE a.is_group = false
      AND (journal_line.id IS NULL OR (je.id IS NOT NULL ${branchFilter}))
    GROUP BY a.id, a.code, a.name, a.type, a.normal_balance
    HAVING COALESCE(SUM(journal_line.debit), 0) <> 0 OR COALESCE(SUM(journal_line.credit), 0) <> 0
    ORDER BY a.code ASC
  `)

  let sumDebit = toDecimal("0.00")
  let sumCredit = toDecimal("0.00")
  const rows = (res.rows as Array<Record<string, string>>).map((r) => {
    const d = toDecimal(r.total_debit)
    const c = toDecimal(r.total_credit)
    sumDebit = sumDebit.plus(d)
    sumCredit = sumCredit.plus(c)
    const balance = d.minus(c).toFixed(2)
    return {
      accountId: r.account_id,
      code: r.code,
      name: r.name,
      type: r.type,
      normalBalance: r.normal_balance,
      debit: d.toFixed(2),
      credit: c.toFixed(2),
      balance,
    }
  })

  return {
    asOfDate: options.asOfDate,
    branchId: options.branchId ?? null,
    rows,
    totalDebit: sumDebit.toFixed(2),
    totalCredit: sumCredit.toFixed(2),
    balanced: sumDebit.equals(sumCredit),
  }
}

// ---- FIN-04: Saldo Awal Piutang/Utang ----
export async function listOpeningArAp(actor: Actor, executor: DbExecutor = db) {
  authorize(actor, "accounting:view")
  if (actor.branchIds.length === 0) return []
  return executor
    .select()
    .from(openingArAp)
    .where(inArray(openingArAp.branchId, actor.branchIds))
    .orderBy(desc(openingArAp.docDate))
}

export async function createOpeningArAp(
  actor: Actor,
  input: {
    type: "receivable" | "payable"
    partyId: string
    branchId: string
    docNumber: string
    docDate: string
    dueDate: string
    amount: string
  },
) {
  authorize(actor, "accounting:post", input.branchId)
  const amount = assertMoneyString(input.amount, "nominal")
  if (cmpDecimal(amount, "0.00") <= 0) {
    throw new ValidationError("Nominal saldo awal harus lebih besar dari nol.")
  }

  return db.transaction(async (tx: DbTx) => {
    const period = await assertPeriodOpen(input.docDate, tx)
    const equityAccId = await getMappedAccountId(tx, "opening_equity")
    const ctrlAccId = await getMappedAccountId(
      tx,
      input.type === "receivable" ? "receivable_default" : "payable_default",
    )

    const id = `oa_${crypto.randomUUID()}`
    const lines: JournalLineInput[] =
      input.type === "receivable"
        ? [
            { accountId: ctrlAccId, branchId: input.branchId, partyId: input.partyId, debit: amount, credit: "0.00", description: `Saldo awal piutang ${input.docNumber}` },
            { accountId: equityAccId, branchId: input.branchId, debit: "0.00", credit: amount, description: `Ekuitas saldo awal ${input.docNumber}` },
          ]
        : [
            { accountId: equityAccId, branchId: input.branchId, debit: amount, credit: "0.00", description: `Ekuitas saldo awal ${input.docNumber}` },
            { accountId: ctrlAccId, branchId: input.branchId, partyId: input.partyId, debit: "0.00", credit: amount, description: `Saldo awal utang ${input.docNumber}` },
          ]

    const je = await writeJournalEntryInTx(tx, actor, {
      docType: "OPENING_BALANCE",
      branchId: input.branchId,
      postingDate: input.docDate,
      periodId: period.id,
      sourceType: "OPENING_AR_AP",
      sourceId: id,
      purpose: "post",
      description: `Saldo awal ${input.type === "receivable" ? "piutang" : "utang"} ${input.docNumber}`,
      lines,
    })

    const [created] = await tx
      .insert(openingArAp)
      .values({
        id,
        type: input.type,
        partyId: input.partyId,
        branchId: input.branchId,
        docNumber: input.docNumber.trim(),
        docDate: input.docDate,
        dueDate: input.dueDate,
        amount,
        remainingAmount: amount,
        journalEntryId: je.id,
        status: "open",
        createdBy: actor.id,
      })
      .returning()

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "opening_ar_ap.create",
      entity: "opening_ar_ap",
      entityId: id,
      branchId: input.branchId,
      after: created,
    })
    return created
  })
}

export async function getJournalEntryLines(
  actor: Actor,
  entryId: string,
  executor: DbExecutor = db,
) {
  authorize(actor, "accounting:view")
  const [entry] = await executor.select().from(journalEntry).where(eq(journalEntry.id, entryId))
  if (!entry) throw new NotFoundError("Jurnal tidak ditemukan.")
  authorize(actor, "accounting:view", entry.branchId)
  const lines = await executor
    .select({
      id: journalLine.id,
      lineNo: journalLine.lineNo,
      accountCode: account.code,
      accountName: account.name,
      debit: journalLine.debit,
      credit: journalLine.credit,
      description: journalLine.description,
    })
    .from(journalLine)
    .innerJoin(account, eq(account.id, journalLine.accountId))
    .where(eq(journalLine.entryId, entryId))
    .orderBy(asc(journalLine.lineNo))
  return { entry, lines }
}
