"use client";

import { useState } from "react";
import { Plus, Trash2 } from "lucide-react";
import { Select } from "@/components/select";
import type { Option } from "@/components/filter-bar";
import { compareDecimal, formatDecimal, groupTyping, parseIdrAmount, sumDecimals } from "@/lib/decimal";

type Entry = { accountId: string; debit: string; credit: string; memo: string; branchId?: string; partyId?: string; departmentId?: string; projectId?: string };
const blank = (): Entry => ({ accountId: "", debit: "", credit: "", memo: "" });

export function journalPayload(raw: unknown, branchId: unknown) {
  const lines = JSON.parse(String(raw)) as Entry[];
  const parsed = lines.map((line, index) => {
    const debit = parseIdrAmount(line.debit || "0");
    const credit = parseIdrAmount(line.credit || "0");
    if (debit === null || credit === null || !line.accountId) throw new Error(`Baris ${index + 1}: periksa akun, debit, dan kredit.`);
    if ((debit === "0.00") === (credit === "0.00")) throw new Error(`Baris ${index + 1}: isi satu nominal debit atau kredit yang lebih dari nol.`);
    return { ...line, branchId: line.branchId || branchId, debit, credit };
  });
  if (parsed.length < 2 || compareDecimal(sumDecimals(parsed.map((line) => line.debit)), sumDecimals(parsed.map((line) => line.credit))) !== 0) {
    throw new Error("Jurnal memerlukan minimal dua baris dengan total debit dan kredit yang sama.");
  }
  return parsed;
}

export function JournalLines({ accounts, initial = [] }: { accounts: Option[]; initial?: Entry[] }) {
  const [lines, setLines] = useState(() => initial.length ? initial.map((line) => ({
    ...line, debit: formatDecimal(line.debit), credit: formatDecimal(line.credit),
  })) : [blank(), blank()]);
  const patch = (index: number, update: Partial<Entry>) => setLines((current) => current.map((line, at) => at === index ? { ...line, ...update } : line));
  const total = (key: "debit" | "credit") => formatDecimal(sumDecimals(lines.map((line) => parseIdrAmount(line[key]) ?? "0")));
  return <>
    <input type="hidden" name="lines" value={JSON.stringify(lines)} />
    <div className="table-region"><table aria-label="Baris jurnal">
      <thead><tr><th>Akun</th><th>Debit</th><th>Kredit</th><th>Keterangan</th><th /></tr></thead>
      <tbody>{lines.map((line, index) => <tr key={index}>
        <td><Select aria-label={`Akun baris ${index + 1}`} required value={line.accountId} onChange={(event) => patch(index, { accountId: event.target.value })}>
          <option value="">Pilih akun</option>
          {accounts.map((account) => <option key={account.value} value={account.value}>{account.label}</option>)}
        </Select></td>
        {(["debit", "credit"] as const).map((side) => <td key={side}><input inputMode="decimal" aria-label={`${side} baris ${index + 1}`} value={line[side]}
          onChange={(event) => { groupTyping(event.currentTarget, event.nativeEvent); patch(index, { [side]: event.currentTarget.value }); }} /></td>)}
        <td><input aria-label={`Keterangan baris ${index + 1}`} value={line.memo} onChange={(event) => patch(index, { memo: event.target.value })} /></td>
        <td><button type="button" className="button icon-button" disabled={lines.length <= 2} aria-label={`Hapus baris ${index + 1}`}
          onClick={() => setLines((current) => current.filter((_, at) => at !== index))}><Trash2 /></button></td>
      </tr>)}</tbody>
      <tfoot><tr><th>Total</th><td>{total("debit")}</td><td>{total("credit")}</td><td colSpan={2} /></tr></tfoot>
    </table></div>
    <button type="button" className="button" onClick={() => setLines((current) => [...current, blank()])}><Plus /> Tambah baris</button>
  </>;
}
