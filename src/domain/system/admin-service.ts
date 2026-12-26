import crypto from "node:crypto"
import { asc, eq, inArray } from "drizzle-orm"
import { db, type DbExecutor, type DbTx } from "@/db"
import {
  appConfig,
  authAccount,
  branch,
  company,
  role,
  rolePermission,
  user,
  userBranch,
  userRole,
} from "@/db/schema"
import { authorize, type Actor } from "../auth/authorize"
import { detectRiskyPairs } from "../auth/constants"
import { writeAuditLog } from "../shared/audit"
import { ConflictError, NotFoundError, ValidationError } from "../shared/errors"
import { scryptSync } from "node:crypto"

function hashPassword(password: string): string {
  const salt = crypto.randomBytes(16).toString("hex")
  const key = scryptSync(password.normalize("NFKC"), salt, 64, {
    N: 16384,
    r: 16,
    p: 1,
    maxmem: 128 * 16384 * 16 * 2,
  })
  return `${salt}:${key.toString("hex")}`
}

export async function getCompanyProfile(executor: DbExecutor = db) {
  const [row] = await executor.select().from(company).where(eq(company.id, "default"))
  return row ?? null
}

export async function updateCompanyProfile(
  actor: Actor,
  input: {
    name: string
    legalName: string
    npwp?: string
    isPkp: boolean
    taxRegime: string
    address?: string
    phone?: string
    email?: string
    logoUrl?: string
    letterhead?: string
    fiscalYearStartMonth: number
  },
) {
  authorize(actor, "admin_settings:create")
  if (input.fiscalYearStartMonth < 1 || input.fiscalYearStartMonth > 12) {
    throw new ValidationError("Bulan awal tahun buku harus 1–12.")
  }

  return db.transaction(async (tx: DbTx) => {
    const [before] = await tx.select().from(company).where(eq(company.id, "default"))
    const [after] = await tx
      .update(company)
      .set({
        name: input.name.trim(),
        legalName: input.legalName.trim(),
        npwp: input.npwp?.trim() || null,
        isPkp: input.isPkp,
        taxRegime: input.taxRegime.trim(),
        address: input.address?.trim() || null,
        phone: input.phone?.trim() || null,
        email: input.email?.trim() || null,
        logoUrl: input.logoUrl?.trim() || null,
        letterhead: input.letterhead?.trim() || null,
        fiscalYearStartMonth: input.fiscalYearStartMonth,
        updatedBy: actor.id,
        updatedAt: new Date(),
      })
      .where(eq(company.id, "default"))
      .returning()

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "company.update",
      entity: "company",
      entityId: "default",
      before,
      after,
    })
    return after
  })
}

export async function listBranches(actor?: Actor, executor: DbExecutor = db) {
  if (actor) {
    if (actor.branchIds.length === 0) return []
    return executor
      .select()
      .from(branch)
      .where(inArray(branch.id, actor.branchIds))
      .orderBy(asc(branch.code))
  }
  return executor.select().from(branch).orderBy(asc(branch.code))
}

export async function listAllBranchesAdmin(actor: Actor, executor: DbExecutor = db) {
  authorize(actor, "branches:view")
  return executor.select().from(branch).orderBy(asc(branch.code))
}

export async function createBranch(
  actor: Actor,
  input: {
    code: string
    name: string
    address?: string
    phone?: string
    nitku?: string
    docSeries: string
  },
) {
  authorize(actor, "branches:create")
  const code = input.code.trim().toUpperCase()
  if (!/^[A-Z0-9_-]{2,10}$/.test(code)) {
    throw new ValidationError("Kode cabang harus 2–10 karakter huruf/angka.")
  }

  return db.transaction(async (tx: DbTx) => {
    const existing = await tx.select().from(branch).where(eq(branch.code, code))
    if (existing.length > 0) {
      throw new ConflictError(`Kode cabang ${code} sudah dipakai.`)
    }
    const id = `branch-${code.toLowerCase()}-${crypto.randomUUID().slice(0, 6)}`
    const [created] = await tx
      .insert(branch)
      .values({
        id,
        code,
        name: input.name.trim(),
        address: input.address?.trim() || null,
        phone: input.phone?.trim() || null,
        nitku: input.nitku?.trim() || null,
        docSeries: input.docSeries.trim().toUpperCase() || code,
        active: true,
      })
      .returning()

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "branch.create",
      entity: "branch",
      entityId: id,
      branchId: id,
      after: created,
    })
    return created
  })
}

export async function updateBranch(
  actor: Actor,
  branchId: string,
  input: {
    name: string
    address?: string
    phone?: string
    nitku?: string
    docSeries: string
    active: boolean
  },
) {
  authorize(actor, "branches:create")
  return db.transaction(async (tx: DbTx) => {
    const [before] = await tx.select().from(branch).where(eq(branch.id, branchId))
    if (!before) throw new NotFoundError("Cabang tidak ditemukan.")

    const [after] = await tx
      .update(branch)
      .set({
        name: input.name.trim(),
        address: input.address?.trim() || null,
        phone: input.phone?.trim() || null,
        nitku: input.nitku?.trim() || null,
        docSeries: input.docSeries.trim().toUpperCase(),
        active: input.active,
        updatedAt: new Date(),
      })
      .where(eq(branch.id, branchId))
      .returning()

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "branch.update",
      entity: "branch",
      entityId: branchId,
      branchId,
      before,
      after,
    })
    return after
  })
}

