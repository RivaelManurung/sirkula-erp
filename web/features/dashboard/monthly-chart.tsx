import { BarChart } from "@/components/bar-chart";

export type Month = { month: string; sales?: string; purchases?: string };
const series = [{ key: "sales", label: "Penjualan" }, { key: "purchases", label: "Pembelian" }] as const;
const months = new Intl.DateTimeFormat("id-ID", { month: "short", year: "2-digit", timeZone: "UTC" });

export function MonthlyChart({ rows }: { rows: Month[] }) {
  const visible = series.filter(({ key }) => rows.some((row) => row[key] !== undefined));
  return <BarChart label="Penjualan dan pembelian per bulan dalam rupiah" series={visible.map(({ label }) => label)}
    rows={rows.map((row) => ({ key: row.month, label: months.format(new Date(`${row.month}-01T00:00:00Z`)), values: visible.map(({ key }) => row[key]) }))} />;
}
