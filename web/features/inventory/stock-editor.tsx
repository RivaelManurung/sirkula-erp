"use client";

import { useState } from "react";
import { Plus, Trash2 } from "lucide-react";
import { today } from "@/lib/business-date";
import { Select } from "@/components/select";
import { DateInput } from "@/components/date-input";
import { api, apiAll, type SessionUser } from "@/lib/api";
import { compareDecimal, formatDecimal, groupTyping, mulDecimal, parseIdrAmount, parseSignedIdrAmount, sumDecimals, formatQty } from "@/lib/decimal";
import { field, idPath } from "@/lib/screen-fields";
import type { Edit, Row } from "@/components/resource-list";
import { parseQtyInput, type Allocation } from "./stock-model";

type Kind = "opening" | "adjustment" | "value" | "transfer";
type Item = Row & { baseUomId: string; hasBatch: boolean; hasSerial: boolean; hasExpiry: boolean };
type Conversion = { uomId: string; conversionFactor: string };
type Line = {
  originalId?: string;
  itemId: string; warehouseId: string; uomId: string; amount: string; cost: string;
  bonus: boolean; reason: string; allocations: Allocation[];
};
const blank = (): Line => ({ itemId: "", warehouseId: "", uomId: "", amount: "", cost: "", bonus: false, reason: "", allocations: [] });
const string = (value: unknown) => String(value ?? "");
const titles = { opening: "saldo awal stok", adjustment: "penyesuaian jumlah stok", value: "penyesuaian nilai stok", transfer: "transfer stok" };

