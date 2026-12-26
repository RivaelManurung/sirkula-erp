"use client";

import { useState } from "react";
import type { Row } from "@/components/resource-list";

const types: Record<string, string> = { transit: "Transit", quarantine: "Karantina" };

/** Gudang dikelompokkan per cabang. */
export function WarehouseTree({ rows, onOpen }: { rows: Row[]; onOpen: (row: Row) => void }) {
  const [open, setOpen] = useState(true);
  const branches = [...new Set(rows.map((row) => String(row.branchName || "Tanpa cabang")))].sort();
  return <div className="tree">
    <button type="button" className="button tree-toggle" onClick={() => setOpen(!open)}>{open ? "Tutup semua" : "Buka semua"}</button>
    {branches.map((branch) => <details key={`${branch}-${open}`} open={open}>
      <summary>{branch}</summary>
      <ul>
        {rows.filter((row) => String(row.branchName || "Tanpa cabang") === branch).map((row) => <li key={row.id}>
          <button type="button" onClick={() => onOpen(row)}>{String(row.name)} <span className="muted">{String(row.code)}</span></button>
          {types[String(row.type)] && <span className="badge">{types[String(row.type)]}</span>}
          {row.active === false && <span className="badge">Nonaktif</span>}
        </li>)}
      </ul>
    </details>)}
  </div>;
}
