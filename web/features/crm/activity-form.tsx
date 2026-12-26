"use client";

import { DocumentForm } from "@/components/document-form";
import { activityTypeLabels, options, post, type Activity, type Named } from "./shared";

/** Form aktivitas; `link` dipakai saat membuat aktivitas dari lead, peluang, atau pelanggan. */
export function ActivityForm({ activity, link, linkName, branches, owners, onClose, onSaved }: {
  activity?: Activity;
  link?: { leadId?: string; opportunityId?: string; partyId?: string; branchId?: string };
  linkName?: string;
  branches: Named[];
  owners: Named[];
  onClose: () => void;
  onSaved: () => void;
}) {
  // Cabang lead/peluang diturunkan di server; hanya perlu dipilih bila belum diketahui.
  const needBranch = !activity && !link?.leadId && !link?.opportunityId && !link?.branchId;
  return <DocumentForm
    title={activity ? "Ubah aktivitas" : "Catat aktivitas"}
    description={activity?.relatedName || linkName}
    fields={[
      ...(needBranch ? [{ name: "branchId", label: "Cabang", kind: "select" as const, required: true, options: options(branches) }] : []),
      { name: "type", label: "Jenis", kind: "select", required: true, value: activity?.type ?? "call", options: Object.entries(activityTypeLabels).map(([value, label]) => ({ value, label })) },
      { name: "subject", label: "Judul", required: true, value: activity?.subject },
      { name: "dueDate", label: "Tenggat", kind: "date", value: activity?.dueDate },
      { name: "remindDate", label: "Ingatkan mulai", kind: "date", value: activity?.remindDate },
      { name: "ownerId", label: "Penanggung jawab", kind: "select", value: activity?.ownerId, options: options(owners), hint: "Kosongkan untuk diri sendiri." },
      { name: "done", label: "Selesai", kind: "check", value: activity?.done },
      { name: "notes", label: "Catatan", kind: "textarea", value: activity?.notes },
    ]}
    onClose={onClose}
    onSave={async (values) => {
      const body = { ...link, ...values, version: activity?.version };
      await post(activity ? `/crm/activities/${encodeURIComponent(activity.id)}` : "/crm/activities", body, activity ? "PUT" : "POST");
      onSaved();
    }}
  />;
}
