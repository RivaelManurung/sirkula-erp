/** CSV memakai koma sebagai pemisah. Nilai berisi koma, kutip, atau baris baru boleh dikutip. */
export function readForecastCsv(input: string): string[][] {
  const rows: string[][] = [];
  let row: string[] = [];
  let cell = "";
  let quoted = false;
  let closed = false;
  const text = input.replace(/^\uFEFF/, "");
  for (let index = 0; index < text.length; index++) {
    const char = text[index];
    if (quoted) {
      if (char === '"' && text[index + 1] === '"') {
        cell += '"';
        index++;
      } else if (char === '"') {
        quoted = false;
        closed = true;
      } else {
        cell += char;
      }
      continue;
    }
    if (char === "," || char === "\n" || char === "\r") {
      row.push(cell.trim());
      cell = "";
      closed = false;
      if (char !== ",") {
        if (char === "\r" && text[index + 1] === "\n") index++;
        if (row.some(Boolean)) rows.push(row);
        row = [];
      }
      continue;
    }
    if (closed || (char === '"' && cell !== "")) throw new Error("Periksa penempatan tanda kutip pada CSV.");
    if (char === '"') quoted = true;
    else cell += char;
  }
  if (quoted) throw new Error("Ada tanda kutip CSV yang belum ditutup.");
  row.push(cell.trim());
  if (row.some(Boolean)) rows.push(row);
  return rows;
}

export function forecastImportRows(input: string, items: Map<string, string>) {
  const [header, ...rows] = readForecastCsv(input);
  if (!header || header.length < 3 || header.length > 4 || header.slice(0, 3).join(",").toLowerCase() !== "sku,periode,kuantitas" ||
    (header.length === 4 && header[3].toLowerCase() !== "catatan")) {
    throw new Error("Gunakan kolom CSV sku,periode,kuantitas,catatan. Kolom catatan boleh dihilangkan.");
  }
  if (!rows.length) throw new Error("Isi setidaknya satu baris prakiraan.");
  const seen = new Set<string>();
  return rows.map((row, index) => {
    const line = `Baris data ${index + 1}`;
    const [sku, period, forecastQty, notes = ""] = row;
    if (row.length !== header.length) throw new Error(`${line} memiliki jumlah kolom yang berbeda dari judul CSV.`);
    const itemId = items.get(sku);
    if (!itemId) throw new Error(`${line}. SKU ${sku || "kosong"} tidak ditemukan.`);
    if (!/^\d{4}-(0[1-9]|1[0-2])$/.test(period) || period.startsWith("0000")) {
      throw new Error(`${line}. Gunakan periode YYYY-MM.`);
    }
    if (!/^\d{1,14}(?:\.\d{1,6})?$/.test(forecastQty)) {
      throw new Error(`${line}. Gunakan titik sebagai desimal dengan maksimal enam angka desimal.`);
    }
    const key = `${itemId}|${period}`;
    if (seen.has(key)) throw new Error(`${line}. SKU dan periode sudah muncul di CSV ini.`);
    seen.add(key);
    return { itemId, period, forecastQty, notes };
  });
}
