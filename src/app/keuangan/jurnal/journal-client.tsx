"use client"

import { useState } from "react"
import { useRouter } from "next/navigation"
import {
  createJournalDraftAction,
  postJournalDraftAction,
  reverseJournalDraftAction,
} from "@/app/actions/f1"
import { Button } from "@/components/ui/button"
import { Input } from "@/components/ui/input"
import { Badge } from "@/components/ui/badge"
import { Table, TableBody, TableCell, TableHead, TableHeader, TableRow } from "@/components/ui/table"

export function JournalClient({
  accounts,
  drafts,
  entries,
  branches,
}: {
  accounts: Array<{ id: string; code: string; name: string }>
  drafts: Array<{
    id: string
    number: string | null
    postingDate: string
    description: string
    status: string
  }>
  entries: Array<{
    id: string
    number: string
    postingDate: string
    sourceType: string
    purpose: string
    description: string
  }>
  branches: Array<{ id: string; code: string }>
}) {
  const router = useRouter()
  const [branchId, setBranchId] = useState(branches[0]?.id ?? "")
  const [postingDate, setPostingDate] = useState("2026-12-26")
  const [description, setDescription] = useState("")
  const [debitAcc, setDebitAcc] = useState(accounts[0]?.id ?? "")
  const [creditAcc, setCreditAcc] = useState(accounts[1]?.id ?? accounts[0]?.id ?? "")
  const [amount, setAmount] = useState("100000.00")
  const [error, setError] = useState<string | null>(null)

  async function onCreate(e: React.FormEvent) {
    e.preventDefault()
    setError(null)
    const res = await createJournalDraftAction({
      branchId,
      docDate: postingDate,
      postingDate,
      description,
      lines: [
        { accountId: debitAcc, branchId, debit: amount, credit: "0.00", description },
        { accountId: creditAcc, branchId, debit: "0.00", credit: amount, description },
      ],
    })
    if (!res.ok) {
      setError(res.error)
      return
    }
    setDescription("")
    router.refresh()
  }

  async function onPost(id: string) {
    setError(null)
    const res = await postJournalDraftAction(id, `ju-${id}`)
    if (!res.ok) setError(res.error)
    router.refresh()
  }

  async function onReverse(id: string) {
    const reason = window.prompt("Alasan pembalikan jurnal:")
    if (!reason) return
    setError(null)
    const res = await reverseJournalDraftAction(id, reason)
    if (!res.ok) setError(res.error)
    router.refresh()
  }

  return (
    <div className="space-y-4">
      <form onSubmit={onCreate} className="panel p-4 grid grid-cols-1 md:grid-cols-3 gap-3 items-end">
        <div className="space-y-1">
          <label className="text-xs font-medium">Cabang</label>
          <select className="form-select w-full" value={branchId} onChange={(e) => setBranchId(e.target.value)}>
            {branches.map((b) => <option key={b.id} value={b.id}>{b.code}</option>)}
          </select>
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Tanggal Posting</label>
          <Input type="date" value={postingDate} onChange={(e) => setPostingDate(e.target.value)} required />
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Nominal</label>
          <Input value={amount} onChange={(e) => setAmount(e.target.value)} required />
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Akun Debit</label>
          <select className="form-select w-full" value={debitAcc} onChange={(e) => setDebitAcc(e.target.value)}>
            {accounts.map((a) => <option key={a.id} value={a.id}>{a.code} — {a.name}</option>)}
          </select>
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Akun Kredit</label>
          <select className="form-select w-full" value={creditAcc} onChange={(e) => setCreditAcc(e.target.value)}>
            {accounts.map((a) => <option key={a.id} value={a.id}>{a.code} — {a.name}</option>)}
          </select>
        </div>
        <div className="space-y-1">
          <label className="text-xs font-medium">Keterangan</label>
          <Input value={description} onChange={(e) => setDescription(e.target.value)} placeholder="Uraian jurnal" required />
        </div>
        <div className="md:col-span-3 flex items-center gap-3">
          <Button type="submit">Simpan Draft Jurnal</Button>
          {error && <p className="text-xs text-destructive">{error}</p>}
        </div>
      </form>

      <div className="panel overflow-x-auto">
        <div className="inner-heading"><h2>Draft & Jurnal Manual</h2></div>
        <Table className="erp-table">
          <TableHeader>
            <TableRow>
              <TableHead>Nomor</TableHead>
              <TableHead>Tanggal</TableHead>
              <TableHead>Keterangan</TableHead>
              <TableHead>Status</TableHead>
              <TableHead>Aksi</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {drafts.map((d) => (
              <TableRow key={d.id}>
                <TableCell className="tabular font-medium">{d.number ?? "(draft)"}</TableCell>
                <TableCell className="tabular">{d.postingDate}</TableCell>
                <TableCell>{d.description}</TableCell>
                <TableCell><Badge variant="outline">{d.status}</Badge></TableCell>
                <TableCell className="flex gap-1">
                  {d.status === "draft" && (
                    <Button size="sm" variant="outline" onClick={() => onPost(d.id)}>Posting</Button>
                  )}
                  {d.status === "posted" && (
                    <Button size="sm" variant="outline" onClick={() => onReverse(d.id)}>Balik</Button>
                  )}
                </TableCell>
              </TableRow>
            ))}
            {drafts.length === 0 && (
              <TableRow><TableCell colSpan={5} className="text-muted-foreground">Belum ada jurnal manual.</TableCell></TableRow>
            )}
          </TableBody>
        </Table>
      </div>

      <div className="panel overflow-x-auto">
        <div className="inner-heading"><h2>Buku Besar Terposting (Append-Only)</h2></div>
        <Table className="erp-table">
          <TableHeader>
            <TableRow>
              <TableHead>Nomor</TableHead>
              <TableHead>Tanggal</TableHead>
              <TableHead>Sumber</TableHead>
              <TableHead>Purpose</TableHead>
              <TableHead>Keterangan</TableHead>
            </TableRow>
          </TableHeader>
          <TableBody>
            {entries.map((e) => (
              <TableRow key={e.id}>
                <TableCell className="tabular font-medium">{e.number}</TableCell>
                <TableCell className="tabular">{e.postingDate}</TableCell>
                <TableCell>{e.sourceType}</TableCell>
                <TableCell><Badge variant="outline">{e.purpose}</Badge></TableCell>
                <TableCell>{e.description}</TableCell>
              </TableRow>
            ))}
            {entries.length === 0 && (
              <TableRow><TableCell colSpan={5} className="text-muted-foreground">Belum ada entri buku besar.</TableCell></TableRow>
            )}
          </TableBody>
        </Table>
      </div>
    </div>
  )
}
