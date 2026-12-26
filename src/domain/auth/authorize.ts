import { eq, inArray } from "drizzle-orm"
import { headers } from "next/headers"
import { db, type DbExecutor } from "@/db"
import { role, rolePermission, user, userBranch, userRole } from "@/db/schema"
import { auth } from "./better-auth"
import { ForbiddenError, UnauthorizedError } from "../shared/errors"
import type { PermissionAction, ResourceKey } from "./constants"

export interface Actor {
  id: string
  email: string
  name: string
  active: boolean
  roles: string[]
  permissions: Set<string>
  branchIds: string[]
  sessionId?: string
}

export type PermissionString = `${ResourceKey}:${PermissionAction}` | string

export async function loadActorById(
  userId: string,
  executor: DbExecutor = db,
  sessionId?: string,
): Promise<Actor | null> {
  const [u] = await executor.select().from(user).where(eq(user.id, userId))
  if (!u || !u.active) return null

  const assignedRoles = await executor
    .select({ roleId: userRole.roleId, code: role.code })
    .from(userRole)
    .innerJoin(role, eq(role.id, userRole.roleId))
    .where(eq(userRole.userId, userId))

  const roleIds = assignedRoles.map((r) => r.roleId)
  const roleCodes = assignedRoles.map((r) => r.code)

  const perms = new Set<string>()
  if (roleIds.length > 0) {
    const rows = await executor
      .select({ resource: rolePermission.resource, action: rolePermission.action })
      .from(rolePermission)
      .where(inArray(rolePermission.roleId, roleIds))
    for (const row of rows) {
      perms.add(`${row.resource}:${row.action}`)
    }
  }

  const branchRows = await executor
    .select({ branchId: userBranch.branchId })
    .from(userBranch)
    .where(eq(userBranch.userId, userId))

  return {
    id: u.id,
    email: u.email,
    name: u.name,
    active: u.active,
    roles: roleCodes,
    permissions: perms,
    branchIds: branchRows.map((b) => b.branchId),
    sessionId,
  }
}

export async function getCurrentActor(): Promise<Actor | null> {
  try {
    const h = await headers()
    const sess = await auth.api.getSession({ headers: h })
    if (!sess?.user?.id) return null
    return await loadActorById(sess.user.id, db, sess.session.id)
  } catch {
    return null
  }
}

export async function requireActor(): Promise<Actor> {
  const actor = await getCurrentActor()
  if (!actor) throw new UnauthorizedError()
  return actor
}

export function hasPermission(actor: Actor, permission: PermissionString): boolean {
  return actor.permissions.has(permission)
}

export function assertBranchAccess(actor: Actor, branchId: string): void {
  if (!actor.branchIds.includes(branchId)) {
    throw new ForbiddenError("Anda tidak memiliki akses ke cabang ini.", {
      branchId,
    })
  }
}

/**
 * Wajib dipanggil di setiap server action, route handler, ekspor, dan PDF.
 */
export function authorize(
  actor: Actor | null | undefined,
  permission: PermissionString,
  branchId?: string | null,
): asserts actor is Actor {
  if (!actor) {
    throw new UnauthorizedError()
  }
  if (!actor.active) {
    throw new ForbiddenError("Akun pengguna sedang tidak aktif.")
  }
  if (branchId && !actor.branchIds.includes(branchId)) {
    throw new ForbiddenError("Anda tidak memiliki akses ke cabang ini.", {
      branchId,
      permission,
    })
  }
  if (!actor.permissions.has(permission)) {
    throw new ForbiddenError(`Izin diperlukan: ${permission}.`, {
      permission,
      branchId: branchId ?? null,
    })
  }
}
