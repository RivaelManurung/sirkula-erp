import "dotenv/config"
import fs from "node:fs"
import path from "node:path"
import { Pool } from "pg"

const APPEND_ONLY_TABLES = ["audit_log", "doc_ledger_event"]

function extractAppRoleCredentials(): { roleName: string; password: string } {
  const appUrl =
    process.env.DATABASE_URL ??
    "postgres://sirkula_app:sirkula_app_local_change_me@127.0.0.1:54329/sirkula"
  try {
    const parsed = new URL(appUrl)
    return {
      roleName: decodeURIComponent(parsed.username || "sirkula_app"),
      password: decodeURIComponent(parsed.password || "sirkula_app_local_change_me"),
    }
  } catch {
    return { roleName: "sirkula_app", password: "sirkula_app_local_change_me" }
  }
}

export async function runMigrations(connectionString?: string): Promise<void> {
  const migrateUrl =
    connectionString ??
    process.env.DATABASE_MIGRATE_URL ??
    process.env.DATABASE_URL ??
    "postgres://postgres:postgres@127.0.0.1:54329/sirkula"

  const pool = new Pool({ connectionString: migrateUrl })
  const client = await pool.connect()
  try {
    await client.query(`
      CREATE TABLE IF NOT EXISTS "_sirkula_migrations" (
        "name" text PRIMARY KEY,
        "applied_at" timestamptz NOT NULL DEFAULT now()
      );
    `)

    const migrationsDir = path.resolve(process.cwd(), "src/db/migrations")
    const files = fs
      .readdirSync(migrationsDir)
      .filter((f) => f.endsWith(".sql"))
      .sort()

    for (const file of files) {
      const { rows } = await client.query(
        `SELECT 1 FROM "_sirkula_migrations" WHERE "name" = $1`,
        [file],
      )
      if (rows.length > 0) continue

      const sql = fs.readFileSync(path.join(migrationsDir, file), "utf8")
      await client.query("BEGIN")
      try {
        await client.query(sql)
        await client.query(`INSERT INTO "_sirkula_migrations" ("name") VALUES ($1)`, [file])
        await client.query("COMMIT")
        console.log(`[migrate] applied ${file}`)
      } catch (err) {
        await client.query("ROLLBACK")
        throw err
      }
    }

    // Configure restricted application role (INV-T10)
    const { roleName, password } = extractAppRoleCredentials()
    if (roleName && roleName !== "postgres" && /^[a-z_][a-z0-9_]*$/i.test(roleName)) {
      const escapedPass = password.replace(/'/g, "''")
      const existsRes = await client.query(`SELECT 1 FROM pg_roles WHERE rolname = $1`, [roleName])
      if (existsRes.rows.length === 0) {
        await client.query(
          `CREATE ROLE "${roleName}" LOGIN PASSWORD '${escapedPass}' NOSUPERUSER NOCREATEDB NOCREATEROLE`,
        )
      } else {
        await client.query(`ALTER ROLE "${roleName}" LOGIN PASSWORD '${escapedPass}'`)
      }

      const dbRes = await client.query(`SELECT current_database() AS db`)
      const dbName = dbRes.rows[0].db as string
      await client.query(`GRANT CONNECT ON DATABASE "${dbName}" TO "${roleName}"`)
      await client.query(`GRANT USAGE ON SCHEMA public TO "${roleName}"`)
      await client.query(`GRANT SELECT, INSERT, UPDATE, DELETE ON ALL TABLES IN SCHEMA public TO "${roleName}"`)
      await client.query(`GRANT USAGE, SELECT ON ALL SEQUENCES IN SCHEMA public TO "${roleName}"`)

      // Explicitly revoke UPDATE, DELETE, TRUNCATE on append-only tables
      for (const table of APPEND_ONLY_TABLES) {
        await client.query(`REVOKE UPDATE, DELETE, TRUNCATE ON TABLE "${table}" FROM "${roleName}"`)
        await client.query(`GRANT SELECT, INSERT ON TABLE "${table}" TO "${roleName}"`)
      }
      await client.query(`REVOKE ALL ON TABLE "_sirkula_migrations" FROM "${roleName}"`)

      // Ensure pg-boss schema is usable if it already exists
      const bossRes = await client.query(
        `SELECT 1 FROM information_schema.schemata WHERE schema_name = 'pgboss'`,
      )
      if (bossRes.rows.length > 0) {
        await client.query(`GRANT USAGE, CREATE ON SCHEMA pgboss TO "${roleName}"`)
        await client.query(`GRANT ALL PRIVILEGES ON ALL TABLES IN SCHEMA pgboss TO "${roleName}"`)
        await client.query(`GRANT ALL PRIVILEGES ON ALL SEQUENCES IN SCHEMA pgboss TO "${roleName}"`)
      }
      console.log(`[migrate] configured role ${roleName} with append-only grants`)
    }
  } finally {
    client.release()
    await pool.end()
  }
}

if (require.main === module) {
  runMigrations().catch((err) => {
    console.error("[migrate] failed:", err)
    process.exit(1)
  })
}
