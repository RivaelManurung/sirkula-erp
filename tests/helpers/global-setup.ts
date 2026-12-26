import fs from "node:fs"
import path from "node:path"
import EmbeddedPostgres from "embedded-postgres"
import { runMigrations } from "../../src/db/migrate"
import { runSeed } from "../../src/db/seed"

const TEST_PORT = 54339
const TEST_DIR = path.resolve(process.cwd(), ".pgdata-test")

let pg: EmbeddedPostgres | null = null

export async function setup() {
  fs.rmSync(TEST_DIR, { recursive: true, force: true })
  fs.mkdirSync(TEST_DIR, { recursive: true })

  pg = new EmbeddedPostgres({
    databaseDir: TEST_DIR,
    user: "postgres",
    password: "postgres",
    port: TEST_PORT,
    persistent: false,
  })

  await pg.initialise()
  await pg.start()
  await pg.createDatabase("sirkula_test")
  await pg.createDatabase("sirkula_restore_test")

  const migrateUrl = `postgres://postgres:postgres@127.0.0.1:${TEST_PORT}/sirkula_test`
  const appUrl = `postgres://sirkula_app:sirkula_app_test_pw@127.0.0.1:${TEST_PORT}/sirkula_test`
  const restoreMigrateUrl = `postgres://postgres:postgres@127.0.0.1:${TEST_PORT}/sirkula_restore_test`

  process.env.DATABASE_MIGRATE_URL = migrateUrl
  process.env.DATABASE_URL = appUrl
  process.env.TEST_RESTORE_MIGRATE_URL = restoreMigrateUrl
  process.env.BACKUP_PASSPHRASE = "test_backup_passphrase_f0_123456"

  await runMigrations(migrateUrl)
  await runSeed(migrateUrl)
}

export async function teardown() {
  if (pg) {
    try {
      await pg.stop()
    } catch {
      // ignore stop errors
    }
    pg = null
  }
  fs.rmSync(TEST_DIR, { recursive: true, force: true })
}
