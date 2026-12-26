import { sql } from "drizzle-orm"
import { NextResponse } from "next/server"
import { db } from "@/db"

export const dynamic = "force-dynamic"

export async function GET() {
  try {
    await db.execute(sql`SELECT 1`)
    return NextResponse.json({ ok: true, service: "sirkula-erp", phase: "F0" })
  } catch (err) {
    return NextResponse.json(
      { ok: false, error: err instanceof Error ? err.message : "DB error" },
      { status: 503 },
    )
  }
}
