"use client"

import { useState } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { saveCompanyAction } from "@/app/actions/f0"

export function CompanyClient({
  company,
  canEdit,
}: {
  company: {
    name: string
    legalName: string
    npwp: string | null
    isPkp: boolean
    taxRegime: string
    address: string | null
    phone: string | null
    email: string | null
    letterhead: string | null
    fiscalYearStartMonth: number
  }
  canEdit: boolean
}) {
  const [msg, setMsg] = useState<{ type: "ok" | "err"; text: string } | null>(null)
  const [busy, setBusy] = useState(false)

  async function onSubmit(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault()
    setMsg(null)
    setBusy(true)
    const res = await saveCompanyAction(new FormData(e.currentTarget))
    setBusy(false)
    setMsg(res.ok ? { type: "ok", text: res.message ?? "Tersimpan." } : { type: "err", text: res.error })
  }

  return (
    <form onSubmit={onSubmit} className="panel p-5 grid gap-4 max-w-2xl">
      {msg && (
        <div
          role={msg.type === "err" ? "alert" : "status"}
          className={`rounded-md border px-3 py-2 text-xs ${
            msg.type === "ok"
              ? "border-emerald-200 bg-emerald-50 text-emerald-800"
              : "border-red-200 bg-red-50 text-red-700"
          }`}
        >
          {msg.text}
        </div>
      )}
      <div className="grid grid-cols-1 md:grid-cols-2 gap-3">
        <label className="grid gap-1 text-xs">
          <span className="font-medium">Nama Perusahaan</span>
          <Input name="name" defaultValue={company.name} disabled={!canEdit} required />
        </label>
        <label className="grid gap-1 text-xs">
          <span className="font-medium">Nama Legal (Akta)</span>
          <Input name="legalName" defaultValue={company.legalName} disabled={!canEdit} required />
        </label>
        <label className="grid gap-1 text-xs">
          <span className="font-medium">NPWP</span>
          <Input name="npwp" defaultValue={company.npwp ?? ""} disabled={!canEdit} />
        </label>
        <label className="grid gap-1 text-xs">
          <span className="font-medium">Rezim PPh</span>
          <select
            name="taxRegime"
            defaultValue={company.taxRegime}
            disabled={!canEdit}
            className="h-9 rounded-md border border-input bg-white px-2 text-xs"
          >
            <option value="umum">Umum (PT biasa)</option>
            <option value="umkm_final">PPh Final UMKM (cek syarat)</option>
          </select>
        </label>
        <label className="grid gap-1 text-xs">
          <span className="font-medium">Telepon</span>
          <Input name="phone" defaultValue={company.phone ?? ""} disabled={!canEdit} />
        </label>
        <label className="grid gap-1 text-xs">
          <span className="font-medium">Email</span>
          <Input name="email" type="email" defaultValue={company.email ?? ""} disabled={!canEdit} />
        </label>
        <label className="grid gap-1 text-xs md:col-span-2">
          <span className="font-medium">Alamat</span>
          <Input name="address" defaultValue={company.address ?? ""} disabled={!canEdit} />
        </label>
        <label className="grid gap-1 text-xs md:col-span-2">
          <span className="font-medium">Kop Dokumen</span>
          <Input name="letterhead" defaultValue={company.letterhead ?? ""} disabled={!canEdit} />
        </label>
        <label className="grid gap-1 text-xs">
          <span className="font-medium">Bulan Awal Tahun Buku (1–12)</span>
          <Input
            name="fiscalYearStartMonth"
            type="number"
            min={1}
            max={12}
            defaultValue={company.fiscalYearStartMonth}
            disabled={!canEdit}
          />
        </label>
        <label className="flex items-center gap-2 text-xs pt-5">
          <input type="checkbox" name="isPkp" defaultChecked={company.isPkp} disabled={!canEdit} />
          <span>Status PKP (default; konfirmasi pemilik)</span>
        </label>
      </div>
      {canEdit && (
        <div>
          <Button type="submit" disabled={busy} className="primary-action h-8 text-xs">
            {busy ? "Menyimpan…" : "Simpan Profil"}
          </Button>
        </div>
      )}
    </form>
  )
}
