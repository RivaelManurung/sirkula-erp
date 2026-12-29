"use client";

import { useEffect, useState } from "react";
import Link from "next/link";
import type { Field } from "@/components/document-form";
import { str, type Action, type Edit, type Row } from "@/components/resource-list";
import { Select } from "@/components/select";
import { useSession } from "@/components/session";
import { showDate } from "@/lib/business-date";
import { has } from "@/lib/api";
import { compareDecimal, formatDecimal, subDecimal, sumDecimals, formatQty } from "@/lib/decimal";
import { choices, dateColumn, field, pairs, q, reason, withValues } from "@/lib/screen-fields";
import {
  amountField, arrayTable, byBranch, childrenOf, decimal, docLabel, entries, get, itemLabel, list, mfg, money, notes,
  pathWith, pick, picks, postingDate, ProductionList, qty, repeating, rowPath, status, statusLabels, warehouseOptions,
} from "./shared";

const orders = mfg + "/work-orders";
const jobs = mfg + "/job-cards";
const workStates = ["draft", "released", "in_progress", "partial", "completed", "closed", "cancelled"] as const;
const running = (row: Row) => ["released", "in_progress", "partial", "completed"].includes(str(row, "status"));
const orderStateFilter = { key: "status", label: "Status", options: choices(Object.fromEntries(workStates.map((state) => [state, statusLabels[state]]))) };
const modes = { manual: "Manual", backflush: "Otomatis saat hasil diposting (backflush)" };

export function batchFields(name: string, title: string, items?: Row[], receives = false, maximum?: number): Field {
  return repeating(name, title, [
    ...(items ? [{ name: "itemId", label: "Bahan", options: picks(items.map((item) => ({ ...item, id: str(item, "itemId") })), itemLabel), required: true }] : []),
    { name: "batchNo", label: "Nomor batch" },
    ...(receives ? [
      { name: "mfgDate", label: "Tanggal produksi", kind: "date" as const },
      { name: "expiryDate", label: "Kedaluwarsa", kind: "date" as const },
    ] : []),
    { name: "baseQty", label: "Kuantitas dalam satuan dasar", kind: "decimal", required: true },
  ], { maximum });
}

export function allocations(raw: unknown) {
  return entries(raw).map(({ itemId, batchNo, baseQty, mfgDate, expiryDate }) => {
    if (!batchNo?.trim()) throw new Error("Isi nomor batch pada setiap alokasi.");
    return {
      itemId, batchNo: batchNo.trim(), baseQty: decimal(baseQty, "Kuantitas alokasi"),
      ...(mfgDate ? { mfgDate } : {}), ...(expiryDate ? { expiryDate } : {}),
    };
  });
}

export function allocationsByItem(raw: unknown) {
  const grouped = new Map<string, Array<Omit<ReturnType<typeof allocations>[number], "itemId">>>();
  for (const { itemId, ...allocation } of allocations(raw)) {
    const rows = grouped.get(itemId) ?? [];
    rows.push(allocation);
    grouped.set(itemId, rows);
  }
  return grouped;
}

export function cancel(title: string, path: string, description: string, dated = false, version?: unknown): Edit {
  return { title, path, description, label: "Batalkan", idempotent: true, fields: [
    ...(dated ? [postingDate()] : []), reason(true),
  ], extra: version === undefined ? undefined : { version } };
}

const jobColumns = [
  { key: "docNo", label: "Nomor kartu", render: (row: Row) => docLabel(row) },
  ...pairs({ workOrderNo: "Perintah kerja", operationName: "Operasi", workCenterCode: "Pusat kerja" }),
  qty("hours", "Jam"), qty("completedQty", "Selesai"), qty("scrapQty", "Scrap"), qty("pendingQty", "Tertunda"), status,
];

