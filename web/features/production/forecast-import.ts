import { readCsv } from "../../lib/csv.ts";
import { parseIdrQty } from "../../lib/decimal.ts";

export function forecastImportRows(input: string, items: Map<string, string>) {
  const [header, ...rows] = readCsv(input);
  if (!header || header.length < 3 || header.length > 4 || header.slice(0, 3).join(",").toLowerCase() !== "sku,periode,kuantitas" ||
    (header.length === 4 && header[3].toLowerCase() !== "catatan")) {
    throw new Error("Gunakan kolom CSV sku,periode,kuantitas,catatan. Kolom catatan boleh dihilangkan.");
  }
  if (!rows.length) throw new Error("Isi setidaknya satu baris prakiraan.");
  const seen = new Set<string>();
  return rows.map((row, index) => {
    const line = `Baris data ${index + 1}`;
    const [sku, period, rawQty, notes = ""] = row;
    if (row.length !== header.length) throw new Error(`${line} memiliki jumlah kolom yang berbeda dari judul CSV.`);
    const itemId = items.get(sku);
    if (!itemId) throw new Error(`${line}. SKU ${sku || "kosong"} tidak ditemukan.`);
    if (!/^\d{4}-(0[1-9]|1[0-2])$/.test(period) || period.startsWith("0000")) {
      throw new Error(`${line}. Gunakan periode YYYY-MM.`);
    }
    const forecastQty = parseIdrQty(rawQty, 6) ?? (/^\d{1,14}\.\d{1,6}$/.test(rawQty) ? rawQty : null);
    if (!forecastQty || !/^\d{1,14}(?:\.\d{1,6})?$/.test(forecastQty)) {
      throw new Error(`${line}. Gunakan angka dengan maksimal enam desimal, misalnya 1.000 atau "1,5".`);
    }
    const key = `${itemId}|${period}`;
    if (seen.has(key)) throw new Error(`${line}. SKU dan periode sudah muncul di CSV ini.`);
    seen.add(key);
    return { itemId, period, forecastQty, notes };
  });
}
