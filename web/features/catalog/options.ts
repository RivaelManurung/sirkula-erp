import { api } from "@/lib/api";

/** Ambil semua baris pilihan; API membatasi 200 per halaman. */
export async function loadAll<T>(path: string): Promise<T[]> {
  const out: T[] = [];
  const join = path.includes("?") ? "&" : "?";
  for (;;) {
    const res = await api<{ data?: T[] | null; total?: number }>(`${path}${join}limit=200&offset=${out.length}`);
    const page = res.data ?? [];
    out.push(...page);
    // Endpoint tanpa `total` mengembalikan semua baris sekaligus.
    if (!page.length || res.total === undefined || out.length >= res.total) return out;
  }
}

export type ItemOption = { id: string; sku: string; name: string; baseUomId: string; itemType?: string };

export const itemLabel = (item: { sku?: string; name: string }) => (item.sku ? `${item.sku} — ${item.name}` : item.name);

export const itemOptions = (items: ItemOption[]) => items.map((item) => ({ value: item.id, label: itemLabel(item) }));
