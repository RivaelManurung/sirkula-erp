"use client";

import { useState } from "react";
import { formatDecimal, fromScaledBigInt, isZeroDecimal, toScaledBigInt } from "@/lib/decimal";

export type Month = { month: string; sales?: string; purchases?: string };
const series = [{ key: "sales", label: "Penjualan" }, { key: "purchases", label: "Pembelian" }] as const;
const months = new Intl.DateTimeFormat("id-ID", { month: "short", year: "2-digit", timeZone: "UTC" });
const zero = BigInt(0);

export function MonthlyChart({ rows }: { rows: Month[] }) {
  const [active, setActive] = useState<string>();
  const visible = series.filter(({ key }) => rows.some((row) => row[key] !== undefined));
  const values = rows.flatMap((row) => visible.map(({ key }) => toScaledBigInt(row[key] ?? "", 2) ?? zero));
  const min = values.reduce((limit, value) => value < limit ? value : limit, zero);
  const max = values.reduce((limit, value) => value > limit ? value : limit, zero);
  if (max === min) return <p className="muted">Belum ada data</p>;

  const top = 12;
  const height = 140;
  const step = 84;
  const y = (value: bigint) => top + Number((max - value) * BigInt(height * 100) / (max - min)) / 100;
  const baseline = y(zero);
  const hovered = rows.find((row) => row.month === active);
  const label = (month: string) => months.format(new Date(`${month}-01T00:00:00Z`));

  return <>
    <ul className="chart-legend">
      {visible.map(({ key, label }) => <li key={key}><span className={`chart-key ${key}`} />{label}</li>)}
    </ul>
    <svg className="dashboard-chart" viewBox={`0 0 ${rows.length * step} 180`} role="group" aria-label="Penjualan dan pembelian per bulan dalam rupiah">
      <line x1="0" x2={rows.length * step} y1={baseline} y2={baseline} className="chart-axis" />
      {rows.map((row, index) => <g key={row.month} tabIndex={0}
        onFocus={() => setActive(row.month)} onBlur={() => setActive(undefined)}
        onMouseEnter={() => setActive(row.month)} onMouseLeave={() => setActive(undefined)}
        aria-label={`${label(row.month)}. ${visible.map(({ key, label }) => row[key] === undefined ? "" : `${label} Rp ${formatDecimal(row[key])}`).filter(Boolean).join(", ")}`}>
        <rect x={index * step + 2} y="1" width={step - 4} height="175" rx="4" className={row.month === active ? "chart-active" : "chart-hit"} />
        {visible.map(({ key }, item) => {
          const amount = row[key];
          if (amount === undefined || isZeroDecimal(amount)) return null;
          const position = y(toScaledBigInt(amount, 2) ?? zero);
          return <rect key={key} x={index * step + (step - visible.length * 24) / 2 + item * 24}
            y={Math.min(position, baseline)} width="20" height={Math.max(1, Math.abs(position - baseline))} rx="2" className={key} />;
        })}
        <text x={index * step + step / 2} y="174" textAnchor="middle">{label(row.month)}</text>
      </g>)}
    </svg>
    <div className="chart-caption">
      {hovered ? <span>{label(hovered.month)} · {visible.flatMap(({ key, label }) => {
        const value = hovered[key];
        return value === undefined ? [] : [`${label} Rp ${formatDecimal(value)}`];
      }).join(" · ")}</span>
        : <span>{min < zero ? `Rp ${formatDecimal(fromScaledBigInt(min, 2))} hingga ` : "Skala hingga "}Rp {formatDecimal(fromScaledBigInt(max, 2))}</span>}
    </div>
  </>;
}
