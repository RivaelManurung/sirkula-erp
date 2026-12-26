import crypto from "node:crypto"
import { NextRequest } from "next/server"
import { describe, expect, it, vi } from "vitest"
import { loadActorById } from "@/domain/auth/authorize"
import { createUserAccount } from "@/domain/system/admin-service"
import { escapeCsvCell } from "@/domain/shared/csv"
import { neutralizeFormulaCell } from "@/domain/shared/excel"

let currentCookieHeader = ""
vi.mock("next/headers", () => ({
  headers: async () => new Headers(currentCookieHeader ? { cookie: currentCookieHeader } : {}),
  cookies: async () => ({
    get: () => undefined,
    getAll: () => [],
  }),
}))

function extractCookiePair(res: Response): string {
  const raw = res.headers.getSetCookie?.() ?? []
  if (raw.length > 0) return raw.map((c) => c.split(";")[0]).join("; ")
  const single = res.headers.get("set-cookie")
  return single ? single.split(";")[0] : ""
}

describe("F1 HTTP Auth, Branch Isolation & Formula Injection", () => {
  it("menolak akses tanpa sesi (401) pada semua route API F1", async () => {
    currentCookieHeader = ""
    const { GET: invExport } = await import("@/app/api/inventory/export/route")
    const { GET: tbExport } = await import("@/app/api/accounting/trial-balance/export/route")
    const { POST: invImport } = await import("@/app/api/inventory/import/route")
    const { GET: attGet } = await import("@/app/api/attachments/route")

    expect((await invExport(new NextRequest("http://127.0.0.1:4500/api/inventory/export"))).status).toBe(401)
    expect((await tbExport(new NextRequest("http://127.0.0.1:4500/api/accounting/trial-balance/export"))).status).toBe(401)
    expect((await attGet(new NextRequest("http://127.0.0.1:4500/api/attachments?entity=item&entityId=x"))).status).toBe(401)

    const fd = new FormData()
    fd.append("branchId", "branch-jkt")
    expect(
      (
        await invImport(
          new NextRequest("http://127.0.0.1:4500/api/inventory/import", {
            method: "POST",
            body: fd,
          }),
        )
      ).status,
    ).toBe(401)
  })

  it("menegakkan akses cabang & peran pada ekspor stok dan neraca saldo lewat cookie sesi nyata", async () => {
    const admin = await loadActorById("user-admin")
    if (!admin) throw new Error("Admin seed tidak ditemukan")

    const password = "PasswordF1Test123!"
    const gudangEmail = `gudang-http-${crypto.randomUUID().slice(0, 6)}@sirkula.local`
    await createUserAccount(admin, {
      name: "Gudang JKT",
      email: gudangEmail,
      password,
      roleIds: ["role-gudang"],
      branchIds: ["branch-jkt"],
    })

    const { POST: loginPost } = await import("@/app/api/auth/login/route")
    const loginRes = await loginPost(
      new Request("http://127.0.0.1:4500/api/auth/login", {
        method: "POST",
        headers: { "Content-Type": "application/json" },
        body: JSON.stringify({ email: gudangEmail, password }),
      }),
    )
    expect(loginRes.status).toBe(200)
    currentCookieHeader = extractCookiePair(loginRes)
    expect(currentCookieHeader).not.toBe("")

    const { GET: invExport } = await import("@/app/api/inventory/export/route")
    const { GET: tbExport } = await import("@/app/api/accounting/trial-balance/export/route")

    // Gudang JKT boleh ekspor stok JKT (200), ditolak untuk SBY (403)
    const okJkt = await invExport(
      new NextRequest("http://127.0.0.1:4500/api/inventory/export?branchId=branch-jkt&format=csv"),
    )
    expect(okJkt.status).toBe(200)

    const denySby = await invExport(
      new NextRequest("http://127.0.0.1:4500/api/inventory/export?branchId=branch-sby&format=csv"),
    )
    expect(denySby.status).toBe(403)

    // Gudang tidak punya hak accounting:export -> 403
    const denyTb = await tbExport(
      new NextRequest("http://127.0.0.1:4500/api/accounting/trial-balance/export?branchId=branch-jkt"),
    )
    expect(denyTb.status).toBe(403)

    // Excel export untuk JKT -> 200
    const okXlsx = await invExport(
      new NextRequest("http://127.0.0.1:4500/api/inventory/export?branchId=branch-jkt&format=xlsx"),
    )
    expect(okXlsx.status).toBe(200)
    expect(okXlsx.headers.get("content-type")).toContain("spreadsheetml")

    currentCookieHeader = ""
  })

  it("ADM-12: menetralkan formula injection pada CSV dan Excel", () => {
    expect(escapeCsvCell("=CMD|' /C calc'!A0")).toBe("'=CMD|' /C calc'!A0")
    expect(neutralizeFormulaCell("+SUM(A1:A2)")).toBe("'+SUM(A1:A2)")
    expect(neutralizeFormulaCell("@alert")).toBe("'@alert")
    expect(neutralizeFormulaCell("Normal")).toBe("Normal")
  })
})
