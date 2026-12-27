"use client";

import type { Edit, Row } from "@/components/resource-list";
import { str } from "@/components/resource-list";
import { useSession } from "@/components/session";
import { has } from "@/lib/api";
import { formatDecimal } from "@/lib/decimal";
import { activeStatus, choices, field, pairs, q, withValues } from "@/lib/screen-fields";
import {
  amountField, arrayTable, byBranch, childrenOf, decimal, entries, itemOptions, list, mfg, money, notes,
  pathWith, pick, picks, ProductionList, qty, repeating, rowPath, status, statusLabels,
} from "./shared";

const activeFilter = { key: "active", label: "Status", options: choices({ true: "Aktif" }) };
const bomStatuses = choices({ draft: statusLabels.draft, active: statusLabels.active, inactive: statusLabels.inactive });

export function WorkCentersScreen() {
  const user = useSession();
  const canEdit = has(user, "production:create");
  const canCost = has(user, "costing:view");
  const endpoint = mfg + "/work-centers";
  const columns = [
    ...pairs({ code: "Kode", name: "Nama", branchName: "Cabang" }), activeStatus,
    ...(canCost ? [money("laborRatePerHour", "Upah per jam"), money("overheadRatePerHour", "Overhead per jam")] : []),
  ];

  function edit(row?: Row): Edit {
    // Users who create centers need to supply both rates. Existing rates are read only with cost access.
    const includeRates = !row || canCost;
    return {
      title: row ? "Ubah pusat kerja" : "Tambah pusat kerja",
      path: row ? rowPath(endpoint, row.id) : endpoint,
      method: row ? "PUT" : "POST",
      versioned: !!row, extra: row ? { version: row.version } : undefined,
      fields: [
        ...(!row ? [pick("branchId", "Cabang", picks(user.branches), user.branches.length === 1 ? user.branches[0].id : "")] : []),
        ...(!row ? [field("code", "Kode", { required: true })] : []),
        ...withValues([field("name", "Nama", { required: true }),
          field("description", "Deskripsi", { kind: "textarea" }), field("active", "Aktif", { kind: "check", value: true })], row),
        ...(includeRates ? [
          amountField("laborRatePerHour", "Upah per jam", row ? str(row, "laborRatePerHour") : "0"),
          amountField("overheadRatePerHour", "Overhead per jam", row ? str(row, "overheadRatePerHour") : "0"),
        ] : []),
      ],
      mapValues: (values) => includeRates ? {
        ...values, laborRatePerHour: decimal(values.laborRatePerHour, "Upah per jam", 2),
        overheadRatePerHour: decimal(values.overheadRatePerHour, "Overhead per jam", 2),
      } : values,
    };
  }

  return <ProductionList path="/production/work-centers" config={{
    endpoint, item: "pusat kerja", columns, details: [...columns, ...pairs({ description: "Deskripsi" })],
    filters: [q(), activeFilter], detailEndpoint: (row) => rowPath(endpoint, row.id),
    create: canEdit ? () => edit() : undefined,
    actions: (row) => canEdit ? [{ label: "Ubah", edit: () => edit(row) }] : [],
  }} />;
}

const operationColumns = (canCost: boolean) => [
  ...pairs({ sequence: "Urutan", operationName: "Operasi", workCenterCode: "Pusat kerja" }), qty("stdHours", "Jam standar"),
  ...(canCost ? [money("laborRatePerHour", "Upah per jam"), money("overheadRatePerHour", "Overhead per jam")] : []),
];

