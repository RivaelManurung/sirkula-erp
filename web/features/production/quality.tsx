"use client";

import { useEffect, useState } from "react";
import { str, type Action, type Edit, type Row } from "@/components/resource-list";
import { Select } from "@/components/select";
import { useSession } from "@/components/session";
import { has } from "@/lib/api";
import { formatDecimal, sumDecimals } from "@/lib/decimal";
import { choices, dateColumn, field, pairs, reason } from "@/lib/screen-fields";
import {
  arrayTable, childrenOf, docLabel, entries, get, itemLabel, list, mfg, notes, pathWith, pick, picks,
  postingDate, ProductionList, qty, repeating, rowPath, status, today,
} from "./shared";

const endpoint = mfg + "/quality-inspections";
const sourceTypes = { production_output: "Hasil produksi", goods_receipt: "Penerimaan barang" };
const sourceColumn = {
  key: "sourceType", label: "Sumber",
  render: (row: Row) => sourceTypes[row.sourceType as keyof typeof sourceTypes] ?? "—",
};

type SourceLine = {
  label: string;
  branchId: string;
  sourceType: string;
  sourceId: string;
  sourceDocNo: string;
  itemId: string;
  batchId?: string;
  warehouseId: string;
  targetWarehouseId: string;
  qty: string;
};

async function inspectionSources(doc: Row, sourceType: string): Promise<SourceLine[]> {
  const branchId = str(doc, "branchId");
  const sourceDocNo = docLabel(doc);
  if (sourceType === "production_output") {
    return childrenOf(doc, "outputs").filter((row) => row.status === "posted" && !row.requireQc).map((row) => ({
      label: [str(row, "docNo"), itemLabel(doc), str(row, "batchNo"), formatDecimal(str(row, "qty"))].filter(Boolean).join(" · "),
      branchId, sourceType, sourceDocNo, sourceId: row.id, itemId: str(row, "itemId"),
      batchId: str(row, "batchId") || undefined, warehouseId: str(row, "warehouseId"),
      targetWarehouseId: str(row, "warehouseId"), qty: str(row, "qty"),
    }));
  }
  const pendingLines = childrenOf(doc, "lines").filter((line) => line.inspectionStatus === "menunggu");
  const candidates = await Promise.all(pendingLines.map(async (line) => {
    const itemId = str(line, "itemId");
    const warehouseId = str(line, "stockWarehouseId") || str(doc, "inspectionWarehouseId") || str(doc, "warehouseId");
    const base = {
      branchId, sourceType, sourceDocNo, sourceId: doc.id, itemId, warehouseId,
      targetWarehouseId: str(doc, "warehouseId"),
    };
    const allocations = childrenOf(line, "allocations");
    const batches = allocations.filter((allocation) => allocation.batchId || allocation.batchNo);
    // Penerimaan lama dapat menyimpan nomor batch tanpa referensi batch.
    const stored = batches.some((batch) => !batch.batchId)
      ? await list(pathWith("/inventory/batches", { branchId, itemId, warehouseId }))
      : [];
    if (batches.length) {
      const matched = new Map<string, SourceLine>();
      for (const batch of batches) {
        const batchNo = str(batch, "batchNo");
        const batchId = str(batch, "batchId") || stored.find((row) => row.batchNo === batchNo)?.id;
        if (!batchId) throw new Error(`Batch ${batchNo} tidak ditemukan di gudang pemeriksaan.`);
        const qty = sumDecimals([matched.get(batchId)?.qty ?? "0", str(batch, "baseQty")], 6);
        matched.set(batchId, {
          ...base, batchId, qty,
          label: [itemLabel(line), batchNo, formatDecimal(qty)].filter(Boolean).join(" · "),
        });
      }
      return [...matched.values()];
    }
    return [{
      ...base, qty: str(line, "baseQty"),
      label: [itemLabel(line), formatDecimal(str(line, "baseQty"))].filter(Boolean).join(" · "),
    }];
  }));
  return candidates.flat();
}

