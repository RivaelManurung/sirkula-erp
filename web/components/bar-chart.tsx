"use client";

import { useState } from "react";
import { formatDecimal, fromScaledBigInt, toScaledBigInt } from "@/lib/decimal";

export type BarRow = { key: string; label: string; values: (string | undefined)[] };

const zero = BigInt(0);
const ten = BigInt(10);

/** Jarak garis bantu yang bulat (1, 2, 2,5, 5 × 10ⁿ) untuk paling banyak empat ruas. */
function niceStep(range: bigint) {
  const raw = range / BigInt(4) || BigInt(1);
  let power = BigInt(1);
  while (power * ten <= raw) power *= ten;
  return [power, power * BigInt(2), power * BigInt(5) / BigInt(2), power * BigInt(5)].find((step) => step >= raw) ?? power * ten;
}

/** Angka sumbu yang ringkas: 2.500.000 menjadi "2,5 jt". Masukan dalam sen. */
function shortAmount(cents: bigint) {
  const sign = cents < zero ? "-" : "";
  const units = (cents < zero ? -cents : cents) / BigInt(100);
  for (const [size, suffix] of [[BigInt(1_000_000_000_000), " T"], [BigInt(1_000_000_000), " M"], [BigInt(1_000_000), " jt"], [BigInt(1_000), " rb"]] as const) {
    if (units < size) continue;
    const tenths = units * ten / size;
    return `${sign}${formatDecimal(String(tenths / ten))}${tenths % ten ? `,${tenths % ten}` : ""}${suffix}`;
  }
  return `${sign}${units}`;
}

export function BarChart({ label, series, rows }: { label: string; series: string[]; rows: BarRow[] }) {
  const [active, setActive] = useState<string>();
  const cents = rows.map((row) => row.values.map((value) => toScaledBigInt(value ?? "", 2) ?? zero));
  const low = cents.flat().reduce((limit, value) => value < limit ? value : limit, zero);
  const high = cents.flat().reduce((limit, value) => value > limit ? value : limit, zero);
  if (high === low) return <p className="muted">Belum ada data</p>;

  const step = niceStep(high - low);
  const top = high > zero ? (high + step - BigInt(1)) / step * step : zero;
  const bottom = low < zero ? (low - step + BigInt(1)) / step * step : zero;
  // Persen hanya untuk geometri; nilai uang tetap BigInt.
  const share = (amount: bigint) => Number(amount * BigInt(10_000) / (top - bottom)) / 100;
  const ticks: bigint[] = [];
  for (let tick = bottom; tick <= top; tick += step) ticks.push(tick);
  const describe = (row: BarRow) => series.flatMap((name, index) => row.values[index] === undefined ? [] : [{ name, index, text: `Rp ${formatDecimal(row.values[index]!)}` }]);

  return <figure className="chart">
    {series.length > 1 && <ul className="chart-legend">
      {series.map((name, index) => <li key={name}><span className={`chart-key series-${index}`} />{name}</li>)}
    </ul>}
    <div className="chart-body">
      <div className="chart-scale" aria-hidden="true">
        {ticks.map((tick) => <span key={String(tick)} style={{ bottom: `${share(tick - bottom)}%` }}>{shortAmount(tick)}</span>)}
      </div>
      <div className="chart-plot" role="group" aria-label={label}>
        {ticks.map((tick) => <i key={String(tick)} className={tick === zero ? "chart-grid base" : "chart-grid"} style={{ bottom: `${share(tick - bottom)}%` }} />)}
        {rows.map((row, position) => <button key={row.key} type="button" className="chart-group"
          onFocus={() => setActive(row.key)} onBlur={() => setActive(undefined)}
          onMouseEnter={() => setActive(row.key)} onMouseLeave={() => setActive(undefined)}
          aria-label={`${row.label}. ${describe(row).map((item) => `${item.name} ${item.text}`).join(", ")}`}>
          {series.map((name, index) => {
            const amount = cents[position][index] ?? zero;
            return <span key={name} className={`chart-bar series-${index}${amount < zero ? " negative" : ""}`}
              style={{ bottom: `${share((amount < zero ? amount : zero) - bottom)}%`, height: `${share(amount < zero ? -amount : amount)}%`,
                // Satu seri dibuat lebih lebar agar tidak tampak seperti garis.
                width: series.length === 1 ? 32 : 14, left: `calc(50% + ${series.length === 1 ? -18 : (index - series.length / 2) * 18}px)`, visibility: amount === zero ? "hidden" : undefined }} />;
          })}
          {active === row.key && <span className={`chart-tip${position === 0 ? " first" : position === rows.length - 1 ? " last" : ""}`}>
            <strong>{row.label}</strong>
            {describe(row).map((item) => <span key={item.name}><i className={`chart-key series-${item.index}`} />{item.name}<b>{item.text}</b></span>)}
          </span>}
        </button>)}
      </div>
    </div>
    <div className="chart-labels" aria-hidden="true">{rows.map((row) => <span key={row.key} title={row.label}>{row.label}</span>)}</div>
  </figure>;
}