export async function stockEditor(kind: Kind, path: string, user: SessionUser, row?: Row): Promise<Edit> {
  const [doc, items, warehouses, uoms] = await Promise.all([
    row ? api<{ data: Row }>(idPath(path, row)).then(({ data }) => data) : undefined,
    apiAll<Item>("/items?itemType=stock&active=true"),
    apiAll<Row>("/warehouses?active=true"),
    apiAll<Row>("/uoms?active=true"),
  ]);
  const amountKey = kind === "adjustment" ? "qtyDelta" : kind === "value" ? "valueDelta" : "qty";
  const originalLines = (doc?.lines ?? []) as Row[];
  const loadConversions = async (itemId: string) => {
    const { data } = await api<{ data: { uoms?: Conversion[] } }>(`/items/${encodeURIComponent(itemId)}`);
    return data.uoms ?? [];
  };
  const conversions = Object.fromEntries(await Promise.all([...new Set(originalLines.map((line) => string(line.itemId)))].map(async (id) => [id, await loadConversions(id)])));
  const lines = originalLines.map((line): Line => ({
    originalId: line.id, itemId: string(line.itemId), warehouseId: string(line.warehouseId), uomId: string(line.uomId),
    amount: formatDecimal(string(line[amountKey])), cost: formatDecimal(string(line.unitCost)), bonus: line.isBonusSample === true,
    reason: string(line.lineReason), allocations: ((line.allocations ?? []) as Allocation[]).map((allocation) => ({
      ...allocation, baseQty: formatQty(string(allocation.baseQty)),
    })),
  }));
  const scopedWarehouses = warehouses.data.filter((warehouse) => warehouse.active !== false && warehouse.type !== "transit" && user.branches.some((branch) => branch.id === warehouse.branchId));
  return {
    title: `${doc ? "Ubah draf" : "Buat draf"} ${titles[kind]}`,
    path: doc ? idPath(path, doc) : path,
    page: !!doc,
    dialogSize: "wide",
    method: doc ? "PUT" : "POST", versioned: !!doc, extra: doc ? { version: doc.version } : undefined,
    fields: [
      field("postingDate", "Tanggal posting", { kind: "date", required: true, value: string(doc?.postingDate) || today() }),
      ...(kind === "adjustment" || kind === "value" ? [field("reason", "Alasan", { required: true, value: string(doc?.reason) })] : []),
      field("notes", "Catatan", { kind: "textarea", value: string(doc?.notes) }),
      field("entry", "Baris stok", { render: () => <StockEntry kind={kind} branches={user.branches} items={items.data}
        warehouses={scopedWarehouses} uoms={uoms.data} doc={doc} initial={lines} initialConversions={conversions} loadConversions={loadConversions} /> }),
    ],
    mapValues: (values) => {
      const entry = JSON.parse(string(values.entry)) as { branchId: string; sourceWarehouseId: string; destWarehouseId: string; lines: Line[]; conversions: Record<string, Conversion[]> };
      if (kind === "transfer" && (!entry.sourceWarehouseId || !entry.destWarehouseId || entry.sourceWarehouseId === entry.destWarehouseId)) {
        throw new Error("Pilih gudang asal dan tujuan yang berbeda.");
      }
      const payload = entry.lines.map((line, index) => {
        const label = `Baris ${index + 1}`;
        const item = items.data.find((candidate) => candidate.id === line.itemId);
        if (!item || item.active === false || (kind !== "transfer" && !line.warehouseId)) throw new Error(`${label}: pilih barang aktif dan gudang.`);
        const signed = line.amount.trim().startsWith("-");
        const magnitude = kind === "value" ? "" : parseQtyInput(line.amount.trim().replace(/^-/, ""), label);
        const amount = kind === "value" ? parseSignedIdrAmount(line.amount) : signed ? `-${magnitude}` : magnitude;
        if (amount === null || compareDecimal(amount, "0") === 0 || (signed && (kind === "opening" || kind === "transfer"))) {
          throw new Error(`${label}: isi ${kind === "value" ? "selisih nilai" : "jumlah"} yang valid.`);
        }
        if (kind === "value") return { itemId: line.itemId, warehouseId: line.warehouseId, valueDelta: amount };
        const factor = line.uomId === item.baseUomId ? "1" : entry.conversions[item.id]?.find((conversion) => conversion.uomId === line.uomId)?.conversionFactor;
        if (!factor) throw new Error(`${label}: pilih satuan yang berlaku untuk barang.`);
        if ((uoms.data.find((uom) => uom.id === line.uomId)?.isIntegerOnly && !/^\d+(\.0+)?$/.test(magnitude)) ||
            (uoms.data.find((uom) => uom.id === item.baseUomId)?.isIntegerOnly && !/^\d+(\.0+)?$/.test(mulDecimal(magnitude, factor, 6)))) {
          throw new Error(`${label}: satuan bulat tidak menerima jumlah pecahan.`);
        }
        if ((item.hasBatch || item.hasSerial) && !line.allocations.length) throw new Error(`${label}: tambahkan alokasi batch atau seri.`);
        const allocations = line.allocations.map((allocation) => {
          if (item.hasBatch && !allocation.batchNo?.trim() && !allocation.batchId) throw new Error(`${label}: isi nomor batch.`);
          if (item.hasSerial && !allocation.serialNo?.trim() && !allocation.serialId) throw new Error(`${label}: isi nomor seri.`);
          if (kind === "adjustment" && signed && allocation.expiryDate && allocation.expiryDate < String(values.postingDate)) {
            throw new Error(`${label}: pilih retur ke pemasok atau pemusnahan untuk mengeluarkan batch kedaluwarsa.`);
          }
          const baseQty = item.hasSerial ? "1" : parseQtyInput(allocation.baseQty || "", `${label}, jumlah batch`);
          if (compareDecimal(baseQty, "0") <= 0) throw new Error(`${label}: jumlah batch harus lebih dari nol.`);
          return {
            batchId: allocation.batchId || undefined, batchNo: allocation.batchNo?.trim() || undefined,
            serialId: allocation.serialId || undefined, serialNo: allocation.serialNo?.trim() || undefined,
            mfgDate: allocation.mfgDate || undefined, expiryDate: allocation.expiryDate || undefined, baseQty,
          };
        });
        if (allocations.length && compareDecimal(sumDecimals(allocations.map((allocation) => allocation.baseQty), 6), mulDecimal(magnitude, factor, 6)) !== 0) {
          throw new Error(`${label}: jumlah alokasi harus sama dengan jumlah dalam satuan dasar.`);
        }
        const original = originalLines.find((entry) => entry.id === line.originalId);
        const originalCost = string(original?.unitCost);
        const cost = line.cost && (line.cost === formatDecimal(originalCost) ? originalCost : parseIdrAmount(line.cost));
        if (cost === null || (kind === "opening" && !cost)) throw new Error(`${label}: isi biaya satuan yang valid.`);
        return {
          itemId: line.itemId, uomId: line.uomId, [amountKey]: amount,
          ...(kind !== "transfer" ? { warehouseId: line.warehouseId, ...(cost ? { unitCost: cost } : {}) } : {}),
          ...(kind === "adjustment" ? { isBonusSample: line.bonus, lineReason: line.reason || null } : {}),
          allocations,
        };
      });
      return {
        ...(kind === "transfer" ? { sourceWarehouseId: entry.sourceWarehouseId, destWarehouseId: entry.destWarehouseId } : { branchId: entry.branchId }),
        docDate: doc?.docDate ?? values.postingDate, postingDate: values.postingDate, reason: values.reason, notes: values.notes, lines: payload,
      };
    },
  };
}