function JobSource() {
  const { branches } = useSession();
  const [branchId, setBranchId] = useState(branches.length === 1 ? branches[0].id : "");
  const [workOrderId, setWorkOrderId] = useState("");
  const [operationId, setOperationId] = useState("");
  const [ordersResult, setOrdersResult] = useState<{ key: string; rows?: Row[]; error?: string }>();
  const [orderResult, setOrderResult] = useState<{ key: string; row?: Row; error?: string }>();
  useEffect(() => {
    if (!branchId) return;
    let current = true;
    list(pathWith(orders, { branchId })).then((rows) => {
      if (current) setOrdersResult({ key: branchId, rows: rows.filter(running) });
    }).catch((error: Error) => { if (current) setOrdersResult({ key: branchId, error: error.message }); });
    return () => { current = false; };
  }, [branchId]);
  useEffect(() => {
    if (!workOrderId) return;
    let current = true;
    get(rowPath(orders, workOrderId)).then((row) => {
      if (current) setOrderResult({ key: workOrderId, row });
    }).catch((error: Error) => { if (current) setOrderResult({ key: workOrderId, error: error.message }); });
    return () => { current = false; };
  }, [workOrderId]);
  const available = ordersResult?.key === branchId ? ordersResult : undefined;
  const selected = orderResult?.key === workOrderId ? orderResult : undefined;
  const operations = selected?.row ? childrenOf(selected.row, "operations") : [];
  const operation = operations.find((row) => row.id === operationId);

  return <div className="form-field">
    <label className="form-field"><span>Cabang *</span>
      <Select value={branchId} aria-label="Cabang" required onChange={(event) => {
        setBranchId(event.target.value); setWorkOrderId(""); setOperationId("");
      }}>
        <option value="">Pilih cabang</option>
        {picks(branches).map(({ value, label }) => <option key={value} value={value}>{label}</option>)}
      </Select>
    </label>
    <label className="form-field"><span>Perintah kerja *</span>
      <Select value={workOrderId} aria-label="Perintah kerja" required onChange={(event) => {
        setWorkOrderId(event.target.value); setOperationId("");
      }}>
        <option value="">{branchId && !available ? "Memuat perintah kerja…" : "Pilih perintah kerja"}</option>
        {picks(available?.rows ?? [], docLabel).map(({ value, label }) => <option key={value} value={value}>{label}</option>)}
      </Select>
    </label>
    <label className="form-field"><span>Operasi *</span>
      <Select value={operationId} aria-label="Operasi" required onChange={(event) => setOperationId(event.target.value)}>
        <option value="">{workOrderId && !selected ? "Memuat operasi…" : "Pilih operasi"}</option>
        {picks(operations, operationLabel).map(({ value, label }) => <option key={value} value={value}>{label}</option>)}
      </Select>
    </label>
    {selected?.row && !operations.length && <span className="muted">Perintah kerja ini belum memiliki operasi.</span>}
    {(available?.error || selected?.error) && <span className="form-message" role="alert">{available?.error || selected?.error}</span>}
    <input type="hidden" name="source" value={operation ? JSON.stringify({
      workOrderId, operationId, plannedQty: selected?.row?.plannedQty,
      completedQty: operation.completedQty, scrapQty: operation.scrapQty, pendingQty: operation.pendingQty,
    }) : ""} />
  </div>;
}

const operationLabel = (row: Row) => [str(row, "sequence"), str(row, "operationName"), str(row, "workCenterCode")].filter(Boolean).join(" · ");

function jobEdit(order?: Row): Edit {
  const operations = order ? childrenOf(order, "operations") : [];
  return {
    title: "Catat kartu kerja", path: jobs, label: "Posting kartu kerja", idempotent: true,
    description: "Jam operasi menambah biaya upah dan overhead ke barang dalam proses.",
    fields: [
      order ? pick("operationId", "Operasi", picks(operations, operationLabel)) : field("source", "Sumber", { render: () => <JobSource /> }),
      field("employeeName", "Nama petugas"), postingDate(), amountField("hours", "Jam aktual"),
      amountField("completedQty", "Kuantitas selesai", "0"), amountField("scrapQty", "Kuantitas scrap", "0"),
      amountField("pendingQty", "Kuantitas tertunda", "0"), notes,
    ],
    mapValues: ({ source, operationId, hours, completedQty, scrapQty, pendingQty, ...values }) => {
      const chosen = order ? operations.find((row) => row.id === operationId) : JSON.parse(String(source || "null"));
      if (!chosen) throw new Error("Pilih perintah kerja dan operasi.");
      const quantities = {
        completedQty: decimal(completedQty, "Kuantitas selesai"), scrapQty: decimal(scrapQty, "Kuantitas scrap"),
        pendingQty: decimal(pendingQty, "Kuantitas tertunda"),
      };
      const total = sumDecimals([
        ...Object.values(quantities), str(chosen, "completedQty"), str(chosen, "scrapQty"), str(chosen, "pendingQty"),
      ], 6);
      const planned = order ? str(order, "plannedQty") : str(chosen, "plannedQty");
      if (planned && compareDecimal(total, planned) > 0) {
        throw new Error("Jumlah selesai, scrap, dan tertunda yang tercatat melebihi kuantitas operasi.");
      }
      return {
        ...values, ...quantities, hours: decimal(hours, "Jam aktual"),
        workOrderId: order?.id ?? chosen.workOrderId, operationId: order ? operationId : chosen.operationId,
      };
    },
  };
}

