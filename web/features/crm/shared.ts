"use client";

import { useEffect, useState } from "react";
import { api } from "@/lib/api";

export type Named = { id: string; name: string };

export type Lead = {
  id: string; branchId: string; branchName: string; name: string; companyName: string; phone: string; email: string;
  npwp: string; source: string; ownerId: string; ownerName: string; status: string; disqualifyReason: string;
  notes: string; partyId: string; partyName: string; version: number; createdAt: string;
};
export type Stage = { id: string; name: string; sortOrder: number; probability: string; kind: "open" | "won" | "lost"; active: boolean; version: number };
export type Opportunity = {
  id: string; branchId: string; branchName: string; title: string; leadId: string; partyId: string; subjectName: string;
  stageId: string; stageName: string; stageKind: string; value: string; probability: string; weightedValue: string;
  expectedCloseDate: string; ownerId: string; ownerName: string; lossReason: string; quotationId: string;
  quotationNumber: string; version: number;
};
export type Activity = {
  id: string; branchId: string; branchName: string; type: string; subject: string; notes: string; dueDate: string;
  remindDate: string; done: boolean; leadId: string; opportunityId: string; partyId: string; relatedName: string;
  ownerId: string; ownerName: string; version: number;
};

export const leadStatusLabels: Record<string, { label: string; tone?: "good" | "bad" | "warn" }> = {
  new: { label: "Baru" },
  contacted: { label: "Sudah dihubungi", tone: "warn" },
  qualified: { label: "Layak", tone: "good" },
  disqualified: { label: "Tidak lolos", tone: "bad" },
  converted: { label: "Jadi pelanggan", tone: "good" },
};

export const activityTypeLabels: Record<string, string> = {
  call: "Telepon", visit: "Kunjungan", task: "Tugas", message: "Pesan",
};

/** Tanggal hari ini menurut zona waktu pengguna, format YYYY-MM-DD. */
export function localToday() {
  const now = new Date();
  return `${now.getFullYear()}-${String(now.getMonth() + 1).padStart(2, "0")}-${String(now.getDate()).padStart(2, "0")}`;
}

export const options = (list: Named[]) => list.map((item) => ({ value: item.id, label: item.name }));

export const post = <T,>(url: string, body: unknown, method = "POST") =>
  api<{ data: T }>(url, { method, body: JSON.stringify(body) }).then((r) => r.data);

/** Memuat {data: T[]} dan memuat ulang saat url atau revision berubah. url null = jangan memuat. */
export function useList<T>(url: string | null, revision = 0) {
  const [rows, setRows] = useState<T[]>();
  const [problem, setProblem] = useState("");
  useEffect(() => {
    if (!url) return;
    let stale = false;
    api<{ data: T[] | null }>(url)
      .then((r) => { if (!stale) { setRows(r.data ?? []); setProblem(""); } })
      .catch((e: Error) => { if (!stale) { setRows([]); setProblem(e.message); } });
    return () => { stale = true; };
  }, [url, revision]);
  return { rows, problem };
}
