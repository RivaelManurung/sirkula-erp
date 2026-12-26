import crypto from "node:crypto"
import { eq } from "drizzle-orm"
import type { DbTx } from "@/db"
import { idempotencyKey } from "@/db/schema"
import { ConflictError } from "./errors"

export function hashRequestPayload(payload: unknown): string {
  return crypto
    .createHash("sha256")
    .update(JSON.stringify(payload ?? null))
    .digest("hex")
}

/**
 * AC-09: Jalankan operasi posting di dalam transaksi dengan jaminan idempotency key.
 * Jika key yang sama sudah selesai dengan payload yang sama, kembalikan respons tersimpan.
 */
export async function executeIdempotent<T>(
  tx: DbTx,
  options: {
    key?: string | null
    scope: string
    actorId: string
    requestPayload: unknown
  },
  work: () => Promise<T>,
): Promise<{ replayed: boolean; data: T }> {
  const key = options.key?.trim()
  if (!key) {
    const data = await work()
    return { replayed: false, data }
  }

  const requestHash = hashRequestPayload(options.requestPayload)
  const scopedKey = `${options.scope}:${key}`

  const inserted = await tx
    .insert(idempotencyKey)
    .values({
      key: scopedKey,
      scope: options.scope,
      actorId: options.actorId,
      requestHash,
      status: "processing",
    })
    .onConflictDoNothing({ target: idempotencyKey.key })
    .returning()

  if (inserted.length === 0) {
    const [existing] = await tx
      .select()
      .from(idempotencyKey)
      .where(eq(idempotencyKey.key, scopedKey))
      .for("update")

    if (existing) {
      if (existing.requestHash !== requestHash) {
        throw new ConflictError(
          "Idempotency key sudah digunakan untuk payload berbeda.",
          "IDEMPOTENCY_CONFLICT",
        )
      }
      if (existing.status === "completed" && existing.responseBody !== null) {
        return { replayed: true, data: existing.responseBody as T }
      }
    }
    throw new ConflictError(
      "Permintaan dengan idempotency key ini sedang diproses.",
      "IDEMPOTENCY_IN_PROGRESS",
    )
  }

  const data = await work()

  await tx
    .update(idempotencyKey)
    .set({
      status: "completed",
      responseCode: 200,
      responseBody: data as Record<string, unknown>,
    })
    .where(eq(idempotencyKey.key, scopedKey))

  return { replayed: false, data }
}