export function JobCardsScreen() {
  const user = useSession();
  const canCost = has(user, "costing:view");
  return <ProductionList path="/production/job-cards" config={{
    endpoint: jobs, item: "kartu kerja", columns: jobColumns,
    filters: [{ key: "status", label: "Status", options: choices({ open: "Terbuka", in_progress: "Berjalan", completed: "Selesai", cancelled: "Dibatalkan" }) }],
    details: [...jobColumns, ...pairs({ employeeName: "Petugas", branchName: "Cabang", notes: "Catatan" }),
      dateColumn("postingDate", "Tanggal posting"), qty("operationQty", "Kuantitas operasi"),
      ...(canCost ? [money("laborCost", "Biaya upah"), money("overheadCost", "Biaya overhead")] : [])],
    detailEndpoint: (row) => rowPath(jobs, row.id),
    create: has(user, "production:post") ? () => jobEdit() : undefined,
    actions: (row) => has(user, "production:cancel") && row.status !== "cancelled"
      ? [{ label: "Batalkan kartu", edit: () => cancel("Batalkan kartu kerja", rowPath(jobs, row.id) + "/cancel",
        "Biaya upah dan overhead dari kartu ini dibalik dari barang dalam proses.", false, row.version) }] : [],
  }} />;
}

function issue(order: Row): Edit {
  const materials = childrenOf(order, "materials");
  return {
    title: "Pakai bahan", path: rowPath(orders, order.id) + "/issues", idempotent: true, label: "Posting pemakaian",
    description: "Stok bahan berkurang dan nilainya masuk ke barang dalam proses.",
    extra: { warehouseId: order.sourceWarehouseId, version: order.version },
    fields: [
      postingDate(), notes,
      repeating("lines", "Bahan terpakai", [
        { name: "itemId", label: "Bahan", options: picks(materials.map((row) => ({ ...row, id: str(row, "itemId") })), itemLabel), required: true },
        { name: "qty", label: "Kuantitas", kind: "decimal", required: true },
      ], { minimum: 1, initial: materials.flatMap((material) => {
        const remaining = subDecimal(str(material, "requiredQty") || "0", str(material, "issuedQty") || "0", 6);
        return compareDecimal(remaining, "0") > 0 ? [{ itemId: str(material, "itemId"), qty: formatQty(remaining) }] : [];
      }) }),
      batchFields("allocations", "Alokasi bahan", materials),
    ],
    mapValues: ({ lines, allocations: rawAllocations, ...values }) => {
      const selected = entries(lines);
      const grouped = allocationsByItem(rawAllocations);
      if (new Set(selected.map((line) => line.itemId)).size !== selected.length || [...grouped.keys()].some((id) => !selected.some((line) => line.itemId === id))) {
        throw new Error("Catat setiap bahan satu kali dan pastikan setiap alokasi memiliki baris pemakaian.");
      }
      return { ...values, lines: selected.map((line) => ({
        itemId: line.itemId, uomId: materials.find((row) => row.itemId === line.itemId)?.uomId,
        qty: decimal(line.qty, "Kuantitas bahan"), allocations: grouped.get(line.itemId) ?? [],
      })) };
    },
  };
}

function output(order: Row): Edit {
  const backflush = order.consumptionMode === "backflush";
  return {
    title: "Catat hasil produksi", path: rowPath(orders, order.id) + "/outputs", idempotent: true, label: "Posting hasil",
    description: backflush ? "Stok hasil bertambah dan bahan dikonsumsi otomatis sesuai BOM. Alokasikan batch untuk bahan yang dilacak."
      : "Stok hasil bertambah dan biaya standarnya dikurangi dari barang dalam proses.",
    extra: { warehouseId: order.targetWarehouseId, uomId: order.uomId, version: order.version },
    fields: [
      postingDate(), amountField("qty", "Kuantitas hasil"), field("requireQc", "Tahan untuk inspeksi mutu", { kind: "check" }), notes,
      batchFields("allocations", "Alokasi hasil", undefined, true, 1),
      ...(backflush ? [batchFields("backflushAllocations", "Alokasi bahan backflush", childrenOf(order, "materials"))] : []),
    ],
    mapValues: (values) => ({
      ...values, qty: decimal(values.qty, "Kuantitas hasil"), allocations: allocations(values.allocations),
      ...(backflush ? { backflushAllocations: Array.from(allocationsByItem(values.backflushAllocations),
        ([itemId, allocations]) => ({ itemId, allocations })) } : {}),
    }),
  };
}

