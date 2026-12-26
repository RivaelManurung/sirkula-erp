import crypto from "node:crypto"
import fs from "node:fs"
import path from "node:path"
import { execSync } from "node:child_process"
import EmbeddedPostgres from "embedded-postgres"

const envPath = path.resolve(process.cwd(), ".env")
const envExamplePath = path.resolve(process.cwd(), ".env.example")

if (!fs.existsSync(envPath) && fs.existsSync(envExamplePath)) {
  const generatedAppDbPassword = crypto.randomBytes(18).toString("base64url")
  const generatedAdminPassword = crypto.randomBytes(15).toString("base64url")
  const generatedAuthSecret = crypto.randomBytes(32).toString("hex")
  const generatedBackupPassphrase = crypto.randomBytes(24).toString("base64url")

  let content = fs.readFileSync(envExamplePath, "utf8")
  content = content.replace("sirkula_app_local_change_me", generatedAppDbPassword)
  content = content.replace("GantiPasswordAwalIni123!", generatedAdminPassword)
  content = content.replace("ganti_dengan_string_acak_minimal_32_karakter", generatedAuthSecret)
  content = content.replace("ganti_dengan_passphrase_backup_aman", generatedBackupPassphrase)

  fs.writeFileSync(envPath, content, { mode: 0o600 })
  console.log("[setup] created .env with randomized secrets")
  console.log(`[setup] Sandi admin awal (tampil sekali, segera ganti): ${generatedAdminPassword}`)
}

async function main() {
  const port = Number(process.env.EMBEDDED_PG_PORT ?? 54329)
  const databaseDir = path.resolve(process.cwd(), process.env.EMBEDDED_PG_DIR ?? "./.pgdata")
  fs.mkdirSync(databaseDir, { recursive: true })

  const pg = new EmbeddedPostgres({
    databaseDir,
    user: "postgres",
    password: "postgres",
    port,
    persistent: true,
  })

  if (!fs.existsSync(path.join(databaseDir, "PG_VERSION"))) {
    await pg.initialise()
  }
  await pg.start()
  try {
    await pg.createDatabase("sirkula")
  } catch {
    // already exists
  }

  try {
    execSync("npx tsx src/db/migrate.ts && npx tsx src/db/seed.ts", {
      stdio: "inherit",
      env: process.env,
    })
  } finally {
    await pg.stop()
  }
  console.log("[setup] done! Jalankan `npm run db:start` lalu `npm run dev`.")
}

main().catch((err) => {
  console.error("[setup] failed:", err)
  process.exit(1)
})