function Source({ types }: { types: Record<string, string> }) {
  const [sourceType, setSourceType] = useState(Object.keys(types)[0]);
  const [documentId, setDocumentId] = useState("");
  const [selection, setSelection] = useState("");
  const [documents, setDocuments] = useState<{ key: string; rows?: Row[]; error?: string }>();
  const [sources, setSources] = useState<{ key: string; lines?: SourceLine[]; error?: string }>();
  const sourceEndpoint = sourceType === "goods_receipt" ? "/goods-receipts" : mfg + "/work-orders";
  const docKey = documentId ? rowPath(sourceEndpoint, documentId) : "";

  useEffect(() => {
    let current = true;
    list(pathWith(sourceEndpoint, { status: sourceType === "goods_receipt" ? "posted" : "" })).then((rows) => {
      if (current) setDocuments({ key: sourceEndpoint, rows: rows.filter((row) => row.status !== "cancelled" && (str(row, "docNo") || str(row, "number"))) });
    }).catch((error: Error) => { if (current) setDocuments({ key: sourceEndpoint, error: error.message }); });
    return () => { current = false; };
  }, [sourceEndpoint, sourceType]);

  useEffect(() => {
    if (!docKey) return;
    let current = true;
    get(docKey).then(async (doc) => {
      const candidates = await inspectionSources(doc, sourceType);
      if (!candidates.length) return candidates;
      const inspections = await list(pathWith(endpoint, { branchId: str(doc, "branchId"), sourceType }));
      return candidates.filter((line) => !inspections.some((inspection) =>
        inspection.sourceId === line.sourceId && inspection.itemId === line.itemId &&
        (str(inspection, "batchId") || undefined) === line.batchId));
    }).then((lines) => {
      if (current) setSources({ key: docKey, lines });
    }).catch((error: Error) => { if (current) setSources({ key: docKey, error: error.message }); });
    return () => { current = false; };
  }, [docKey, sourceType]);

  const options = documents?.key === sourceEndpoint ? documents : undefined;
  const selected = sources?.key === docKey ? sources : undefined;
  const lines = selected?.lines ?? [];
  const source = selection ? lines[parseInt(selection, 10)] : undefined;

  return <div className="form-field">
    <label className="form-field"><span>Jenis sumber *</span><Select value={sourceType} aria-label="Jenis sumber"
      required onChange={(event) => { setSourceType(event.target.value); setDocumentId(""); setSelection(""); }}>
      {Object.entries(types).map(([value, label]) => <option key={value} value={value}>{label}</option>)}
    </Select></label>
    <label className="form-field"><span>Dokumen sumber *</span><Select value={documentId} aria-label="Dokumen sumber"
      required onChange={(event) => { setDocumentId(event.target.value); setSelection(""); }}>
      <option value="">{options ? "Pilih dokumen sumber" : "Memuat dokumen…"}</option>
      {picks(options?.rows ?? [], (row) => [docLabel(row), str(row, "vendorName") || str(row, "itemSku")].filter(Boolean).join(" · "))
        .map(({ value, label }) => <option key={value} value={value}>{label}</option>)}
    </Select></label>
    <label className="form-field"><span>Barang atau batch *</span><Select value={selection} aria-label="Barang atau batch" required
      onChange={(event) => setSelection(event.target.value)}>
      <option value="">{docKey && !selected ? "Memuat barang…" : "Pilih barang atau batch"}</option>
      {lines.map((line, index) => <option key={index} value={String(index)}>{line.label}</option>)}
    </Select></label>
    {selected?.lines?.length === 0 && <span className="muted">Dokumen ini tidak memiliki barang untuk diinspeksi.</span>}
    {(options?.error || selected?.error) && <span className="form-message" role="alert">{options?.error || selected?.error}</span>}
    <input type="hidden" name="source" value={source ? JSON.stringify(source) : ""} />
  </div>;
}

function parameters(row?: Row) {
  return repeating("parameters", "Parameter uji", [
    { name: "name", label: "Parameter", required: true }, { name: "expected", label: "Standar" },
    { name: "actual", label: "Hasil pengamatan" },
    { name: "passed", label: "Status parameter", options: choices({ true: "Lulus", false: "Gagal" }), required: true },
  ], { defaults: { passed: "true" }, initial: row ? childrenOf(row, "parameters").map((parameter) => ({
    name: str(parameter, "name"), expected: str(parameter, "expected"), actual: str(parameter, "actual"),
    passed: String(parameter.passed === true),
  })) : [] });
}