function transactionLabel(row: Row) {
  const date = showDate(str(row, "postingDate"));
  const amount = str(row, "qty");
  const batch = str(row, "batchNo");
  return [str(row, "docNo"), date, amount && formatDecimal(amount), batch].filter(Boolean).join(" · ");
}

function transactionAction(order: Row, resource: "issues" | "outputs", label: string): Action[] {
  const rows = childrenOf(order, resource).filter((row) => row.status === "posted" && row.isBackflush !== true);
  return rows.map((row, index) => ({
    label: `Batalkan ${label} ${str(row, "docNo") || index + 1}`,
    edit: () => cancel(`Batalkan ${label}`, rowPath(rowPath(orders, order.id) + `/${resource}`, row.id) + "/cancel",
      [transactionLabel(row), resource === "issues" ? "Stok bahan dikembalikan dan jurnal dibalik."
        : "Stok hasil dikurangi dan jurnal terkait dibalik, termasuk pemakaian backflush bila ada."].filter(Boolean).join(". "), true, order.version),
  }));
}

export function WorkOrdersScreen() {
  const user = useSession();
  const canCost = has(user, "costing:view");
  const canCreate = has(user, "production:create");
  const canPost = has(user, "production:post");
  const canCancel = has(user, "production:cancel");
  const columns = [
    { key: "docNo", label: "Nomor perintah", render: (row: Row) => str(row, "docNo") || "Belum bernomor" },
    ...pairs({ itemSku: "SKU", itemName: "Barang jadi", bomVersion: "Versi BOM" }),
    qty("plannedQty", "Rencana"), qty("producedQty", "Hasil"), status,
  ];

  function edit(row: Row): Edit {
    return {
      title: "Ubah perintah kerja", path: rowPath(orders, row.id), method: "PUT", versioned: true,
      extra: { version: row.version },
      fields: [
        pick("consumptionMode", "Pemakaian bahan", choices(modes), str(row, "consumptionMode")),
        amountField("plannedQty", "Kuantitas rencana", str(row, "plannedQty")),
        ...withValues([notes], row),
      ],
      mapValues: (values) => ({ ...values, plannedQty: decimal(values.plannedQty, "Kuantitas rencana") }),
    };
  }

  async function create(): Promise<Edit> {
    const [boms, warehouses] = await Promise.all([
      list(mfg + "/boms?status=active"), warehouseOptions(),
    ]);
    const locations = picks(warehouses);
    return {
      title: "Tambah perintah kerja", path: orders,
      fields: [
        pick("branchId", "Cabang", picks(user.branches), user.branches.length === 1 ? user.branches[0].id : ""),
        pick("bomId", "BOM aktif", picks(boms,
          (bom) => [str(bom, "code"), str(bom, "itemSku"), `Versi ${str(bom, "bomVersion")}`].filter(Boolean).join(" · "))),
        pick("sourceWarehouseId", "Gudang bahan", locations),
        pick("targetWarehouseId", "Gudang hasil", locations),
        pick("consumptionMode", "Pemakaian bahan", choices(modes), "manual"),
        amountField("plannedQty", "Kuantitas rencana"),
        postingDate(), field("plannedStartDate", "Rencana mulai", { kind: "date" }),
        field("plannedEndDate", "Rencana selesai", { kind: "date" }), notes,
      ],
      mapValues: (values) => {
        const branch = String(values.branchId);
        if (!byBranch(boms, branch).some((bom) => bom.id === values.bomId)) throw new Error("Pilih BOM dari cabang yang sama.");
        if (![values.sourceWarehouseId, values.targetWarehouseId].every((id) => byBranch(warehouses, branch).some((warehouse) => warehouse.id === id))) {
          throw new Error("Pilih gudang dari cabang yang sama.");
        }
        if (values.plannedStartDate && values.plannedEndDate && String(values.plannedEndDate) < String(values.plannedStartDate)) {
          throw new Error("Rencana selesai harus sama dengan atau setelah rencana mulai.");
        }
        return { ...values, plannedStartDate: values.plannedStartDate || null, plannedEndDate: values.plannedEndDate || null, plannedQty: decimal(values.plannedQty, "Kuantitas rencana") };
      },
    };
  }

  function actions(row: Row): Action[] {
    const path = rowPath(orders, row.id);
    const mutable = running(row);
    const version = { version: row.version };
    return [
      ...(row.status === "draft" && canCreate ? [{ label: "Ubah", edit: () => edit(row) }] : []),
      ...(row.status === "draft" && canPost ? [{ label: "Rilis", edit: () => ({
        title: "Rilis perintah kerja", path: path + "/release", fields: [postingDate()], label: "Rilis", idempotent: true,
        description: "Rilis menetapkan versi BOM, kebutuhan bahan, operasi, dan biaya standar untuk perintah kerja ini.", extra: version,
      }) }] : []),
      ...(mutable && canPost && row.consumptionMode === "manual" ? [{ label: "Pakai bahan", edit: () => issue(row) }] : []),
      ...(mutable && canPost && row.status !== "completed" ? [{ label: "Catat hasil", edit: () => output(row) }] : []),
      ...(mutable && canPost && childrenOf(row, "operations").length ? [{ label: "Catat kartu kerja", edit: () => jobEdit(row) }] : []),
      ...(mutable && canPost ? [{ label: "Tutup", edit: () => ({
        title: "Tutup perintah kerja", path: path + "/close", fields: [postingDate(), reason(true)], label: "Tutup perintah kerja",
        description: "Sisa saldo barang dalam proses dipindah ke akun selisih produksi.", idempotent: true, extra: version,
      }) }] : []),
      ...(mutable && canCancel ? [...transactionAction(row, "issues", "pemakaian"), ...transactionAction(row, "outputs", "hasil")] : []),
      ...((row.status === "draft" || mutable) && canCancel ? [{ label: "Batalkan perintah", edit: () => cancel("Batalkan perintah kerja",
        path + "/cancel", "Batalkan pemakaian bahan dan hasil produksi yang masih aktif sebelum membatalkan perintah kerja.", false, row.version) }] : []),
    ];
  }

  const costColumns = [
    money("stdMaterialCost", "Bahan standar"), money("stdLaborCost", "Upah standar"), money("stdOverheadCost", "Overhead standar"),
    money("stdTotalCost", "Total standar"), money("stdUnitCost", "Standar per satuan"), money("actualMaterialCost", "Bahan aktual"),
    money("actualLaborCost", "Upah aktual"), money("actualOverheadCost", "Overhead aktual"), money("actualTotalCost", "Total aktual"),
    money("finishedGoodsCost", "Nilai hasil"), money("wipBalance", "Saldo WIP"), money("varianceCost", "Selisih produksi"),
  ];
  return <ProductionList path="/production/work-orders" config={{
    endpoint: orders, item: "perintah kerja", titleOf: (row) => str(row, "docNo") || "Draf perintah kerja", columns, filters: [q("Cari nomor atau barang"), orderStateFilter],
    details: [...columns, ...pairs({ branchName: "Cabang", fromWarehouseCode: "Gudang bahan", notes: "Catatan" }),
      { key: "consumptionMode", label: "Pemakaian bahan", render: (row) => modes[row.consumptionMode as keyof typeof modes] ?? "—" },
      dateColumn("postingDate", "Tanggal posting"), dateColumn("plannedStartDate", "Rencana mulai"), dateColumn("plannedEndDate", "Rencana selesai"),
      ...(canCost ? costColumns : []),
      arrayTable("Kebutuhan bahan", "materials", [...pairs({ itemSku: "SKU", itemName: "Bahan" }),
        qty("bomQty", "Kuantitas BOM"), qty("scrapPercent", "Scrap (%)"), qty("requiredQty", "Kebutuhan"), qty("issuedQty", "Terpakai")]),
      arrayTable("Operasi", "operations", [...pairs({ sequence: "Urutan", operationName: "Operasi", workCenterCode: "Pusat kerja" }),
        qty("stdHours", "Jam standar"), qty("actualHours", "Jam aktual"), qty("completedQty", "Selesai"), qty("scrapQty", "Scrap"), qty("pendingQty", "Tertunda")]),
      arrayTable("Pemakaian bahan", "issues", [...pairs({ docNo: "Nomor" }), dateColumn("postingDate", "Tanggal"), status,
        { key: "lines", label: "Bahan dan batch", render: (row) => childrenOf(row, "lines").map((line) =>
          [str(line, "itemSku"), str(line, "batchNo"), formatQty(str(line, "qty"))].filter(Boolean).join(" · ")).join(", ") || "—" },
        ...pairs({ notes: "Catatan" })]),
      arrayTable("Hasil produksi", "outputs", [...pairs({ docNo: "Nomor" }), dateColumn("postingDate", "Tanggal"), qty("qty", "Hasil"), status,
        ...pairs({ batchNo: "Batch" })]),
      arrayTable("Kartu kerja", "jobCards", jobColumns),
      { key: "related", label: "Terkait", render: () => <Link className="cell-action" href="/production/quality-inspections">Inspeksi mutu</Link> },
    ],
    detailEndpoint: (row) => rowPath(orders, row.id), create: canCreate ? create : undefined, actions,
  }} />;
}
