import crypto from "node:crypto"
import { desc, eq } from "drizzle-orm"
import { PgBoss } from "pg-boss"
import { db, getDatabaseUrl, type DbExecutor } from "@/db"
import { jobRecord } from "@/db/schema"
import { authorize, type Actor } from "../auth/authorize"
import { writeAuditLog } from "../shared/audit"
import { NotFoundError } from "../shared/errors"

export const QUEUES = {
  INVARIANT_CHECK: "system.invariant_check",
  BACKUP_VERIFY: "system.backup_verify",
} as const

let bossInstance: PgBoss | null = null

export async function getBoss(): Promise<PgBoss> {
  if (!bossInstance) {
    bossInstance = new PgBoss({
      connectionString: process.env.DATABASE_MIGRATE_URL ?? getDatabaseUrl(),
      schema: "pgboss",
    })
    bossInstance.on("error", (err) => {
      console.error("[pg-boss] error:", err)
    })
    await bossInstance.start()
  }
  return bossInstance
}

export async function enqueueJob(
  actor: Actor,
  queue: string,
  payload: Record<string, unknown> = {},
) {
  authorize(actor, "admin_settings:post")
  const id = `job_${crypto.randomUUID()}`

  let bossJobId: string | null = null
  try {
    const boss = await getBoss()
    await boss.createQueue(queue)
    bossJobId = await boss.send(queue, { ...payload, jobRecordId: id }, { retryLimit: 3 })
  } catch (err) {
    // Keep job visible in admin screen even if pg-boss isn't running yet
    const [failed] = await db
      .insert(jobRecord)
      .values({
        id,
        queue,
        bossJobId: null,
        payload,
        status: "failed",
        attempts: 1,
        maxAttempts: 3,
        lastError: err instanceof Error ? err.message : String(err),
        createdBy: actor.id,
      })
      .returning()
    return failed
  }

  const [created] = await db
    .insert(jobRecord)
    .values({
      id,
      queue,
      bossJobId,
      payload,
      status: "queued",
      attempts: 0,
      maxAttempts: 3,
      createdBy: actor.id,
    })
    .returning()

  await writeAuditLog(db, {
    actorId: actor.id,
    actorEmail: actor.email,
    action: "job.enqueue",
    entity: "job_record",
    entityId: id,
    after: { queue, bossJobId, status: "queued" },
  })
  return created
}

export async function listJobs(actor: Actor, executor: DbExecutor = db) {
  authorize(actor, "admin_settings:view")
  return executor.select().from(jobRecord).orderBy(desc(jobRecord.createdAt)).limit(100)
}

export async function retryJob(actor: Actor, jobId: string) {
  authorize(actor, "admin_settings:post")
  const [existing] = await db.select().from(jobRecord).where(eq(jobRecord.id, jobId))
  if (!existing) throw new NotFoundError("Job tidak ditemukan.")

  let bossJobId: string | null = existing.bossJobId
  try {
    const boss = await getBoss()
    await boss.createQueue(existing.queue)
    bossJobId = await boss.send(
      existing.queue,
      { ...(existing.payload as Record<string, unknown>), jobRecordId: existing.id },
      { retryLimit: existing.maxAttempts },
    )
  } catch (err) {
    const [updated] = await db
      .update(jobRecord)
      .set({
        status: "failed",
        attempts: existing.attempts + 1,
        lastError: err instanceof Error ? err.message : String(err),
        updatedAt: new Date(),
      })
      .where(eq(jobRecord.id, jobId))
      .returning()
    return updated
  }

  const [updated] = await db
    .update(jobRecord)
    .set({
      bossJobId,
      status: "queued",
      lastError: null,
      updatedAt: new Date(),
    })
    .where(eq(jobRecord.id, jobId))
    .returning()

  await writeAuditLog(db, {
    actorId: actor.id,
    actorEmail: actor.email,
    action: "job.retry",
    entity: "job_record",
    entityId: jobId,
    before: { status: existing.status },
    after: { status: "queued", bossJobId },
  })
  return updated
}
