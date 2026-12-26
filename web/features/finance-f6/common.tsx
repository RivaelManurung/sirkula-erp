"use client";

import { useCallback, useEffect, useState } from "react";
import type { Field } from "@/components/document-form";
import { api, apiAll } from "@/lib/api";
import { monthOptions } from "@/components/month-input";

export type Row = { id: string } & Record<string, unknown>;

export const text = (value: unknown) => (value === null || value === undefined || value === "" ? "—" : String(value));

/** Daftar dari API beserta pesan gagal dan fungsi muat ulang. */
export function useList(path: string) {
  const [rows, setRows] = useState<Row[]>();
  const [problem, setProblem] = useState("");
  const [revision, setRevision] = useState(0);
  useEffect(() => {
    let live = true;
    apiAll<Row>(path)
      .then((r) => { if (live) { setRows(r.data ?? []); setProblem(""); } })
      .catch((e: Error) => { if (live) { setRows([]); setProblem(e.message); } });
    return () => { live = false; };
  }, [path, revision]);
  const reload = useCallback(() => setRevision((x) => x + 1), []);
  return { rows, problem, setProblem, reload };
}

/** Data pilihan; kosong bila pengguna tidak berhak membacanya. */
export function useOptions(path: string) {
  const [rows, setRows] = useState<Row[]>([]);
  useEffect(() => {
    apiAll<Row>(path).then((r) => setRows(r.data ?? [])).catch(() => setRows([]));
  }, [path]);
  return rows;
}

export const named = (rows: Row[]) => rows.map((r) => ({ value: r.id, label: String(r.name ?? r.code ?? "") }));

export const accountOptions = (rows: Row[], keep: (r: Row) => boolean = () => true) =>
  rows.filter((r) => r.isGroup !== true && keep(r)).map((r) => ({ value: r.id, label: `${String(r.code)} · ${String(r.name)}` }));

export const post = (path: string, body: unknown, method = "POST") => api(path, { method, body: JSON.stringify(body) });

/** Kurs: "16.250,5" atau "16250.5" menjadi "16250.5". */
export const rateInput = (value: unknown) => {
  const raw = String(value ?? "").trim();
  return raw.includes(",") ? raw.replaceAll(".", "").replace(",", ".") : raw;
};

export const periodField: Field = { name: "period", label: "Periode", kind: "select", required: true, options: monthOptions() };