export function RoutingsScreen() {
  const user = useSession();
  const canEdit = has(user, "production:create");
  const canCost = has(user, "costing:view");
  const endpoint = mfg + "/routings";
  const columns = [...pairs({ code: "Kode", name: "Nama", branchName: "Cabang" }), activeStatus];

  async function edit(row?: Row): Promise<Edit> {
    const centers = await list(pathWith(mfg + "/work-centers", { branchId: row ? str(row, "branchId") : "" }));
    const operations = row ? childrenOf(row, "operations") : [];
    const available = centers.filter((center) => center.active || operations.some((operation) => operation.workCenterId === center.id));
    return {
      title: row ? "Ubah urutan operasi" : "Tambah urutan operasi",
      path: row ? rowPath(endpoint, row.id) : endpoint,
      method: row ? "PUT" : "POST", versioned: !!row, extra: row ? { version: row.version } : undefined,
      fields: [
        ...(!row ? [pick("branchId", "Cabang", picks(user.branches), user.branches.length === 1 ? user.branches[0].id : "")] : []),
        ...withValues([field("code", "Kode", { required: true }), field("name", "Nama", { required: true }),
          field("active", "Aktif", { kind: "check", value: true })], row),
        repeating("operations", "Operasi", [
          { name: "sequence", label: "Urutan", required: true },
          { name: "workCenterId", label: "Pusat kerja", options: picks(available), required: true },
          { name: "operationName", label: "Nama operasi", required: true },
          { name: "stdHours", label: "Jam standar", kind: "decimal", required: true },
        ], { minimum: 1, defaults: (rows) => ({
          sequence: String(rows.reduce((max, entry) => /^[1-9]\d{0,8}$/.test(entry.sequence ?? "") ? Math.max(max, parseInt(entry.sequence, 10)) : max, 0) + 1),
        }), initial: operations.map((operation) => ({
          sequence: str(operation, "sequence"), workCenterId: str(operation, "workCenterId"),
          operationName: str(operation, "operationName"), stdHours: formatDecimal(str(operation, "stdHours")),
        })) }),
      ],
      mapValues: (values) => {
        const branchId = row?.branchId ?? values.branchId;
        const operations = entries(values.operations).map((operation) => {
          const sequence = operation.sequence.trim();
          if (!/^[1-9]\d{0,8}$/.test(sequence)) throw new Error("Urutan operasi harus bilangan bulat positif.");
          if (!byBranch(available, String(branchId)).some((center) => center.id === operation.workCenterId)) {
            throw new Error("Pilih pusat kerja dari cabang yang sama.");
          }
          return {
            sequence: parseInt(sequence, 10), workCenterId: operation.workCenterId,
            operationName: operation.operationName.trim(), stdHours: decimal(operation.stdHours, "Jam standar"),
          };
        });
        if (new Set(operations.map((operation) => operation.sequence)).size !== operations.length) {
          throw new Error("Setiap operasi harus memiliki nomor urutan yang berbeda.");
        }
        return { ...values, operations };
      },
    };
  }

  return <ProductionList path="/production/routings" config={{
    endpoint, item: "urutan operasi", columns, filters: [q(), activeFilter],
    details: [...columns, arrayTable("Operasi", "operations", operationColumns(canCost))],
    detailEndpoint: (row) => rowPath(endpoint, row.id), create: canEdit ? () => edit() : undefined,
    actions: (row) => canEdit ? [{ label: "Ubah", edit: () => edit(row) }] : [],
  }} />;
}

