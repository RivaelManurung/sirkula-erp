import { NextResponse } from "next/server"
import { auth } from "@/domain/auth/better-auth"
import {
  checkLoginLockout,
  recordFailedLogin,
  resetFailedLogin,
} from "@/domain/auth/session-guard"

export async function POST(req: Request) {
  const ip = req.headers.get("x-forwarded-for") ?? "127.0.0.1"
  let body: { email?: string; password?: string }
  try {
    body = await req.json()
  } catch {
    return NextResponse.json({ error: "Format permintaan tidak valid." }, { status: 400 })
  }

  const email = (body.email ?? "").trim().toLowerCase()
  const password = body.password ?? ""
  if (!email || !password) {
    return NextResponse.json({ error: "Email dan kata sandi wajib diisi." }, { status: 400 })
  }

  const lockout = await checkLoginLockout(email)
  if (lockout.locked) {
    return NextResponse.json(
      {
        error: lockout.lockedUntil
          ? `Akun terkunci sementara hingga ${lockout.lockedUntil.toLocaleTimeString("id-ID")}.`
          : "Akun tidak aktif. Hubungi Admin.",
      },
      { status: lockout.lockedUntil ? 429 : 403 },
    )
  }

  try {
    const response = await auth.api.signInEmail({
      body: { email, password },
      headers: req.headers,
      asResponse: true,
    })

    if (!response.ok) {
      const fail = await recordFailedLogin(email, ip)
      return NextResponse.json(
        {
          error: fail.lockedUntil
            ? "Terlalu banyak percobaan gagal. Akun dikunci 15 menit."
            : "Email atau kata sandi salah.",
        },
        { status: 401 },
      )
    }

    if (lockout.userId) {
      await resetFailedLogin(lockout.userId, email, ip)
    }
    return response
  } catch {
    await recordFailedLogin(email, ip)
    return NextResponse.json({ error: "Email atau kata sandi salah." }, { status: 401 })
  }
}