export async function listRolesWithPermissions(actor: Actor) {
  authorize(actor, "admin_settings:view")
  const roles = await db.select().from(role).orderBy(asc(role.name))
  const perms = await db.select().from(rolePermission)
  return roles.map((r) => ({
    ...r,
    permissions: perms.filter((p) => p.roleId === r.id).map((p) => `${p.resource}:${p.action}`),
  }))
}

export async function listUsersWithAssignments(actor: Actor) {
  authorize(actor, "admin_settings:view")
  const users = await db
    .select({
      id: user.id,
      name: user.name,
      email: user.email,
      active: user.active,
      failedLoginAttempts: user.failedLoginAttempts,
      lockedUntil: user.lockedUntil,
      createdAt: user.createdAt,
    })
    .from(user)
    .orderBy(asc(user.email))
  const ur = await db.select().from(userRole)
  const ub = await db.select().from(userBranch)
  return users.map((u) => ({
    ...u,
    roleIds: ur.filter((x) => x.userId === u.id).map((x) => x.roleId),
    branchIds: ub.filter((x) => x.userId === u.id).map((x) => x.branchId),
  }))
}

export async function createUserAccount(
  actor: Actor,
  input: {
    name: string
    email: string
    password: string
    roleIds: string[]
    branchIds: string[]
    reason?: string
  },
) {
  authorize(actor, "admin_settings:create")
  const email = input.email.trim().toLowerCase()
  if (input.password.length < 8) {
    throw new ValidationError("Kata sandi minimal 8 karakter.")
  }

  return db.transaction(async (tx: DbTx) => {
    const existing = await tx.select().from(user).where(eq(user.email, email))
    if (existing.length > 0) {
      throw new ConflictError(`Email ${email} sudah terdaftar.`)
    }

    const userId = `user_${crypto.randomUUID()}`
    await tx.insert(user).values({
      id: userId,
      name: input.name.trim(),
      email,
      emailVerified: true,
      active: true,
    })
    await tx.insert(authAccount).values({
      id: `acc_${userId}`,
      accountId: userId,
      providerId: "credential",
      userId,
      password: hashPassword(input.password),
    })

    for (const rId of input.roleIds) {
      await tx.insert(userRole).values({ userId, roleId: rId, assignedBy: actor.id }).onConflictDoNothing()
    }
    for (const bId of input.branchIds) {
      await tx.insert(userBranch).values({ userId, branchId: bId, assignedBy: actor.id }).onConflictDoNothing()
    }

    const perms =
      input.roleIds.length > 0
        ? await tx
            .select({ resource: rolePermission.resource, action: rolePermission.action })
            .from(rolePermission)
            .where(inArray(rolePermission.roleId, input.roleIds))
        : []
    const riskyWarnings = detectRiskyPairs(perms)

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "user.create",
      entity: "user",
      entityId: userId,
      after: {
        email,
        name: input.name.trim(),
        roleIds: input.roleIds,
        branchIds: input.branchIds,
        riskyWarnings: riskyWarnings.map((w) => w.id),
      },
      reason: input.reason ?? null,
    })

    return { userId, riskyWarnings }
  })
}

export async function updateUserAssignments(
  actor: Actor,
  input: {
    targetUserId: string
    roleIds: string[]
    branchIds: string[]
    active: boolean
    reason: string
  },
) {
  authorize(actor, "admin_settings:post")
  const reason = input.reason.trim()
  if (reason.length < 3) {
    throw new ValidationError("Alasan perubahan peran/cabang wajib diisi (audit trail).")
  }

  return db.transaction(async (tx: DbTx) => {
    const [target] = await tx.select().from(user).where(eq(user.id, input.targetUserId))
    if (!target) throw new NotFoundError("Pengguna tidak ditemukan.")

    const beforeRoles = await tx.select().from(userRole).where(eq(userRole.userId, input.targetUserId))
    const beforeBranches = await tx
      .select()
      .from(userBranch)
      .where(eq(userBranch.userId, input.targetUserId))

    await tx
      .update(user)
      .set({ active: input.active, updatedAt: new Date() })
      .where(eq(user.id, input.targetUserId))

    await tx.delete(userRole).where(eq(userRole.userId, input.targetUserId))
    for (const rId of input.roleIds) {
      await tx.insert(userRole).values({
        userId: input.targetUserId,
        roleId: rId,
        assignedBy: actor.id,
      })
    }

    await tx.delete(userBranch).where(eq(userBranch.userId, input.targetUserId))
    for (const bId of input.branchIds) {
      await tx.insert(userBranch).values({
        userId: input.targetUserId,
        branchId: bId,
        assignedBy: actor.id,
      })
    }

    const perms =
      input.roleIds.length > 0
        ? await tx
            .select({ resource: rolePermission.resource, action: rolePermission.action })
            .from(rolePermission)
            .where(inArray(rolePermission.roleId, input.roleIds))
        : []
    const riskyWarnings = detectRiskyPairs(perms)

    await writeAuditLog(tx, {
      actorId: actor.id,
      actorEmail: actor.email,
      action: "user.assign_roles_branches",
      entity: "user",
      entityId: input.targetUserId,
      before: {
        active: target.active,
        roleIds: beforeRoles.map((r) => r.roleId),
        branchIds: beforeBranches.map((b) => b.branchId),
      },
      after: {
        active: input.active,
        roleIds: input.roleIds,
        branchIds: input.branchIds,
        riskyWarnings: riskyWarnings.map((w) => w.id),
      },
      reason,
    })

    return { riskyWarnings }
  })
}

export async function listAppConfigs(actor: Actor) {
  authorize(actor, "admin_settings:view")
  return db.select().from(appConfig).orderBy(asc(appConfig.category), asc(appConfig.key))
}
