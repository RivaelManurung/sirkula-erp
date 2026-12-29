"use client";

import { useState } from "react";
import { Plus, Trash2 } from "lucide-react";
import { showDate } from "@/lib/business-date";
import { useSession } from "@/components/session";
import { apiAll, has } from "@/lib/api";
import { formatDecimal, formatQty } from "@/lib/decimal";
import { useAll, type AnyRow } from "@/lib/use-all";
import { Select } from "@/components/select";
import { DateInput } from "@/components/date-input";
import { countLine, initialReceipt, receiveKey, remainingBaseQty, type CountLine, type TransferLine } from "./stock-model";

const text = (row: AnyRow | undefined, key: string) => row && row[key] != null ? String(row[key]) : "";
const itemLabel = (item: AnyRow | undefined) => item ? `${text(item, "sku")} — ${text(item, "name")}` : "Barang tidak dikenal";
const byId = (rows: AnyRow[] | undefined) => new Map((rows ?? []).map((row) => [row.id, row]));

const lineColumns: [string, string, boolean?][] = [
  ["batchNo", "No. batch"], ["expiryDate", "Kedaluwarsa"], ["serialNo", "No. seri"],
  ["qty", "Jumlah", true], ["qtyDelta", "Perubahan jumlah", true], ["baseQty", "Jumlah dasar", true],
  ["receivedBaseQty", "Diterima", true], ["resolvedBaseQty", "Diselesaikan", true],
  ["systemBaseQty", "Jumlah sistem", true], ["countedBaseQty", "Jumlah fisik", true], ["diffBaseQty", "Selisih", true],
  ["unitCost", "Biaya satuan", true], ["totalValue", "Nilai", true], ["valueDelta", "Selisih nilai", true],
];

/** Baris dokumen stok pada rincian, dengan nama barang, gudang, dan satuan. */
export function StockDocLines({ lines, hideCountBaseline, stockCount }: { lines: unknown; hideCountBaseline?: boolean; stockCount?: boolean }) {
  const canCost = has(useSession(), "costing:view");
  const items = byId(useAll("/items"));
  const uoms = byId(useAll("/uoms"));
  const warehouses = byId(useAll("/warehouses"));
  if (!Array.isArray(lines) || !lines.length) return <>—</>;
  const rows = lines as AnyRow[];
  const columns = lineColumns.filter(([key]) => {
    if (!canCost && ["unitCost", "totalValue", "valueDelta"].includes(key)) return false;
    if (hideCountBaseline && ["systemBaseQty", "diffBaseQty"].includes(key)) return false;
    if (stockCount && ["systemBaseQty", "countedBaseQty", "diffBaseQty"].includes(key)) return true;
    return rows.some((row) => text(row, key));
  });
  const hasWarehouse = rows.some((row) => row.warehouseId);
  return <div className="table-region"><table aria-label="Baris dokumen">
    <thead><tr><th>Barang</th>{hasWarehouse && <th>Gudang</th>}<th>Satuan</th>
      {columns.map(([key, label, numeric]) => <th key={key} className={numeric ? "numeric" : undefined}>{label}</th>)}</tr></thead>
    <tbody>{rows.map((row) => <tr key={row.id}>
      <td>{itemLabel(items.get(text(row, "itemId")))}</td>
      {hasWarehouse && <td>{text(warehouses.get(text(row, "warehouseId")), "name") || "—"}</td>}
      <td>{text(uoms.get(text(row, "uomId")), "name") || "—"}</td>
      {columns.map(([key, , numeric]) => <td key={key} className={numeric ? "numeric" : undefined}>
        {text(row, key) ? numeric ? formatDecimal(text(row, key)) : key === "expiryDate" ? showDate(text(row, key)) : text(row, key) : "—"}
      </td>)}
    </tr>)}</tbody>
  </table></div>;
}

