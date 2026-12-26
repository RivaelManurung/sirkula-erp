import crypto from "node:crypto"
import type { DbExecutor } from "@/db"
import { auditLog } from "@/db/schema"

export interface AuditInput {
  actorId?: string | null
  actorEmail?: string | null
  action: string
  entity: string
  entityId?: string | null
  branchId?: string | null
  before?: unknown
  after?: unknown
  reason?: string | null
  requestId?: string | null
  ip?: string | null
}

const SENSITIVE_KEYS = new Set([
  "password",
  "token",
  "accessToken",
  "refreshToken",
  "idToken",
  "secret",
  "passphrase",
])

function redact(value: unknown): unknown {
  if (value === null || value === undefined) return value
  if (Array.isArray(value)) return value.map(redact)
  if (typeof value === "object") {
    const out: Record<string, unknown> = {}
    for (const [k, v] of Object.entries(value as Record<string, unknown>)) {
      out[k] = SENSITIVE_KEYS.has(k) ? "[REDACTED]" : redact(v)
    }
    return out
  }
  return value
}

export async function writeAuditLog(executor: DbExecutor, input: AuditInput): Promise<string> {
  const id = `aud_${crypto.randomUUID()}`
  await executor.insert(auditLog).values({
    id,
    actorId: input.actorId ?? null,
    actorEmail: input.actorEmail ?? null,
    action: input.action,
    entity: input.entity,
    entityId: input.entityId ?? null,
    branchId: input.branchId ?? null,
    before: input.before === undefined ? null : redact(input.before),
    after: input.after === undefined ? null : redact(input.after),
    reason: input.reason ?? null,
    requestId: input.requestId ?? null,
    ip: input.ip ?? null,
  })
  return id
}
