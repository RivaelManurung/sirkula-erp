import { eq, sql } from "drizzle-orm"
import { db, type DbExecutor } from "@/db"
import { session, user } from "@/db/schema"
import { writeAuditLog } from "../shared/audit"

export const MAX_FAILED_LOGIN_ATTEMPTS = 5
export const LOCKOUT_MINUTES = 15

export async function checkLoginLockout(
  email: string,
  executor: DbExecutor = db,
): Promise<{ locked: boolean; lockedUntil: Date | null; userId: string | null }> {
  const normalized = email.trim().toLowerCase()
  const [u] = await executor
    .select({
      id: user.id,
      lockedUntil: user.lockedUntil,
      active: user.active,
    })
    .from(user)
    .where(eq(user.email, normalized))

  if (!u) return { locked: false, lockedUntil: null, userId: null }
  if (!u.active) return { locked: true, lockedUntil: null, userId: u.id }
  if (u.lockedUntil && u.lockedUntil.getTime() > Date.now()) {
    return { locked: true, lockedUntil: u.lockedUntil, userId: u.id }
  }
  return { locked: false, lockedUntil: null, userId: u.id }
}

export async function recordFailedLogin(
  email: string,
  ip?: string | null,
  executor: DbExecutor = db,
): Promise<{ attempts: number; lockedUntil: Date | null }> {
  const normalized = email.trim().toLowerCase()
  const [u] = await executor
    .select({ id: user.id, failedLoginAttempts: user.failedLoginAttempts })
    .from(user)
    .where(eq(user.email, normalized))

  if (!u) {
    await writeAuditLog(executor, {
      actorEmail: normalized,
      action: "auth.login_failed",
      entity: "user",
      reason: "email_tidak_ditemukan",
      ip: ip ?? null,
    })
    return { attempts: 0, lockedUntil: null }
  }

  const nextAttempts = u.failedLoginAttempts + 1
  const lockedUntil =
    nextAttempts >= MAX_FAILED_LOGIN_ATTEMPTS
      ? new Date(Date.now() + LOCKOUT_MINUTES * 60_000)
      : null

  await executor
    .update(user)
    .set({
      failedLoginAttempts: nextAttempts,
      lockedUntil,
      updatedAt: new Date(),
    })
    .where(eq(user.id, u.id))

  await writeAuditLog(executor, {
    actorId: u.id,
    actorEmail: normalized,
    action: lockedUntil ? "auth.login_locked" : "auth.login_failed",
    entity: "user",
    entityId: u.id,
    after: { failedLoginAttempts: nextAttempts, lockedUntil },
    ip: ip ?? null,
  })

  return { attempts: nextAttempts, lockedUntil }
}

export async function resetFailedLogin(
  userId: string,
  email: string,
  ip?: string | null,
  executor: DbExecutor = db,
): Promise<void> {
  await executor
    .update(user)
    .set({
      failedLoginAttempts: 0,
      lockedUntil: null,
      updatedAt: new Date(),
    })
    .where(eq(user.id, userId))

  await writeAuditLog(executor, {
    actorId: userId,
    actorEmail: email,
    action: "auth.login_success",
    entity: "user",
    entityId: userId,
    ip: ip ?? null,
  })
}

export async function revokeAllUserSessions(
  targetUserId: string,
  actorId: string,
  actorEmail: string,
  reason: string,
  executor: DbExecutor = db,
): Promise<number> {
  const deleted = await executor
    .delete(session)
    .where(eq(session.userId, targetUserId))
    .returning({ id: session.id })

  await writeAuditLog(executor, {
    actorId,
    actorEmail,
    action: "auth.sessions_revoked",
    entity: "user",
    entityId: targetUserId,
    after: { revokedCount: deleted.length },
    reason,
  })

  return deleted.length
}

export async function revokeSessionById(
  sessionId: string,
  actorId: string,
  actorEmail: string,
  executor: DbExecutor = db,
): Promise<void> {
  const res = await executor
    .delete(session)
    .where(eq(session.id, sessionId))
    .returning({ id: session.id, userId: session.userId })

  if (res.length > 0) {
    await writeAuditLog(executor, {
      actorId,
      actorEmail,
      action: "auth.session_revoked",
      entity: "session",
      entityId: sessionId,
      after: { targetUserId: res[0].userId },
    })
  }
}

export async function countActiveSessions(executor: DbExecutor = db): Promise<number> {
  const [row] = await executor
    .select({ count: sql<string>`count(*)::text` })
    .from(session)
    .where(sql`${session.expiresAt} > now() AND ${session.revokedAt} IS NULL`)
  return Number.parseInt(row?.count ?? "0", 10)
}
