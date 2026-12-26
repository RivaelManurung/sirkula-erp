import crypto from "node:crypto"
import { betterAuth } from "better-auth"
import { drizzleAdapter } from "better-auth/adapters/drizzle"
import { APIError } from "better-auth/api"
import { eq } from "drizzle-orm"
import { db } from "@/db"
import * as schema from "@/db/schema"

const PLACEHOLDER_SECRETS = new Set([
  "ganti_dengan_string_acak_minimal_32_karakter",
  "changeme",
  "secret",
])

function resolveBetterAuthSecret(): string {
  const envSecret = process.env.BETTER_AUTH_SECRET?.trim()
  if (envSecret && envSecret.length >= 32 && !PLACEHOLDER_SECRETS.has(envSecret)) {
    return envSecret
  }
  if (process.env.NODE_ENV === "production") {
    throw new Error(
      "BETTER_AUTH_SECRET wajib diisi minimal 32 karakter acak di lingkungan produksi.",
    )
  }
  // Ephemeral random secret for local dev/test when env var is omitted (never hardcoded)
  const g = globalThis as unknown as { __sirkulaDevAuthSecret?: string }
  if (!g.__sirkulaDevAuthSecret) {
    g.__sirkulaDevAuthSecret = crypto.randomBytes(32).toString("hex")
  }
  return g.__sirkulaDevAuthSecret
}

export const auth = betterAuth({
  secret: resolveBetterAuthSecret(),
  baseURL: process.env.BETTER_AUTH_URL ?? "http://127.0.0.1:4500",
  database: drizzleAdapter(db, {
    provider: "pg",
    schema: {
      user: schema.user,
      session: schema.session,
      account: schema.authAccount,
      verification: schema.verification,
    },
  }),
  emailAndPassword: {
    enabled: true,
    disableSignUp: true, // Self-hosted single-company ERP: no public signup
    minPasswordLength: 8,
  },
  databaseHooks: {
    session: {
      create: {
        before: async (sess) => {
          const [u] = await db
            .select({ active: schema.user.active, lockedUntil: schema.user.lockedUntil })
            .from(schema.user)
            .where(eq(schema.user.id, sess.userId))
          if (!u || !u.active) {
            throw new APIError("FORBIDDEN", { message: "Akun tidak aktif." })
          }
          if (u.lockedUntil && u.lockedUntil.getTime() > Date.now()) {
            throw new APIError("TOO_MANY_REQUESTS", {
              message: "Akun terkunci sementara karena terlalu banyak percobaan gagal.",
            })
          }
          return { data: sess }
        },
      },
    },
  },
  session: {
    expiresIn: 60 * 60 * 24 * 7, // 7 days
    updateAge: 60 * 60 * 24,
  },
  trustedOrigins: [
    process.env.BETTER_AUTH_URL ?? "http://127.0.0.1:4500",
    "http://localhost:4500",
  ],
})