function parameterValues(raw: unknown) {
  return entries(raw).map(({ name, expected, actual, passed }) => ({
    name: name.trim(), expected: expected?.trim() ?? "", actual: actual?.trim() ?? "", passed: passed === "true",
  }));
}

export function QualityScreen() {
  const user = useSession();
  const inventoryPost = has(user, ["goods_receipts:post", "inventory:post"]);
  const canDecide = inventoryPost || has(user, "production:post");
  const types: Record<string, string> = {};
  if (has(user, "production:view") && (has(user, "production:create") || inventoryPost)) types.production_output = sourceTypes.production_output;
  // Barang masuk wajib inspeksi diputuskan lewat tombol Inspeksi di penerimaan barang.

  const columns = [{ key: "docNo", label: "Nomor inspeksi", render: (row: Row) => docLabel(row) },
    sourceColumn, ...pairs({ sourceDocNo: "Dokumen sumber", itemSku: "SKU", itemName: "Barang", batchNo: "Batch" }),
    qty("qty", "Kuantitas"), status];

  function create(): Edit {
    return {
      title: "Tambah inspeksi mutu", path: endpoint,
      fields: [
        field("source", "Sumber", { render: () => <Source types={types} /> }),
        field("inspectionDate", "Tanggal inspeksi", { kind: "date", required: true, value: today() }),
        field("inspectorName", "Nama pemeriksa"), notes, parameters(),
      ],
      mapValues: ({ source, parameters, ...values }) => {
        if (!source) throw new Error("Pilih barang atau batch dari dokumen sumber.");
        const { label: _label, ...selected } = JSON.parse(String(source)) as SourceLine;
        return { ...values, ...selected, parameters: parameterValues(parameters) };
      },
    };
  }

  const actions = (row: Row): Action[] => [
    ...(canDecide && row.status === "draft" ? [{ label: "Catat keputusan", edit: () => ({
      title: "Catat keputusan inspeksi", path: rowPath(endpoint, row.id) + "/decide", idempotent: true,
      label: "Posting keputusan", extra: { version: row.version },
      description: "Barang lulus tersedia untuk dipakai. Barang gagal ditahan dari penggunaan. Penerimaan yang lulus dipindahkan dari gudang karantina bila diperlukan.",
      fields: [pick("decision", "Keputusan", choices({ passed: "Lulus", failed: "Gagal" })), postingDate(),
        field("inspectorName", "Nama pemeriksa", { value: str(row, "inspectorName") }), reason(true), parameters(row)],
      mapValues: (values: Record<string, unknown>) => ({ ...values, parameters: parameterValues(values.parameters) }),
    }) }] : []),
    ...(inventoryPost && row.status === "failed" && row.sourceType === "goods_receipt" ? [{ label: "Retur ke pemasok", edit: () => ({
      title: "Retur barang gagal inspeksi", path: rowPath(endpoint, row.id) + "/return", idempotent: true,
      label: "Posting retur", description: "Stok yang ditolak dikeluarkan dari gudang karantina.",
      extra: { version: row.version }, fields: [postingDate(), reason(true)],
    }) }] : []),
  ];

  return <ProductionList path="/production/quality-inspections" config={{
    endpoint, item: "inspeksi mutu", columns, filters: [
      { key: "sourceType", label: "Sumber", options: choices(sourceTypes) },
      { key: "status", label: "Status", options: choices({ draft: "Draft", passed: "Lulus", failed: "Gagal", returned: "Diretur" }) },
    ],
    details: [...columns, ...pairs({ branchName: "Cabang", warehouseCode: "Gudang pemeriksaan", inspectorName: "Pemeriksa", decisionReason: "Alasan keputusan", notes: "Catatan" }),
      dateColumn("inspectionDate", "Tanggal inspeksi"),
      arrayTable("Parameter uji", "parameters", [...pairs({ name: "Parameter", expected: "Standar", actual: "Hasil" }),
        { key: "passed", label: "Status", render: (row) => row.passed ? "Lulus" : "Gagal" }])],
    detailEndpoint: (row) => rowPath(endpoint, row.id), create: Object.keys(types).length ? create : undefined, actions,
  }} />;
}
