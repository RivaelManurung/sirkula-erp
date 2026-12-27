"use client";

import { closingErrorDetails } from "@/components/closing-checks";
import { ResourceList } from "@/components/resource-list";
import { useSession } from "@/components/session";
import { has } from "@/lib/api";
import { periods } from "@/lib/navigation";
import { choices, dateColumn, field, idPath, pairs, q, reason, statusColumn } from "@/lib/screen-fields";
import { useActorName } from "@/lib/use-actor-name";

const statuses = { open: "Terbuka", locked: "Terkunci" };
const columns = [
  ...pairs({ code: "Kode", name: "Nama" }),
  dateColumn("startDate", "Mulai"),
  dateColumn("endDate", "Berakhir"),
  statusColumn("status", "Status", statuses, ["open"], [], ["locked"]),
];

export function PeriodsScreen() {
  const user = useSession();
  const actorName = useActorName();
  return <ResourceList screen={periods} config={{
    endpoint: "/periods", item: "Periode", columns,
    details: [
      ...columns,
      dateColumn("lockedAt", "Dikunci pada (WIB)", true),
      { key: "lockedBy", label: "Dikunci oleh", render: (row) => actorName(row.lockedBy) },
      dateColumn("reopenedAt", "Dibuka kembali pada (WIB)", true),
      { key: "reopenedBy", label: "Dibuka kembali oleh", render: (row) => actorName(row.reopenedBy) },
      ...pairs({ reopenReason: "Alasan pembukaan kembali" }),
    ],
    filters: [q(), { key: "status", label: "Semua status", options: choices(statuses) }],
    create: has(user, "accounting:create") ? () => ({
      title: "Tambah periode", path: "/periods",
      description: "Tanggal mulai dan akhir termasuk dalam periode. Pilih rentang yang belum tercakup periode lain.",
      fields: [
        field("code", "Kode", { required: true }),
        field("name", "Nama periode", { required: true }),
        field("startDate", "Tanggal mulai", { kind: "date", required: true }),
        field("endDate", "Tanggal akhir", { kind: "date", required: true }),
      ],
    }) : undefined,
    actions: (row) => row.status === "open" && has(user, "accounting:post") ? [{
      label: "Kunci periode", edit: () => ({
        title: "Kunci periode", label: "Kunci", path: `${idPath("/periods", row)}/lock`,
        description: "Posting dan pembatalan bertanggal pada periode ini akan ditolak.",
        fields: [reason(true)], mapValues: (values) => ({ ...values, checkChecklist: true }), renderErrorDetails: closingErrorDetails, successMessage: "Periode dikunci.",
      }),
    }] : row.status === "locked" && has(user, "accounting:cancel") ? [{
      label: "Buka kembali", edit: () => ({
        title: "Buka kembali periode", label: "Buka kembali", path: `${idPath("/periods", row)}/reopen`,
        description: "Periode akan menerima posting kembali. Alasan pembukaan dicatat di audit.",
        fields: [reason(true)],
      }),
    }] : [],
  }} />;
}
