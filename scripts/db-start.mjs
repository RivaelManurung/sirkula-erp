import fs from "node:fs"
import path from "node:path"
import EmbeddedPostgres from "embedded-postgres"
import "dotenv/config"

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

async function main() {
  if (!fs.existsSync(path.join(databaseDir, "PG_VERSION"))) {
    console.log(`[db] initialising embedded postgres in ${databaseDir}`)
    await pg.initialise()
  }
  await pg.start()
  try {
    await pg.createDatabase("sirkula")
  } catch {
    // Database already exists
  }
  console.log(`[db] embedded postgres running at 127.0.0.1:${port}/sirkula`)

  const stop = async () => {
    await pg.stop()
    process.exit(0)
  }
  process.on("SIGINT", stop)
  process.on("SIGTERM", stop)
}

main().catch((err) => {
  console.error("[db] failed to start:", err)
  process.exit(1)
})