/** Isian penerimaan transfer. Nilainya dikirim lewat input tersembunyi `name`. */
export function ReceiveLines({ name, lines, items }: { name: string; lines: TransferLine[]; items: AnyRow[] }) {
  const [values, setValues] = useState(() => initialReceipt(lines));
  const itemById = byId(items);
  const open = lines.filter((line) => Object.keys(values).some((key) => key === line.id || key.startsWith(`${line.id}:`)));
  const input = (key: string, label: string) => <input inputMode="decimal" aria-label={label} value={values[key] ?? ""}
    onChange={(event) => setValues((current) => ({ ...current, [key]: event.target.value }))} />;
  return <>
    <input type="hidden" name={name} value={JSON.stringify(values)} />
    <div className="table-region"><table aria-label="Baris penerimaan">
      <thead><tr><th>Barang</th><th>Batch / seri</th><th className="numeric">Dikirim</th><th className="numeric">Sisa</th><th className="numeric">Diterima (satuan dasar)</th></tr></thead>
      <tbody>{open.flatMap((line) => {
        const label = itemLabel(itemById.get(line.itemId));
        const rows = line.allocations?.length ? line.allocations : [undefined];
        return rows.map((allocation, index) => {
          const key = receiveKey(line, allocation ? index : undefined);
          return <tr key={key}>
            <td>{label}</td>
            <td>{allocation ? [allocation.batchNo, allocation.serialNo].filter(Boolean).join(" · ") || "Batch" : "—"}</td>
            <td className="numeric">{formatQty(allocation?.baseQty ?? line.baseQty)}</td>
            <td className="numeric">{formatQty(remainingBaseQty(line))}</td>
            <td className="numeric">{input(key, `Jumlah diterima ${label}`)}</td>
          </tr>;
        });
      })}</tbody>
    </table></div>
  </>;
}

const newBatch = "__baru__";

