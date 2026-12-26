"use client";

import { ResourceList, str, type Row } from "@/components/resource-list";
import { useSession } from "@/components/session";
import { has } from "@/lib/api";
import { formatDecimal } from "@/lib/decimal";
import { documents } from "@/lib/navigation";
import { choices, dateColumn, documentStatuses, options, q } from "@/lib/screen-fields";
import { documentHref, documentStatus } from "./model";

export function DocumentsScreen() {
  const user = useSession();
  const branches = options(user.branches);
  return <ResourceList screen={documents} config={{
    endpoint: "/documents", item: "Dokumen", paged: true,
    columns: [
      { key: "number", label: "Nomor", render: (row) => str(row, "number") || "Draft tanpa nomor" },
      { key: "docType", label: "Jenis" },
      { key: "branchId", label: "Cabang", render: (row) => branches.find((branch) => branch.value === row.branchId)?.label ?? "—" },
      dateColumn("docDate", "Tanggal dokumen"),
      documentStatus,
      { key: "totalAmount", label: "Total", numeric: true, render: (row: Row) => formatDecimal(str(row, "totalAmount")) || "—" },
    ],
    detailHref: (row) => documentHref(row.id),
    filters: [
      q("Cari nomor atau catatan"),
      { key: "status", label: "Semua status", options: choices(documentStatuses) },
      { key: "branchId", label: "Semua cabang", options: branches },
      { key: "docType", label: "Jenis dokumen", advanced: true },
    ],
    createHref: has(user, "documents:create") && branches.length > 0 ? "/documents/new" : undefined,
  }} />;
}
