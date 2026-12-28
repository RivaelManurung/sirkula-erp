"use client";

import Link from "next/link";
import { useEffect, useState } from "react";
import { ArrowRight, ChartColumn, Check, Circle, Upload } from "lucide-react";
import { api, has } from "@/lib/api";
import { formatDecimal, toScaledBigInt } from "@/lib/decimal";
import { modules } from "@/lib/navigation";
import type { Row, Workspace } from "@/lib/workspaces";
import { PageHeader } from "./page-header";
import { useSession } from "./session";

const reportTitles = /^(Laporan|Umur|Buku Besar|Neraca|Kartu Stok|Open Item|Rekening Pelanggan|Telusur|Dikirim Belum)/;

/** Memuat tiap endpoint sekali; endpoint yang ditolak atau gagal bernilai null. */
function useRows(endpoints: string[]) {
  const [data, setData] = useState<Record<string, Row[] | null>>({});
  const key = [...new Set(endpoints)].join(" ");
  useEffect(() => {
    let live = true;
    for (const endpoint of key.split(" ").filter(Boolean)) {
      api<{ data: Row[] | { rows?: Row[] } | null }>(`${endpoint}${endpoint.includes("?") ? "&" : "?"}limit=200`)
        .then(({ data: found }) => live && setData((current) => ({ ...current, [endpoint]: Array.isArray(found) ? found : found?.rows ?? [] })))
        .catch(() => live && setData((current) => ({ ...current, [endpoint]: null })));
    }
    return () => { live = false; };
  }, [key]);
  return data;
}

function Guide({ workspace, data }: { workspace: Workspace; data: Record<string, Row[] | null> }) {
  const storage = `guide-hidden-${workspace.slug}`;
  const [hidden, setHidden] = useState(true);
  const [picked, setPicked] = useState<number>();
  const [skipped, setSkipped] = useState<string[]>([]);
  useEffect(() => {
    setHidden(localStorage.getItem(storage) === "1");
    setSkipped((localStorage.getItem(`${storage}-skipped`) ?? "").split("|").filter(Boolean));
  }, [storage]);
  const done = workspace.steps.map((step) => skipped.includes(step.title) || (data[step.endpoint] ?? []).some(step.match ?? (() => true)));
  function skip(title: string) {
    const next = [...skipped, title];
    localStorage.setItem(`${storage}-skipped`, next.join("|"));
    setSkipped(next);
    setPicked(undefined);
  }
  const loaded = workspace.steps.every((step) => data[step.endpoint] !== undefined);
  const count = done.filter(Boolean).length;
  if (hidden || !loaded || count === workspace.steps.length) return null;
  const open = picked ?? done.indexOf(false);

  return <section className="guide">
    <header>
      <div>
        <h2>{workspace.guide}</h2>
        <p className="muted">{count} dari {workspace.steps.length} langkah selesai</p>
      </div>
      <button type="button" className="button ghost" onClick={() => { localStorage.setItem(storage, "1"); setHidden(true); }}>Sembunyikan</button>
    </header>
    <div className="guide-progress" aria-hidden="true">{done.map((ok, index) => <span key={index} className={ok ? "done" : undefined} />)}</div>
    <ol>
      {workspace.steps.map((step, index) => <li key={step.title} className={index === open ? "open" : undefined}>
        <button type="button" className="guide-step" aria-expanded={index === open} onClick={() => setPicked(index)}>
          {done[index] ? <Check aria-label="Selesai" /> : <Circle aria-hidden="true" />}{step.title}
          {step.optional && <span className="badge">Opsional</span>}
        </button>
        {index === open && <div className="guide-body">
          <p className="muted">{step.description}</p>
          <div className="inline-actions">
            <Link className="button primary" href={step.href}>{step.action} <ArrowRight /></Link>
            {step.importable && <Link className="button" href="/settings/import"><Upload /> Impor</Link>}
            {!done[index] && <button type="button" className="button" onClick={() => skip(step.title)}>Lewati</button>}
          </div>
        </div>}
      </li>)}
    </ol>
  </section>;
}

function Summary({ workspace, data }: { workspace: Workspace; data: Record<string, Row[] | null> }) {
  const chart = workspace.chart;
  if (!chart) return null;
  const rows = data[chart.endpoint];
  const bars = rows ? chart.bars(rows) : [];
  const zero = BigInt(0);
  const values = bars.map((bar) => toScaledBigInt(bar.value, 2) ?? zero);
  const max = values.reduce((highest, value) => value > highest ? value : highest, zero);
  return <section className="summary">
    <h2>{chart.title}</h2>
    {max > zero ? <ul className="bars">
      {bars.map((bar, index) => <li key={bar.label} title={`${bar.label}: Rp ${formatDecimal(bar.value)}`}>
        <span className="bar-value">{formatDecimal(bar.value)}</span>
        <span className="bar-track"><span className="bar" style={{ height: `${(values[index] > zero ? values[index] * BigInt(100) / max : zero)}%` }} /></span>
        <span className="muted bar-label">{bar.label}</span>
      </li>)}
    </ul> : <div className="summary-empty">
      <span className="empty-icon"><ChartColumn /></span>
      <p className="muted">{rows === null ? "Data ini tidak tersedia untuk peran Anda." : chart.empty}</p>
    </div>}
  </section>;
}

export function WorkspaceHome({ workspace, children }: { workspace: Workspace; children?: React.ReactNode }) {
  const user = useSession();
  const data = useRows([
    ...workspace.steps.map((step) => step.endpoint),
    ...workspace.stats.map((stat) => stat.endpoint),
    ...(workspace.chart ? [workspace.chart.endpoint] : []),
  ]);
  const reports = (modules.find((module) => module.title === workspace.module)?.screens ?? [])
    .filter((screen) => reportTitles.test(screen.title) && (!screen.permissions || has(user, screen.permissions)));

  return <>
    <PageHeader title={workspace.module} />
    <div className="workspace-home">
      <Guide workspace={workspace} data={data} />
      {children}
      <Summary workspace={workspace} data={data} />
      <div className="stats">
        {workspace.stats.map((stat) => {
          const rows = data[stat.endpoint];
          return <Link key={stat.label} href={stat.href} className="stat">
            <span className="muted">{stat.label}</span>
            <strong>{rows ? `${stat.count ? stat.count(rows) : rows.length}${rows.length >= 200 ? "+" : ""}` : "—"}</strong>
          </Link>;
        })}
      </div>
      {!!reports.length && <section className="report-links">
        <h2>Laporan {workspace.module}</h2>
        {reports.map((screen) => <Link key={screen.path} href={screen.path}>{screen.title}</Link>)}
      </section>}
    </div>
  </>;
}