/** Isian baris stok opname. Nilainya dikirim sebagai JSON `{ warehouseId, lines }`. */
export function CountEntry({ name, warehouses, items, fixedWarehouseId, initial }: {
  name: string; warehouses: AnyRow[]; items: AnyRow[]; fixedWarehouseId?: string; initial?: CountLine[];
}) {
  const [warehouseId, setWarehouseId] = useState(fixedWarehouseId ?? "");
  const [lines, setLines] = useState<CountLine[]>(() => initial ?? [countLine({}, "0")]);
  const [next, setNext] = useState(initial?.length ?? 1);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const batches = useAll(warehouseId ? `/inventory/batches?warehouseId=${encodeURIComponent(warehouseId)}` : null);
  const itemById = byId(items);
  const patch = (key: string, values: Partial<CountLine>) =>
    setLines((current) => current.map((line) => line.key === key ? { ...line, ...values } : line));

  async function fill() {
    setBusy(true);
    setError("");
    try {
      const where = `warehouseId=${encodeURIComponent(warehouseId)}`;
      const [balances, lots, serials] = await Promise.all([
        apiAll<AnyRow>(`/inventory/balances?${where}`),
        apiAll<AnyRow>(`/inventory/batches?${where}`),
        apiAll<AnyRow>(`/inventory/serials?${where}&status=di_gudang`),
      ]);
      let index = next;
      const add = (source: Record<string, string>) => countLine(source, String(index++));
      const filled = balances.data.flatMap((balance) => {
        const itemId = text(balance, "itemId");
        const item = itemById.get(itemId);
        const uomId = text(item, "baseUomId");
        if (item?.hasSerial) return serials.data.filter((row) => row.itemId === itemId)
          .map((row) => add({ itemId, uomId, serialNo: text(row, "serialNo"), batchId: text(row, "batchId") }));
        if (item?.hasBatch) return lots.data.filter((row) => row.itemId === itemId).map((row) => add({
          itemId, uomId, batchId: row.id, batchNo: text(row, "batchNo"), expiryDate: text(row, "expiryDate"),
        }));
        return [add({ itemId, uomId })];
      });
      const same = (a: CountLine, b: CountLine) => a.itemId === b.itemId && a.batchId === b.batchId && a.serialNo === b.serialNo;
      setLines((current) => {
        const kept = current.filter((line) => line.itemId);
        return [...kept, ...filled.filter((line) => !kept.some((other) => same(other, line)))];
      });
      setNext(index);
    } catch (failure) {
      setError((failure as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return <div>
    <input type="hidden" name={name} value={JSON.stringify({ warehouseId, lines })} />
    {!fixedWarehouseId && <label className="form-field">
      <span>Gudang *</span>
      <Select required value={warehouseId} onChange={(event) => { setWarehouseId(event.target.value); setLines([countLine({}, String(next))]); setNext(next + 1); }}>
        <option value="">Pilih gudang</option>
        {warehouses.map((row) => <option key={row.id} value={row.id}>{text(row, "name")}</option>)}
      </Select>
    </label>}
    {error && <p className="form-message" role="alert">{error}</p>}
    <p className="muted">Jumlah fisik dalam satuan dasar. Kosongkan bila belum dihitung; isi 0 bila barang tidak ada.</p>
    <div className="table-region"><table aria-label="Baris hitung">
      <thead><tr><th>Barang</th><th>Batch / seri</th><th className="numeric">Jumlah fisik</th><th className="numeric">Biaya satuan (bila lebih)</th><th /></tr></thead>
      <tbody>{lines.map((line, index) => {
        const item = itemById.get(line.itemId);
        const lots = (batches ?? []).filter((row) => row.itemId === line.itemId);
        const isNew = !line.batchId;
        return <tr key={line.key}>
          <td><Select aria-label={`Barang baris ${index + 1}`} value={line.itemId}
            onChange={(event) => patch(line.key, { ...countLine({ itemId: event.target.value, uomId: text(itemById.get(event.target.value), "baseUomId") }, line.key) })}>
            <option value="">Pilih barang</option>
            {items.map((row) => <option key={row.id} value={row.id}>{itemLabel(row)}</option>)}
          </Select></td>
          <td>
            {item?.hasBatch ? <Select aria-label={`Batch baris ${index + 1}`} value={line.batchId || newBatch}
              onChange={(event) => {
                const lot = lots.find((row) => row.id === event.target.value);
                patch(line.key, lot ? { batchId: lot.id, batchNo: text(lot, "batchNo"), expiryDate: text(lot, "expiryDate") } : { batchId: "", batchNo: "", expiryDate: "" });
              }}>
              <option value={newBatch}>Batch baru</option>
              {line.batchId && !lots.some((row) => row.id === line.batchId) && <option value={line.batchId}>{line.batchNo || "Batch tercatat"}</option>}
              {lots.map((row) => <option key={row.id} value={row.id}>{text(row, "batchNo")}{row.expiryDate ? ` · ED ${text(row, "expiryDate")}` : ""}</option>)}
            </Select> : null}
            {!!item?.hasBatch && isNew && <>
              <input aria-label={`Nomor batch baru baris ${index + 1}`} placeholder="Nomor batch" value={line.batchNo} onChange={(event) => patch(line.key, { batchNo: event.target.value })} />
              {!!item.hasExpiry && <DateInput aria-label={`Kedaluwarsa baris ${index + 1}`} value={line.expiryDate} onChange={(event) => patch(line.key, { expiryDate: event.target.value })} />}
            </>}
            {!!item?.hasSerial && <input aria-label={`Nomor seri baris ${index + 1}`} placeholder="Nomor seri" value={line.serialNo} onChange={(event) => patch(line.key, { serialNo: event.target.value })} />}
            {!item?.hasBatch && !item?.hasSerial && "—"}
          </td>
          <td className="numeric"><input inputMode="decimal" aria-label={`Jumlah fisik baris ${index + 1}`} value={line.countedText} onChange={(event) => patch(line.key, { countedText: event.target.value })} /></td>
          <td className="numeric"><input inputMode="decimal" aria-label={`Biaya satuan baris ${index + 1}`} value={line.costText} onChange={(event) => patch(line.key, { costText: event.target.value })} /></td>
          <td><button type="button" className="button icon-button" aria-label={`Hapus baris ${index + 1}`} onClick={() => setLines((current) => current.filter((other) => other.key !== line.key))}><Trash2 /></button></td>
        </tr>;
      })}</tbody>
    </table></div>
    <div className="inline-actions">
      <button type="button" className="button" onClick={() => { setLines((current) => [...current, countLine({}, String(next))]); setNext(next + 1); }}><Plus /> Tambah baris</button>
      <button type="button" className="button" disabled={!warehouseId || busy} onClick={() => void fill()}>Isi dari saldo gudang</button>
    </div>
  </div>;
}
