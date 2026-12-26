import "dotenv/config"
import { eq } from "drizzle-orm"
import { db } from "@/db"
import { jobRecord } from "@/db/schema"
import { runF0InvariantChecks } from "@/domain/system/invariants"
import { getBoss, QUEUES } from "@/domain/system/jobs"

async function main() {
  const boss = await getBoss()
  await boss.createQueue(QUEUES.INVARIANT_CHECK)
  await boss.createQueue(QUEUES.BACKUP_VERIFY)

  await boss.work(QUEUES.INVARIANT_CHECK, async (jobs) => {
    for (const job of jobs) {
      const data = job.data as { jobRecordId?: string }
      const recordId = data?.jobRecordId
      if (recordId) {
        await db
          .update(jobRecord)
          .set({ status: "active", updatedAt: new Date() })
          .where(eq(jobRecord.id, recordId))
      }
      try {
        const results = await runF0InvariantChecks()
        const failed = results.filter((r) => !r.ok)
        if (recordId) {
          await db
            .update(jobRecord)
            .set({
              status: failed.length === 0 ? "completed" : "failed",
              attempts: 1,
              lastError: failed.length > 0 ? JSON.stringify(failed) : null,
              updatedAt: new Date(),
            })
            .where(eq(jobRecord.id, recordId))
        }
      } catch (err) {
        if (recordId) {
          await db
            .update(jobRecord)
            .set({
              status: "failed",
              attempts: 1,
              lastError: err instanceof Error ? err.message : String(err),
              updatedAt: new Date(),
            })
            .where(eq(jobRecord.id, recordId))
        }
        throw err
      }
    }
  })

  console.log("[worker] Sirkula job worker listening on pg-boss queues")
}

main().catch((err) => {
  console.error("[worker] fatal:", err)
  process.exit(1)
})
