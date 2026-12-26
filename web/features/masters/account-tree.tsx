"use client";

import { useEffect, useState } from "react";
import { api, apiAll } from "@/lib/api";
import { today } from "@/lib/business-date";
import { formatDecimal, sumDecimals } from "@/lib/decimal";
import type { Row } from "@/components/resource-list";

const text = (row: Row, key: string) => typeof row[key] === "string" ? row[key] as string : "";
const negate = (value: string) => /^0(\.0+)?$/.test(value) ? value : value.startsWith("-") ? value.slice(1) : `-${value}`;

/** Saldo per akun (debit dikurangi kredit), dijumlahkan ke seluruh induknya. */
export function accountBalances(accounts: { id: string; parentId?: unknown }[], trial: { accountId: string; debit: string; credit: string }[]) {
  const parents = new Map(accounts.map((account) => [account.id, typeof account.parentId === "string" ? account.parentId : ""]));
  const amounts = new Map<string, string[]>();
  for (const line of trial) {
    const net = sumDecimals([line.debit, negate(line.credit)]);
    for (let id = line.accountId, depth = 0; id && depth < 20; id = parents.get(id) ?? "", depth++) {
      amounts.set(id, [...(amounts.get(id) ?? []), net]);
    }
  }
  return new Map([...amounts].map(([id, values]) => [id, sumDecimals(values)]));
}

const money = (value = "0.00") => value.startsWith("-") ? `Rp ${formatDecimal(value.slice(1))} Kr` : `Rp ${formatDecimal(value)} Dr`;

export function AccountTree({ rows, onOpen }: { rows: Row[]; onOpen: (row: Row) => void }) {
  const [open, setOpen] = useState(true);
  const [all, setAll] = useState<Row[]>(rows);
  const [balances, setBalances] = useState<Map<string, string>>();
  const [failed, setFailed] = useState(false);

  useEffect(() => {
    let live = true;
    // Semua akun diambil ulang agar saldo induk tetap benar saat daftar sedang disaring.
    Promise.all([
      apiAll<Row>("/accounts"),
      api<{ data: { rows: { accountId: string; debit: string; credit: string }[] } }>(`/reports/trial-balance?asOfDate=${today()}`),
    ]).then(([accounts, report]) => {
      if (!live) return;
      setAll(accounts.data);
      setBalances(accountBalances(accounts.data, report.data.rows ?? []));
    }).catch(() => { if (live) setFailed(true); });
    return () => { live = false; };
  }, [rows]);

  const byId = new Map(all.map((row) => [row.id, row]));
  const visible = new Set<string>();
  for (const row of rows) {
    for (let id = row.id, depth = 0; id && !visible.has(id) && depth < 20; id = text(byId.get(id) ?? row, "parentId"), depth++) visible.add(id);
  }
  const shown = all.filter((row) => visible.has(row.id)).sort((a, b) => text(a, "code").localeCompare(text(b, "code"), "id", { numeric: true }));
  const childrenOf = (parent: string) => shown.filter((row) => parent ? row.parentId === parent : !visible.has(text(row, "parentId")));

  const line = (row: Row) => <>
    <button type="button" onClick={() => onOpen(row)}>{text(row, "name")}</button>
    <span className="badge">{text(row, "code")}</span>
    {row.active === false && <span className="badge">Nonaktif</span>}
    <span className="tree-amount">{balances ? money(balances.get(row.id)) : "…"}</span>
  </>;

  const branch = (parent: string) => <ul>
    {childrenOf(parent).map((row) => childrenOf(row.id).length
      ? <li key={row.id} className="tree-group"><details key={String(open)} open={open}><summary>{line(row)}</summary>{branch(row.id)}</details></li>
      : <li key={row.id}>{line(row)}</li>)}
  </ul>;

  return <div className="tree account-tree">
    <button type="button" className="button tree-toggle" onClick={() => setOpen(!open)}>{open ? "Tutup semua" : "Buka semua"}</button>
    {failed && <p className="notice" role="status">Saldo gagal dimuat.</p>}
    {branch("")}
  </div>;
}
