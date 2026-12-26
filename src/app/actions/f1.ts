"use server"

import { revalidatePath } from "next/cache"
import { requireActor } from "@/domain/auth/authorize"
import { isAppError } from "@/domain/shared/errors"
import {
  addItemBarcode,
  addItemUomConversion,
  addTaxRate,
  createDimension,
  createItem,
  createParty,
  createWarehouse,
} from "@/domain/master/service"
import {
  createAccount,
  createJournalDraft,
  createOpeningArAp,
  postJournalDraft,
  reverseJournalEntry,
  updateAccountMapping,
} from "@/domain/accounting/service"
import {
  createStockDocument,
  createStockTransfer,
  dispatchStockTransfer,
  postStockDocument,
  receiveStockTransfer,
} from "@/domain/inventory/service"
import { commitImportBatch } from "@/domain/system/import-service"
import { runAllInvariantChecks } from "@/domain/system/invariants"

type ActionResult<T = unknown> =
  | { ok: true; data: T }
  | { ok: false; error: string; code?: string }

function handleError(err: unknown): { ok: false; error: string; code?: string } {
  if (isAppError(err)) return { ok: false, error: err.message, code: err.code }
  if (err instanceof Error) return { ok: false, error: err.message }
  return { ok: false, error: "Terjadi kesalahan pada server." }
}

// ---- Master ----
export async function createWarehouseAction(input: Parameters<typeof createWarehouse>[1]): Promise<ActionResult> {
  try {
    const actor = await requireActor()
    const data = await createWarehouse(actor, input)
    revalidatePath("/persediaan/gudang")
    return { ok: true, data }
  } catch (e) {
    return handleError(e)
  }
}

export async function createItemAction(input: Parameters<typeof createItem>[1]): Promise<ActionResult> {
  try {
    const actor = await requireActor()
    const data = await createItem(actor, input)
    revalidatePath("/persediaan/barang")
    return { ok: true, data }
  } catch (e) {
    return handleError(e)
  }
}

export async function addItemUomAction(input: Parameters<typeof addItemUomConversion>[1]): Promise<ActionResult> {
  try {
    const actor = await requireActor()
    const data = await addItemUomConversion(actor, input)
    revalidatePath("/persediaan/barang")
    return { ok: true, data }
  } catch (e) {
    return handleError(e)
  }
}

export async function addItemBarcodeAction(input: Parameters<typeof addItemBarcode>[1]): Promise<ActionResult> {
  try {
    const actor = await requireActor()
    const data = await addItemBarcode(actor, input)
    revalidatePath("/persediaan/barang")
    return { ok: true, data }
  } catch (e) {
    return handleError(e)
  }
}

export async function createPartyAction(input: Parameters<typeof createParty>[1]): Promise<ActionResult> {
  try {
    const actor = await requireActor()
    const data = await createParty(actor, input)
    revalidatePath("/kontak")
    return { ok: true, data }
  } catch (e) {
    return handleError(e)
  }
}

export async function addTaxRateAction(input: Parameters<typeof addTaxRate>[1]): Promise<ActionResult> {
  try {
    const actor = await requireActor()
    const data = await addTaxRate(actor, input)
    revalidatePath("/pengaturan/pajak")
    return { ok: true, data }
  } catch (e) {
    return handleError(e)
  }
}

export async function createDimensionAction(input: Parameters<typeof createDimension>[1]): Promise<ActionResult> {
  try {
    const actor = await requireActor()
    const data = await createDimension(actor, input)
    revalidatePath("/keuangan/akun")
    return { ok: true, data }
  } catch (e) {
    return handleError(e)
  }
}

// ---- Accounting ----
export async function createAccountAction(input: Parameters<typeof createAccount>[1]): Promise<ActionResult> {
  try {
    const actor = await requireActor()
    const data = await createAccount(actor, input)
    revalidatePath("/keuangan/akun")
    return { ok: true, data }
  } catch (e) {
    return handleError(e)
  }
}

export async function updateAccountMappingAction(key: string, accountId: string): Promise<ActionResult> {
  try {
    const actor = await requireActor()
    const data = await updateAccountMapping(actor, key, accountId)
    revalidatePath("/pengaturan/pemetaan-akun")
    return { ok: true, data }
  } catch (e) {
    return handleError(e)
  }
}

