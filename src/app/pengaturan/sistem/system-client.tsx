"use client"

import { useState } from "react"
import { Button } from "@/components/ui/button"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"
import { StatusBadge } from "@/components/erp-ui"
import {
  enqueueInvariantJobAction,
  retryJobAction,
  triggerBackupAction,
} from "@/app/actions/f0"

export function SystemClient({
  backups,
  jobs,
  configs,
  canOperate,
}: {
  backups: Array<{
    id: string
    fileName: string
    sizeBytes: string
    sha256: string | null
    encrypted: boolean
    offsiteStatus: string
    status: string
    createdAt: string
  }>
  jobs: Array<{
    id: string
    queue: string
    status: string
    attempts: number
    maxAttempts: number
    lastError: string | null
    createdAt: string
  }>
  configs: Array<{
    id: string
    category: string
    key: string
    label: string
    effectiveFrom: string
    legalBasis: string | null
    verified: boolean
    note: string | null
  }>
  canOperate: boolean
}) {
  const [msg, setMsg] = useState<{ type: "ok" | "err"; text: string } | null>(null)
  const [busy, setBusy] = useState<string | null>(null)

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

      <div className="panel p-4 grid gap-3">
        <div className="flex items-center justify-between gap-2 flex-wrap">
          <div>
            <h2>Backup Terenkripsi (ADM-09)</h2>
            <p>AES-256-GCM dengan checksum SHA-256.</p>
          </div>
          {canOperate && (
            <Button
              size="sm"
              className="primary-action"
              disabled={busy === "backup"}
              onClick={async () => {
                setBusy("backup")
                const res = await triggerBackupAction()
                setBusy(null)
                setMsg(res.ok ? { type: "ok", text: res.message ?? "Backup dibuat." } : { type: "err", text: res.error })
              }}
            >
              {busy === "backup" ? "Membuat backup…" : "Buat Backup Sekarang"}
            </Button>
          )}
        </div>
        <Table className="erp-table">
          <TableHeader>
            <TableRow>
              <TableHead>Berkas</TableHead>
              <TableHead>Ukuran</TableHead>
              <TableHead>Enkripsi</TableHead>
              <TableHead>Offsite</TableHead>
              <TableHead>Waktu</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {backups.map((b) => (
              <TableRow key={b.id}>
                <TableCell className="font-mono text-xs">{b.fileName}</TableCell>
                <TableCell className="text-xs tabular">{b.sizeBytes} B</TableCell>
                <TableCell><StatusBadge status={b.encrypted ? "Aman" : "Stok menipis"} /></TableCell>
                <TableCell className="text-xs">{b.offsiteStatus}</TableCell>
                <TableCell className="text-xs tabular">{b.createdAt.slice(0, 19).replace("T", " ")}</TableCell>
              </TableRow>
            ))}
            {backups.length === 0 && (
              <TableRow>
                <TableCell colSpan={5} className="text-center text-xs text-muted-foreground py-4">
                  Belum ada catatan backup.
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </div>

      <div className="panel p-4 grid gap-3">
        <div className="flex items-center justify-between gap-2 flex-wrap">
          <div>
            <h2>Antrean Job Latar Belakang (ADM-10)</h2>
            <p>Didukung pg-boss dengan retry otomatis dan tombol ulang manual.</p>
          </div>
          {canOperate && (
            <Button
              size="sm"
              variant="outline"
              disabled={busy === "job"}
              onClick={async () => {
                setBusy("job")
                const res = await enqueueInvariantJobAction()
                setBusy(null)
                setMsg(res.ok ? { type: "ok", text: res.message ?? "Diantrekan." } : { type: "err", text: res.error })
              }}
            >
              Antrekan Cek Invariant
            </Button>
          )}
        </div>
        <Table className="erp-table">
          <TableHeader>
            <TableRow>
              <TableHead>Queue</TableHead>
              <TableHead>Status</TableHead>
              <TableHead>Percobaan</TableHead>
              <TableHead>Error Terakhir</TableHead>
              <TableHead>Aksi</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {jobs.map((j) => (
              <TableRow key={j.id}>
                <TableCell className="font-mono text-xs">{j.queue}</TableCell>
                <TableCell><StatusBadge status={j.status === "completed" ? "Selesai" : j.status === "failed" ? "Jatuh tempo" : "Menunggu"} /></TableCell>
                <TableCell className="text-xs tabular">{j.attempts}/{j.maxAttempts}</TableCell>
                <TableCell className="text-xs text-red-700 max-w-xs truncate">{j.lastError ?? "—"}</TableCell>
                <TableCell>
                  {j.status === "failed" && canOperate && (
                    <Button
                      size="sm"
                      variant="outline"
                      disabled={busy === j.id}
                      onClick={async () => {
                        setBusy(j.id)
                        const res = await retryJobAction(j.id)
                        setBusy(null)
                        setMsg(res.ok ? { type: "ok", text: res.message ?? "Diulang." } : { type: "err", text: res.error })
                      }}
                    >
                      Coba Lagi
                    </Button>
                  )}
                </TableCell>
              </TableRow>
            ))}
            {jobs.length === 0 && (
              <TableRow>
                <TableCell colSpan={5} className="text-center text-xs text-muted-foreground py-4">
                  Belum ada job tercatat.
                </TableCell>
              </TableRow>
            )}
          </TableBody>
        </Table>
      </div>

      <div className="panel p-4 grid gap-3">
        <div>
          <h2>Konfigurasi Bertanggal Efektif (Lampiran A)</h2>
          <p>Tarif pajak, kepatuhan, dan parameter yang belum diverifikasi dari sumber resmi.</p>
        </div>
        <Table className="erp-table">
          <TableHeader>
            <TableRow>
              <TableHead>Kategori</TableHead>
              <TableHead>Konfigurasi</TableHead>
              <TableHead>Berlaku Dari</TableHead>
              <TableHead>Dasar Hukum</TableHead>
              <TableHead>Status Verifikasi</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {configs.map((c) => (
              <TableRow key={c.id}>
                <TableCell className="text-xs uppercase">{c.category}</TableCell>
                <TableCell className="text-xs">
                  <div className="font-medium">{c.label}</div>
                  {c.note && <div className="text-muted-foreground">{c.note}</div>}
                </TableCell>
                <TableCell className="text-xs tabular">{c.effectiveFrom}</TableCell>
                <TableCell className="text-xs">{c.legalBasis ?? "—"}</TableCell>
                <TableCell>
                  <StatusBadge status={c.verified ? "Aman" : "Ditinjau"} />
                  <span className="ml-2 text-xs">{c.verified ? "Terverifikasi" : "belum diverifikasi"}</span>
                </TableCell>
              </TableRow>
            ))}
          </TableBody>
        </Table>
      </div>
    </div>
  )
}
