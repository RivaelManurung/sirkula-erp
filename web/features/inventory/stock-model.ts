// Bentuk data dan payload transfer serta opname stok, mengikuti api/internal/inventory/documents.go.
import { addDecimal, compareDecimal, formatDecimal, hasFractionalQuantity, isZeroDecimal, parseIdrQty, subDecimal, sumDecimals } from "../../lib/decimal.ts";

export type Allocation = {
  batchId?: string; serialId?: string; batchNo?: string; serialNo?: string;
  mfgDate?: string; expiryDate?: string; baseQty?: string;
};
export type TransferLine = {
  id: string; itemId: string; uomId: string; baseQty: string;
  receivedBaseQty: string; resolvedBaseQty: string; allocations?: Allocation[] | null;
};
export type CountLine = {
  key: string; itemId: string; uomId: string; batchId: string; batchNo: string; expiryDate: string;
  serialNo: string; countedAt: string; countedBaseQty: string; unitCost: string;
  /** Teks di kotak isian; nilai asli dipertahankan selama tidak diubah. */
  countedText: string; costText: string;
};

export function remainingBaseQty(line: TransferLine) {
  return subDecimal(subDecimal(line.baseQty, line.receivedBaseQty, 6), line.resolvedBaseQty, 6);
}

export function parseQtyInput(text: string, label: string, integerOnly = false) {
  const value = parseIdrQty(text, 6);
  if (value === null) throw new Error(`${label}: isi angka tidak negatif, gunakan koma untuk desimal.`);
  if (integerOnly && hasFractionalQuantity(value)) throw new Error(`${label}: satuan dasar hanya menerima kuantitas bulat.`);
  return value;
}

/** Kunci isian penerimaan: per alokasi bila baris berbatch/berseri, selain itu per baris. */
export const receiveKey = (line: TransferLine, index?: number) => index === undefined ? line.id : `${line.id}:${index}`;

export function initialReceipt(lines: TransferLine[]) {
  const values: Record<string, string> = {};
  for (const line of lines) {
    const remaining = remainingBaseQty(line);
    if (compareDecimal(remaining, "0") <= 0) continue;
    const allocations = line.allocations ?? [];
    // Setelah penerimaan sebagian, API tidak mencatat batch mana yang sudah masuk: isi ulang manual.
    const untouched = isZeroDecimal(line.receivedBaseQty) && isZeroDecimal(line.resolvedBaseQty);
    if (!allocations.length) values[receiveKey(line)] = formatDecimal(remaining);
    else allocations.forEach((allocation, index) => {
      values[receiveKey(line, index)] = untouched ? formatDecimal(allocation.baseQty ?? "0") : "";
    });
  }
  return values;
}

export function receivePayload(lines: TransferLine[], values: Record<string, string>, integerItems?: ReadonlySet<string>) {
  const result = [];
  for (const line of lines) {
    const remaining = remainingBaseQty(line);
    if (compareDecimal(remaining, "0") <= 0) continue;
    const entered = (key: string) => (values[key] ?? "").trim()
      ? parseQtyInput(values[key], "Jumlah diterima", integerItems?.has(line.itemId)) : "0";
    const allocations = (line.allocations ?? [])
      .map((allocation, index) => ({ ...allocation, baseQty: entered(receiveKey(line, index)) }))
      .filter((allocation) => !isZeroDecimal(allocation.baseQty));
    const qty = line.allocations?.length
      ? sumDecimals(allocations.map((allocation) => allocation.baseQty), 6)
      : entered(receiveKey(line));
    if (isZeroDecimal(qty)) continue;
    if (compareDecimal(addDecimal(qty, "0", 6), remaining) > 0) {
      throw new Error(`Jumlah diterima melebihi sisa dalam perjalanan (${formatDecimal(remaining)}).`);
    }
    result.push({ lineId: line.id, receivedBaseQty: qty, ...(allocations.length ? { allocations } : {}) });
  }
  if (!result.length) throw new Error("Isi jumlah diterima minimal pada satu baris.");
  return result;
}

export function countLine(source: Partial<Record<keyof CountLine, string | null>>, key: string): CountLine {
  const text = (name: keyof CountLine) => source[name] ?? "";
  return {
    key, itemId: text("itemId"), uomId: text("uomId"), batchId: text("batchId"), batchNo: text("batchNo"),
    expiryDate: text("expiryDate"), serialNo: text("serialNo"), countedAt: text("countedAt"),
    countedBaseQty: text("countedBaseQty"), unitCost: text("unitCost"),
    countedText: source.countedBaseQty ? formatDecimal(source.countedBaseQty) : "",
    costText: source.unitCost && !isZeroDecimal(source.unitCost) ? formatDecimal(source.unitCost) : "",
  };
}

/** Qty fisik kosong tetap dikirim tanpa nilai: artinya belum dihitung, bukan nol (AC-48). */
export function countPayload(lines: CountLine[], now: string) {
  const filled = lines.filter((line) => line.itemId);
  if (!filled.length) throw new Error("Minimal 1 baris barang wajib diisi.");
  return filled.map((line) => {
    const unchanged = line.countedBaseQty && line.countedText === formatDecimal(line.countedBaseQty);
    const counted = unchanged ? line.countedBaseQty
      : line.countedText.trim() ? parseQtyInput(line.countedText, "Jumlah fisik") : "";
    const cost = line.unitCost && line.costText === formatDecimal(line.unitCost) ? line.unitCost
      : line.costText.trim() ? parseQtyInput(line.costText, "Biaya satuan") : "";
    const countedAt = !counted ? "" : unchanged && line.countedAt ? line.countedAt : now;
    return Object.fromEntries(Object.entries({
      itemId: line.itemId, uomId: line.uomId, batchId: line.batchId, batchNo: line.batchNo,
      expiryDate: line.expiryDate, serialNo: line.serialNo, countedAt, countedBaseQty: counted, unitCost: cost,
    }).filter(([, value]) => value));
  });
}