export function BomsScreen() {
  const user = useSession();
  const canEdit = has(user, "production:create");
  const canCost = has(user, "costing:view");
  const endpoint = mfg + "/boms";
  const columns = [...pairs({ code: "Kode BOM", itemSku: "SKU", itemName: "Barang jadi", bomVersion: "Versi" }),
    qty("outputQty", "Hasil standar"), status];
  const lineColumns = [
    ...pairs({ itemSku: "SKU", itemName: "Bahan" }), qty("qty", "Kuantitas"), qty("scrapPercent", "Scrap (%)"),
    qty("effectiveQty", "Kebutuhan termasuk scrap"), ...(canCost ? [money("stdUnitCost", "Biaya satuan"), money("stdTotalCost", "Total biaya")] : []),
  ];

  async function edit(mode: "new" | "version", row?: Row): Promise<Edit> {
    const [items, uoms, routings] = await Promise.all([
      itemOptions(), list("/uoms?active=true"), list(pathWith(mfg + "/routings", { branchId: row ? str(row, "branchId") : "" })),
    ]);
    const newBom = mode === "new";
    const newVersion = mode === "version";
    const showIdentity = !newVersion;
    const routingPicks = picks(routings.filter((routing) => routing.active || routing.id === row?.routingId));
    const lines = row ? childrenOf(row, "lines") : [];
    const baseUoms = new Map(items.map((item) => [item.id, str(item, "baseUomId")]));

    return {
      title: newBom ? "Tambah BOM" : newVersion ? "Buat versi BOM baru" : "Ubah BOM",
      description: newVersion ? "Perintah kerja yang sudah dirilis tetap memakai versi BOM saat dirilis." : undefined,
      path: row ? rowPath(endpoint, row.id) + (newVersion ? "/new-version" : "") : endpoint,
      fields: [
        ...(newBom ? [pick("branchId", "Cabang", picks(user.branches), user.branches.length === 1 ? user.branches[0].id : "")] : []),
        field("code", "Kode BOM", { value: newVersion ? "" : row ? str(row, "code") : "", required: true }),
        ...(showIdentity ? [
          pick("itemId", "Barang jadi", picks(items), row ? str(row, "itemId") : ""),
          pick("uomId", "Satuan hasil", picks(uoms), row ? str(row, "uomId") : ""),
        ] : []),
        amountField("outputQty", "Kuantitas hasil", row ? str(row, "outputQty") : ""),
        pick("routingId", "Urutan operasi", routingPicks, row ? str(row, "routingId") : "", false),
        pick("status", "Status", bomStatuses, newVersion || !row ? "draft" : str(row, "status")),
        ...withValues([field("isDefault", "BOM utama", { kind: "check" }), notes], newVersion && row ? { ...row, isDefault: false } : row),
        repeating("lines", "Bahan", [
          { name: "itemId", label: "Barang", options: picks(items).map((item) => ({
            ...item, defaults: { uomId: baseUoms.get(item.value) ?? "" },
          })), required: true },
          { name: "uomId", label: "Satuan", options: picks(uoms), required: true },
          { name: "qty", label: "Kuantitas", kind: "decimal", required: true },
          { name: "scrapPercent", label: "Scrap (%)", kind: "decimal", required: true },
          ...(canCost ? [{ name: "stdUnitCost", label: "Biaya standar per satuan", kind: "decimal" as const }] : []),
        ], { minimum: 1, defaults: { scrapPercent: "0" }, initial: lines.map((line) => ({
          itemId: str(line, "itemId"), uomId: str(line, "uomId"), qty: formatDecimal(str(line, "qty")),
          scrapPercent: formatDecimal(str(line, "scrapPercent")), stdUnitCost: canCost ? formatDecimal(str(line, "stdUnitCost")) : "",
        })) }),
      ],
      mapValues: (values) => {
        const branchId = String(row?.branchId ?? values.branchId);
        if (values.routingId && !byBranch(routings, branchId).some((routing) => routing.id === values.routingId)) {
          throw new Error("Pilih urutan operasi dari cabang yang sama.");
        }
        return {
          ...values, outputQty: decimal(values.outputQty, "Kuantitas hasil"),
          lines: entries(values.lines).map((line) => ({
            itemId: line.itemId, uomId: line.uomId, qty: decimal(line.qty, "Kuantitas bahan"),
            scrapPercent: decimal(line.scrapPercent, "Scrap", 4),
            ...(canCost && line.stdUnitCost?.trim() ? { stdUnitCost: decimal(line.stdUnitCost, "Biaya standar per satuan", 2) } : {}),
          })),
        };
      },
    };
  }

  return <ProductionList path="/production/boms" config={{
    endpoint, item: "BOM", columns, filters: [q("Cari BOM atau barang"), { key: "status", label: "Status", options: bomStatuses }],
    details: [...columns, ...pairs({ branchName: "Cabang", isDefault: "BOM utama", notes: "Catatan" }),
      ...(canCost ? [
        money("stdMaterialCost", "Bahan standar"), money("stdLaborCost", "Upah standar"), money("stdOverheadCost", "Overhead standar"),
        money("stdTotalCost", "Total standar"), money("stdUnitCost", "Biaya standar per satuan"),
      ] : []),
      arrayTable("Bahan", "lines", lineColumns), arrayTable("Operasi", "operations", operationColumns(canCost))],
    detailEndpoint: (row) => rowPath(endpoint, row.id), create: canEdit ? () => edit("new") : undefined,
    actions: (row) => canEdit ? [
      { label: "Buat versi baru", edit: () => edit("version", row) },
      { label: "Ubah status dan catatan", edit: () => ({
        title: "Ubah status dan catatan BOM", path: rowPath(endpoint, row.id), method: "PUT", versioned: true, extra: { version: row.version },
        fields: [pick("status", "Status", bomStatuses, str(row, "status")), ...withValues([field("isDefault", "BOM utama", { kind: "check" }), notes], row)],
      }) },
    ] : [],
  }} />;
}
