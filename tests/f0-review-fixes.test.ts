import crypto from "node:crypto"
import fs from "node:fs"
import os from "node:os"
import path from "node:path"
import { eq } from "drizzle-orm"
import { describe, expect, it, vi } from "vitest"
import { db } from "@/db"
import { user } from "@/db/schema"
import { loadActorById } from "@/domain/auth/authorize"
import { MAX_FAILED_LOGIN_ATTEMPTS } from "@/domain/auth/session-guard"
import { createUserAccount } from "@/domain/system/admin-service"
import { createEncryptedBackup } from "@/domain/system/backup"

// Dynamic mock for next/headers so route handlers read the test's Cookie header
let currentCookieHeader = ""
vi.mock("next/headers", () => ({
  headers: async () => new Headers(currentCookieHeader ? { cookie: currentCookieHeader } : {}),
  cookies: async () => ({
    get: () => undefined,
    getAll: () => [],
  }),
}))

async function getAdminActor() {
  const actor = await loadActorById("user-admin")
  if (!actor) throw new Error("Seeded admin actor not found")
  return actor
}

function extractCookiePair(res: Response): string {
  const raw = res.headers.getSetCookie?.() ?? []
  if (raw.length > 0) {
    return raw.map((c) => c.split(";")[0]).join("; ")
  }
  const single = res.headers.get("set-cookie")
  return single ? single.split(";")[0] : ""
}

