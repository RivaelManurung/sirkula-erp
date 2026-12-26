import { defineConfig } from "drizzle-kit"

export default defineConfig({
  schema: "./src/db/schema/index.ts",
  out: "./src/db/migrations",
  dialect: "postgresql",
  dbCredentials: {
    url: process.env.DATABASE_MIGRATE_URL ?? process.env.DATABASE_URL ?? "postgres://postgres:postgres@127.0.0.1:54329/sirkula",
  },
})
