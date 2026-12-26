// Bentuk body retur POS. Tanpa impor agar dapat diuji langsung oleh node --test.

export type ReturnLine = { itemId: string; uomId: string; label: string; sold: string };

/** Gabungkan baris struk per barang; API meretur per barang. */
export function returnableLines(lines: Record<string, unknown>[]): ReturnLine[] {
  const seen = new Map<string, ReturnLine>();
  for (const line of lines) {
    const itemId = String(line.itemId ?? "");
    seen.set(itemId, {
      itemId,
      uomId: String(line.uomId ?? ""),
      label: [line.sku, line.itemName].filter(Boolean).join(" — ") || "Barang",
      sold: String(line.qty ?? "0"),
    });
  }
  return [...seen.values()];
}

export function returnBody(values: Record<string, unknown>, lines: ReturnLine[], sessionId: string) {
  return {
    sessionId,
    notes: String(values.reason ?? ""),
    lines: lines.flatMap((line) => {
      const qty = String(values[`qty_${line.itemId}`] ?? "").trim();
      return qty && !/^0(\.0+)?$/.test(qty) ? [{ itemId: line.itemId, uomId: line.uomId, qty }] : [];
    }),
  };
}