export async function createJournalDraftAction(input: Parameters<typeof createJournalDraft>[1]): Promise<ActionResult> {
  try {
    const actor = await requireActor()
    const data = await createJournalDraft(actor, input)
    revalidatePath("/keuangan/jurnal")
    return { ok: true, data }
  } catch (e) {
    return handleError(e)
  }
}

export async function postJournalDraftAction(draftId: string, idempotencyKey?: string): Promise<ActionResult> {
  try {
    const actor = await requireActor()
    const data = await postJournalDraft(actor, draftId, idempotencyKey)
    revalidatePath("/keuangan/jurnal")
    revalidatePath("/keuangan/neraca-saldo")
    return { ok: true, data }
  } catch (e) {
    return handleError(e)
  }
}

export async function reverseJournalDraftAction(draftId: string, reason: string): Promise<ActionResult> {
  try {
    const actor = await requireActor()
    const data = await reverseJournalEntry(actor, draftId, reason)
    revalidatePath("/keuangan/jurnal")
    revalidatePath("/keuangan/neraca-saldo")
    return { ok: true, data }
  } catch (e) {
    return handleError(e)
  }
}

export async function createOpeningArApAction(input: Parameters<typeof createOpeningArAp>[1]): Promise<ActionResult> {
  try {
    const actor = await requireActor()
    const data = await createOpeningArAp(actor, input)
    revalidatePath("/keuangan/neraca-saldo")
    return { ok: true, data }
  } catch (e) {
    return handleError(e)
  }
}

// ---- Inventory ----
export async function createStockDocumentAction(input: Parameters<typeof createStockDocument>[1]): Promise<ActionResult> {
  try {
    const actor = await requireActor()
    const data = await createStockDocument(actor, input)
    revalidatePath("/persediaan/dokumen")
    return { ok: true, data }
  } catch (e) {
    return handleError(e)
  }
}

export async function postStockDocumentAction(docId: string, idempotencyKey?: string): Promise<ActionResult> {
  try {
    const actor = await requireActor()
    const data = await postStockDocument(actor, docId, idempotencyKey)
    revalidatePath("/persediaan/dokumen")
    revalidatePath("/persediaan/stok")
    revalidatePath("/keuangan/jurnal")
    revalidatePath("/keuangan/neraca-saldo")
    return { ok: true, data }
  } catch (e) {
    return handleError(e)
  }
}

export async function createStockTransferAction(input: Parameters<typeof createStockTransfer>[1]): Promise<ActionResult> {
  try {
    const actor = await requireActor()
    const data = await createStockTransfer(actor, input)
    revalidatePath("/persediaan/transfer")
    return { ok: true, data }
  } catch (e) {
    return handleError(e)
  }
}

export async function dispatchStockTransferAction(
  transferId: string,
  dispatchDate: string,
  idempotencyKey?: string,
): Promise<ActionResult> {
  try {
    const actor = await requireActor()
    const data = await dispatchStockTransfer(actor, transferId, dispatchDate, idempotencyKey)
    revalidatePath("/persediaan/transfer")
    revalidatePath("/persediaan/stok")
    return { ok: true, data }
  } catch (e) {
    return handleError(e)
  }
}

export async function receiveStockTransferAction(input: Parameters<typeof receiveStockTransfer>[1]): Promise<ActionResult> {
  try {
    const actor = await requireActor()
    const data = await receiveStockTransfer(actor, input)
    revalidatePath("/persediaan/transfer")
    revalidatePath("/persediaan/stok")
    return { ok: true, data }
  } catch (e) {
    return handleError(e)
  }
}

// ---- Import & Invariants ----
export async function commitImportBatchAction(batchId: string): Promise<ActionResult> {
  try {
    const actor = await requireActor()
    const data = await commitImportBatch(actor, batchId)
    revalidatePath("/pengaturan/impor")
    revalidatePath("/persediaan/dokumen")
    return { ok: true, data }
  } catch (e) {
    return handleError(e)
  }
}

export async function runInvariantsAction(): Promise<ActionResult> {
  try {
    const actor = await requireActor()
    if (!actor.permissions.has("admin_settings:view")) {
      return { ok: false, error: "Izin diperlukan: admin_settings:view.", code: "FORBIDDEN" }
    }
    const data = await runAllInvariantChecks()
    return { ok: true, data }
  } catch (e) {
    return handleError(e)
  }
}
