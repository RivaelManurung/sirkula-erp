"use client"

import { useState } from "react"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { StatusBadge } from "@/components/erp-ui"
import { createUserAction, revokeSessionsAction } from "@/app/actions/f0"

interface UserRow {
  id: string
  name: string
  email: string
  active: boolean
  failedLoginAttempts: number
  lockedUntil: string | null
  roleIds: string[]
  branchIds: string[]
}

export function UsersClient({
  users,
  roles,
  branches,
  canCreate,
  canRevoke,
}: {
  users: UserRow[]
  roles: Array<{ id: string; code: string; name: string }>
  branches: Array<{ id: string; code: string; name: string }>
  canCreate: boolean
  canRevoke: boolean
}) {
  const [msg, setMsg] = useState<{ type: "ok" | "err"; text: string } | null>(null)
  const [busy, setBusy] = useState<string | null>(null)

  async function onCreate(e: React.FormEvent<HTMLFormElement>) {
    e.preventDefault()
    setMsg(null)
    setBusy("create")
    const res = await createUserAction(new FormData(e.currentTarget))
    setBusy(null)
    setMsg(res.ok ? { type: "ok", text: res.message ?? "Tersimpan." } : { type: "err", text: res.error })
    if (res.ok) e.currentTarget.reset()
  }

  return (
    <div className="grid gap-4">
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

      {canCreate && (
        <form onSubmit={onCreate} className="panel p-4 grid gap-3">
          <h2>Tambah Pengguna</h2>
          <div className="grid grid-cols-1 md:grid-cols-3 gap-2">
            <Input name="name" placeholder="Nama Lengkap" required />
            <Input name="email" type="email" placeholder="email@perusahaan.local" required />
            <Input name="password" type="password" placeholder="Kata sandi (min. 8)" required minLength={8} />
          </div>
          <div className="grid grid-cols-1 md:grid-cols-2 gap-3 text-xs">
            <div>
              <div className="font-medium mb-1">Peran</div>
              <div className="flex flex-wrap gap-2">
                {roles.map((r) => (
                  <label key={r.id} className="inline-flex items-center gap-1 border border-border rounded px-2 py-1 bg-white">
                    <input type="checkbox" name="roleIds" value={r.id} />
                    <span>{r.name}</span>
                  </label>
                ))}
              </div>
            </div>
            <div>
              <div className="font-medium mb-1">Akses Cabang</div>
              <div className="flex flex-wrap gap-2">
                {branches.map((b) => (
                  <label key={b.id} className="inline-flex items-center gap-1 border border-border rounded px-2 py-1 bg-white">
                    <input type="checkbox" name="branchIds" value={b.id} />
                    <span>{b.code} — {b.name}</span>
                  </label>
                ))}
              </div>
            </div>
          </div>
          <div>
            <Button type="submit" disabled={busy === "create"} className="primary-action h-8 text-xs">
              Buat Pengguna
            </Button>
          </div>
        </form>
      )}

      <div className="panel overflow-hidden">
        <Table className="erp-table">
          <TableHeader>
            <TableRow>
              <TableHead>Nama</TableHead>
              <TableHead>Email</TableHead>
              <TableHead>Peran</TableHead>
              <TableHead>Cabang</TableHead>
              <TableHead>Status</TableHead>
              <TableHead>Aksi</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {users.map((u) => (
              <TableRow key={u.id}>
                <TableCell className="text-xs font-medium">{u.name}</TableCell>
                <TableCell className="text-xs font-mono">{u.email}</TableCell>
                <TableCell className="text-xs">
                  {u.roleIds.map((id) => roles.find((r) => r.id === id)?.name ?? id).join(", ") || "—"}
                </TableCell>
                <TableCell className="text-xs font-mono">
                  {u.branchIds.map((id) => branches.find((b) => b.id === id)?.code ?? id).join(", ") || "—"}
                </TableCell>
                <TableCell>
                  <StatusBadge status={u.active ? "Aman" : "Stok menipis"} />
                </TableCell>
                <TableCell>
                  {canRevoke && (
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={busy === u.id}
                      onClick={async () => {
                        setBusy(u.id)
                        const res = await revokeSessionsAction(u.id)
                        setBusy(null)
                        setMsg(res.ok ? { type: "ok", text: res.message ?? "Selesai." } : { type: "err", text: res.error })
                      }}
                    >
                      Cabut Sesi
                    </Button>
                  )}
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
    </div>
  )
}
