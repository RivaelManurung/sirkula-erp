"use client";

import Link from "next/link";
import { ChartColumn, ChevronDown, List, Rows3 } from "lucide-react";
import type { Screen } from "@/lib/navigation";
import { ActionMenu } from "./action-menu";

export function ListViewMenu({ reports, compact, onChange, tree }: {
  reports: Screen[];
  compact: boolean;
  tree?: boolean;
  onChange: (compact: boolean) => void;
}) {
  return <ActionMenu label={compact ? tree ? "Daftar" : "Ringkas" : tree ? "Pohon" : "Daftar"} icon={compact ? <Rows3 /> : <List />} showLabel className="view-menu">
    <button type="button" className="button ghost" aria-pressed={!compact} onClick={() => onChange(false)}><List /> {tree ? "Pohon" : "Daftar"}</button>
    <button type="button" className="button ghost" aria-pressed={compact} onClick={() => onChange(true)}><Rows3 /> {tree ? "Daftar" : "Ringkas"}</button>
    {!!reports.length && <details>
      <summary className="button ghost"><ChartColumn /> Laporan <ChevronDown /></summary>
      <div>{reports.map((report) => <Link className="button ghost" key={report.path} href={report.path}>{report.title}</Link>)}</div>
    </details>}
  </ActionMenu>;
}
