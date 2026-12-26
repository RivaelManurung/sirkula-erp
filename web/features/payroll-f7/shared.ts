import { formatDecimal } from "@/lib/decimal";

export const money = (value: string) => (value ? formatDecimal(value) : "—");
export const monthNames = ["Januari", "Februari", "Maret", "April", "Mei", "Juni", "Juli", "Agustus", "September", "Oktober", "November", "Desember"];
export const showPeriod = (p: string) => `${monthNames[Number(p.slice(5, 7)) - 1] ?? ""} ${p.slice(0, 4)}`;
export const runTypeLabels: Record<string, string> = { regular: "Gaji bulanan", thr: "THR", final: "Penyelesaian akhir" };
export const enc = encodeURIComponent;