describe("Review F0 fixes (HTTP & config verification)", () => {
  it("Item 1: kunci akun berlaku di /api/auth/login DAN /api/auth/sign-in/email", async () => {
    const admin = await getAdminActor()
    const email = `bypass-${crypto.randomUUID().slice(0, 6)}@sirkula.local`
    const password = "PasswordBenar123!"
    await createUserAccount(admin, {
      name: "Bypass Test User",
      email,
      password,
      roleIds: ["role-sales"],
      branchIds: ["branch-jkt"],
    })

    const { POST: loginPost } = await import("@/app/api/auth/login/route")
    const { POST: betterAuthPost } = await import("@/app/api/auth/[...all]/route")

    // 5 failed attempts via /api/auth/login
    for (let i = 0; i < MAX_FAILED_LOGIN_ATTEMPTS; i++) {
      const failRes = await loginPost(
        new Request("http://127.0.0.1:4500/api/auth/login", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify({ email, password: "SalahPassword!" }),
        }),
      )
      expect(failRes.status).toBe(401)
    }

    // Correct password via /api/auth/login MUST be 429
    const lockedLogin = await loginPost(
      new Request("http://127.0.0.1:4500/api/auth/login", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ email, password }),
      }),
    )
    expect(lockedLogin.status).toBe(429)

    // Correct password via direct Better Auth endpoint MUST NOT return 200
    const directRes = await betterAuthPost(
      new Request("http://127.0.0.1:4500/api/auth/sign-in/email", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ email, password }),
      }),
    )
    expect(directRes.status).not.toBe(200)
    expect([403, 429]).toContain(directRes.status)
    expect(extractCookiePair(directRes)).toBe("")

    // Inactive user via direct /api/auth/sign-in/email MUST NOT return 200
    const inactiveEmail = `inactive-${crypto.randomUUID().slice(0, 6)}@sirkula.local`
    const { userId: inactiveId } = await createUserAccount(admin, {
      name: "Inactive User",
      email: inactiveEmail,
      password,
      roleIds: ["role-sales"],
      branchIds: ["branch-jkt"],
    })
    await db.update(user).set({ active: false }).where(eq(user.id, inactiveId))

    const inactiveRes = await betterAuthPost(
      new Request("http://127.0.0.1:4500/api/auth/sign-in/email", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ email: inactiveEmail, password }),
      }),
    )
    expect(inactiveRes.status).not.toBe(200)
    expect(extractCookiePair(inactiveRes)).toBe("")
  })

  it("Item 2: .dockerignore ada dan mengecualikan berkas sensitif serta besar", () => {
    const dockerignorePath = path.resolve(process.cwd(), ".dockerignore")
    expect(fs.existsSync(dockerignorePath)).toBe(true)
    const content = fs.readFileSync(dockerignorePath, "utf8")
    for (const pattern of [".env", ".pgdata", "backups", "research_notes", "docs", "*.xlsx", ".git", ".next", "node_modules"]) {
      expect(content).toContain(pattern)
    }
  })

  it("Item 3: tidak ada rahasia/sandi default di better-auth, docker-compose, dan setup.mjs", async () => {
    const compose = fs.readFileSync(path.resolve(process.cwd(), "docker-compose.yml"), "utf8")
    expect(compose).not.toContain(":-postgres")
    expect(compose).not.toContain("sirkula_app_change_me")
    expect(compose).not.toContain("GantiPasswordAwalIni123!")

    const betterAuthSrc = fs.readFileSync(
      path.resolve(process.cwd(), "src/domain/auth/better-auth.ts"),
      "utf8",
    )
    expect(betterAuthSrc).not.toContain("dev_only_sirkula_secret_change_in_production_32chars")
    expect(betterAuthSrc).toContain("NODE_ENV")

    const setupSrc = fs.readFileSync(path.resolve(process.cwd(), "scripts/setup.mjs"), "utf8")
    expect(setupSrc).toContain("sirkula_app_local_change_me")
    expect(setupSrc).toContain("GantiPasswordAwalIni123!")
    expect(setupSrc).toContain("randomBytes")
  })

  it("Item 4: DATABASE_MIGRATE_URL hanya ada di service migrate, dan backup bisa memakai role aplikasi", async () => {
    const compose = fs.readFileSync(path.resolve(process.cwd(), "docker-compose.yml"), "utf8")
    const webSection = compose.split("\n  web:\n")[1]?.split("\n  worker:\n")[0] ?? ""
    const workerSection = compose.split("\n  worker:\n")[1]?.split("\n  gotenberg:\n")[0] ?? ""
    expect(webSection).not.toContain("DATABASE_MIGRATE_URL")
    expect(workerSection).not.toContain("DATABASE_MIGRATE_URL")

    const tmpDir = fs.mkdtempSync(path.join(os.tmpdir(), "sirkula-bkp-app-"))
    try {
      const bkp = await createEncryptedBackup({
        connectionString: process.env.DATABASE_URL, // restricted sirkula_app role!
        backupDir: tmpDir,
        passphrase: process.env.BACKUP_PASSPHRASE,
      })
      expect(fs.existsSync(bkp.filePath)).toBe(true)
      expect(bkp.sizeBytes).toBeGreaterThan(0)
    } finally {
      fs.rmSync(tmpDir, { recursive: true, force: true })
    }
  })

  it("Item 5: rute prototipe lama ([...path]) mewajibkan sesi dan proxy.ts ada", () => {
    const catchAll = fs.readFileSync(
      path.resolve(process.cwd(), "src/app/[...path]/page.tsx"),
      "utf8",
    )
    expect(catchAll).toContain("getCurrentActor")
    expect(catchAll).toContain('redirect("/login")')

    const proxyExists = fs.existsSync(path.resolve(process.cwd(), "src/proxy.ts"))
    expect(proxyExists).toBe(true)
  })

  it("Item 6 (AC-11): route export CSV & cetak menolak sesi pengguna cabang lain lewat HTTP", async () => {
    const admin = await getAdminActor()
    const email = `ac11-http-${crypto.randomUUID().slice(0, 6)}@sirkula.local`
    const password = "PasswordAman123!"
    await createUserAccount(admin, {
      name: "Akuntan JKT Only",
      email,
      password,
      roleIds: ["role-akuntan"],
      branchIds: ["branch-jkt"],
    })

    const { POST: loginPost } = await import("@/app/api/auth/login/route")
    const { GET: exportGet } = await import("@/app/api/branches/[id]/export/route")
    const { GET: pdfGet } = await import("@/app/api/branches/[id]/pdf/route")

    // Unauthenticated -> 401
    currentCookieHeader = ""
    const unauthRes = await exportGet(new Request("http://127.0.0.1:4500/api/branches/branch-jkt/export"), {
      params: Promise.resolve({ id: "branch-jkt" }),
    })
    expect(unauthRes.status).toBe(401)

    // Login as JKT-only user
    const loginRes = await loginPost(
      new Request("http://127.0.0.1:4500/api/auth/login", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ email, password }),
      }),
    )
    expect(loginRes.status).toBe(200)
    currentCookieHeader = extractCookiePair(loginRes)
    expect(currentCookieHeader).not.toBe("")

    // Allowed on branch-jkt -> 200
    const jktExport = await exportGet(new Request("http://127.0.0.1:4500/api/branches/branch-jkt/export"), {
      params: Promise.resolve({ id: "branch-jkt" }),
    })
    expect(jktExport.status).toBe(200)
    expect(jktExport.headers.get("content-type")).toContain("text/csv")

    const jktPdf = await pdfGet(new Request("http://127.0.0.1:4500/api/branches/branch-jkt/pdf"), {
      params: Promise.resolve({ id: "branch-jkt" }),
    })
    expect(jktPdf.status).toBe(200)

    // Forbidden on branch-sby -> 403
    const sbyExport = await exportGet(new Request("http://127.0.0.1:4500/api/branches/branch-sby/export"), {
      params: Promise.resolve({ id: "branch-sby" }),
    })
    expect(sbyExport.status).toBe(403)

    const sbyPdf = await pdfGet(new Request("http://127.0.0.1:4500/api/branches/branch-sby/pdf"), {
      params: Promise.resolve({ id: "branch-sby" }),
    })
    expect(sbyPdf.status).toBe(403)

    currentCookieHeader = ""
  })
})