function StockEntry({ kind, branches, items, warehouses, uoms, doc, initial, initialConversions, loadConversions }: {
  kind: Kind; branches: SessionUser["branches"]; items: Item[]; warehouses: Row[]; uoms: Row[]; doc?: Row; initial: Line[];
  initialConversions: Record<string, Conversion[]>; loadConversions: (id: string) => Promise<Conversion[]>;
}) {
  const [branchId, setBranchId] = useState(string(doc?.branchId) || branches[0]?.id || "");
  const [sourceWarehouseId, setSource] = useState(string(doc?.sourceWarehouseId));
  const [destWarehouseId, setDest] = useState(string(doc?.destWarehouseId));
  const [destinationBranchId, setDestinationBranch] = useState(string(doc?.toBranchId) || branchId);
  const [lines, setLines] = useState(() => (initial.length ? initial : [blank()]).map((line, index) => ({ ...line, key: index })));
  const [nextKey, setNextKey] = useState(lines.length);
  const [conversions, setConversions] = useState(initialConversions);
  const [error, setError] = useState("");
  const transfer = kind === "transfer";
  const patch = (key: number, update: Partial<Line>) => setLines((current) => current.map((line) => line.key === key ? { ...line, ...update } : line));
  const group = (event: React.ChangeEvent<HTMLInputElement>, update: (value: string) => void) => {
    groupTyping(event.currentTarget, event.nativeEvent);
    update(event.currentTarget.value);
  };
  const warehouseOptions = (branch: string) => warehouses.filter((warehouse) => warehouse.branchId === branch)
    .map((warehouse) => <option key={warehouse.id} value={warehouse.id}>{string(warehouse.name)}</option>);
  const branchOptions = branches.map((branch) => <option key={branch.id} value={branch.id}>{branch.name}</option>);
  return <>
    <input type="hidden" name="entry" value={JSON.stringify({ branchId, sourceWarehouseId, destWarehouseId, lines, conversions })} />
    <div className="form-fields">
      <label className="form-field"><span>{transfer ? "Cabang asal" : "Cabang"} *</span>
        <Select required value={branchId} onChange={(event) => {
          setBranchId(event.target.value);
          setSource("");
          setLines((current) => current.map((line) => ({ ...line, warehouseId: "", allocations: [] })));
        }}><option value="">Pilih cabang</option>{branchOptions}</Select>
      </label>
      {transfer && <>
        <label className="form-field"><span>Gudang asal *</span><Select required value={sourceWarehouseId} onChange={(event) => {
          setSource(event.target.value);
          setLines((current) => current.map((line) => ({ ...line, allocations: [] })));
        }}><option value="">Pilih gudang</option>{warehouseOptions(branchId)}</Select></label>
        <label className="form-field"><span>Cabang tujuan *</span><Select required value={destinationBranchId} onChange={(event) => {
          setDestinationBranch(event.target.value); setDest("");
        }}><option value="">Pilih cabang</option>{branchOptions}</Select></label>
        <label className="form-field"><span>Gudang tujuan *</span><Select required value={destWarehouseId} onChange={(event) => setDest(event.target.value)}>
          <option value="">Pilih gudang</option>{warehouseOptions(destinationBranchId)}
        </Select></label>
      </>}
    </div>
    {error && <p role="alert" className="form-message">{error}</p>}
    {lines.map((line, index) => {
      const item = items.find((candidate) => candidate.id === line.itemId);
      const unitIds = [item?.baseUomId, ...(conversions[line.itemId] ?? []).map((conversion) => conversion.uomId)];
      const allocationField = (at: number, update: Partial<Allocation>) => patch(line.key, {
        allocations: line.allocations.map((allocation, position) => position === at ? { ...allocation, ...update } : allocation),
      });
      return <fieldset key={line.key} className="form-fields row-card wide">
        <legend>Baris {index + 1}</legend>
        <label className="form-field"><span>Barang *</span><Select required value={line.itemId} onChange={(event) => {
          const itemId = event.target.value;
          patch(line.key, { itemId, uomId: items.find((candidate) => candidate.id === itemId)?.baseUomId ?? "", allocations: [] });
          if (kind !== "value" && itemId && !conversions[itemId]) void loadConversions(itemId)
            .then((data) => setConversions((current) => ({ ...current, [itemId]: data })))
            .catch(() => setError("Konversi satuan gagal dimuat. Pilih kembali barang untuk mencoba lagi."));
        }}><option value="">Pilih barang</option>{items.map((candidate) => <option key={candidate.id} value={candidate.id}>{string(candidate.sku)} — {string(candidate.name)}</option>)}</Select></label>
        {!transfer && <label className="form-field"><span>Gudang *</span><Select required value={line.warehouseId}
          onChange={(event) => patch(line.key, { warehouseId: event.target.value, allocations: [] })}>
          <option value="">Pilih gudang</option>{warehouseOptions(branchId)}
        </Select></label>}
        {kind !== "value" && <label className="form-field"><span>Satuan *</span><Select required value={line.uomId} onChange={(event) => patch(line.key, { uomId: event.target.value })}>
          <option value="">Pilih satuan</option>{uoms.filter((uom) => unitIds.includes(uom.id)).map((uom) => <option key={uom.id} value={uom.id}>{string(uom.name) || string(uom.code)}</option>)}
        </Select></label>}
        <label className="form-field"><span>{kind === "value" ? "Selisih nilai" : kind === "adjustment" ? "Perubahan jumlah" : "Jumlah"} *</span>
          <input required inputMode="decimal" value={line.amount} onChange={(event) => group(event, (amount) => patch(line.key, { amount }))} />
        </label>
        {(kind === "opening" || kind === "adjustment") && <label className="form-field"><span>Biaya satuan{kind === "opening" ? " *" : ""}</span>
          <input required={kind === "opening"} inputMode="decimal" value={line.cost} onChange={(event) => group(event, (cost) => patch(line.key, { cost }))} />
        </label>}
        {kind !== "value" && item && (item.hasBatch || item.hasSerial) && <div className="wide">
          {line.allocations.map((allocation, at) => <div key={at} className="inline-actions">
            {item.hasBatch && <input aria-label={`Nomor batch ${at + 1}`} placeholder="Nomor batch" value={allocation.batchNo ?? ""}
              onChange={(event) => allocationField(at, { batchNo: event.target.value, batchId: undefined })} />}
            {item.hasBatch && !transfer && <>
              <DateInput aria-label="Tanggal produksi batch" value={allocation.mfgDate ?? ""} onChange={(event) => allocationField(at, { mfgDate: event.target.value })} />
              {item.hasExpiry && <DateInput aria-label="Kedaluwarsa batch" value={allocation.expiryDate ?? ""} onChange={(event) => allocationField(at, { expiryDate: event.target.value })} />}
            </>}
            {item.hasSerial ? <input aria-label={`Nomor seri ${at + 1}`} placeholder="Nomor seri" value={allocation.serialNo ?? ""}
              onChange={(event) => allocationField(at, { serialNo: event.target.value, serialId: undefined })}
              onPaste={(event) => {
                const serials = event.clipboardData.getData("text").split(/\r?\n/).map((serial) => serial.trim()).filter(Boolean);
                if (serials.length < 2) return;
                event.preventDefault();
                patch(line.key, { allocations: [...line.allocations.slice(0, at), ...serials.map((serialNo) => ({ ...allocation, serialId: undefined, serialNo })), ...line.allocations.slice(at + 1)] });
              }} /> : <input inputMode="decimal" aria-label={`Jumlah dasar batch ${at + 1}`} placeholder="Jumlah dasar" value={allocation.baseQty ?? ""}
              onChange={(event) => group(event, (baseQty) => allocationField(at, { baseQty }))} />}
            <button type="button" className="button icon-button" aria-label={`Hapus alokasi ${at + 1}`} onClick={() => patch(line.key, { allocations: line.allocations.filter((_, position) => position !== at) })}><Trash2 /></button>
          </div>)}
          <button className="button" type="button" onClick={() => patch(line.key, { allocations: [...line.allocations, {}] })}>Tambah alokasi</button>
        </div>}
        <button type="button" className="button" disabled={lines.length === 1} onClick={() => setLines((current) => current.filter((entry) => entry.key !== line.key))}><Trash2 /> Hapus baris</button>
      </fieldset>;
    })}
    <button type="button" className="button" onClick={() => { setLines((current) => [...current, { ...blank(), key: nextKey }]); setNextKey(nextKey + 1); }}><Plus /> Tambah baris</button>
  </>;
}
