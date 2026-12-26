import { drizzle } from "drizzle-orm/node-postgres"
import { Pool } from "pg"
import * as schema from "./schema"

const globalForDb = globalThis as unknown as {
  __sirkulaPool?: Pool
  __sirkulaMigratePool?: Pool
}

export function getDatabaseUrl(): string {
  return (
    process.env.DATABASE_URL ??
    "postgres://sirkula_app:sirkula_app_local_change_me@127.0.0.1:54329/sirkula"
  )
}

export function getPool(): Pool {
  if (!globalForDb.__sirkulaPool) {
    globalForDb.__sirkulaPool = new Pool({
      connectionString: getDatabaseUrl(),
      max: 15,
      idleTimeoutMillis: 30_000,
    })
  }
  return globalForDb.__sirkulaPool
}

export const db = drizzle(getPool(), { schema })

export function getMigratePool(): Pool {
  const url =
    process.env.DATABASE_MIGRATE_URL ??
    process.env.DATABASE_URL ??
    "postgres://postgres:postgres@127.0.0.1:54329/sirkula"
  if (!globalForDb.__sirkulaMigratePool) {
    globalForDb.__sirkulaMigratePool = new Pool({
      connectionString: url,
      max: 5,
    })
  }
  return globalForDb.__sirkulaMigratePool
}

export type DbClient = typeof db
export type DbTx = Parameters<Parameters<typeof db.transaction>[0]>[0]
export type DbExecutor = DbClient | DbTx
