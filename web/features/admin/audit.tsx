import { docTypeLabels } from "@/features/workflow/labels";
import { StructuredValue } from "@/components/structured-value";

export const auditEntities: Record<string, string> = {
  ...docTypeLabels,
  accounting_period: "Periode akuntansi",
  app_user: "Pengguna",
  audit_log: "Audit",
  auth: "Sesi",
  backup_log: "Cadangan",
  branch: "Cabang",
  company: "Perusahaan",
  doc_counter: "Penomoran",
  doc_record: "Dokumen",
  expense_claim: "Klaim beban",
  job_record: "Antrean pekerjaan",
  journal_entry: "Jurnal umum",
  payment_batch: "Batch pembayaran",
  role: "Peran",
  system_setting: "Pengaturan sistem",
};


export function auditLabel(labels: Record<string, string>, key: string) {
  if (!key) return "—";
  return Object.hasOwn(labels, key) ? labels[key] : key.replaceAll("_", " ");
}

function snapshot(value: unknown, actorName: (id: unknown) => string, branchName: (id: unknown) => string): unknown {
  if (Array.isArray(value)) return value.map((item) => snapshot(item, actorName, branchName));
  if (!value || typeof value !== "object") return value;
  return Object.fromEntries(Object.entries(value).map(([key, item]) => {
    if (item == null) return [key, item];
    if (key === "createdBy") return ["Dibuat oleh", actorName(item)];
    if (key === "approvedBy") return ["Disetujui oleh", actorName(item)];
    if (key === "cancelledBy") return ["Dibatalkan oleh", actorName(item)];
    if (key === "lockedBy") return ["Dikunci oleh", actorName(item)];
    if (key === "reopenedBy") return ["Dibuka kembali oleh", actorName(item)];
    if (key === "branchId") return ["Cabang", branchName(item)];
    if (key === "branchIds" && Array.isArray(item)) return [key, item.map(branchName)];
    return [key, snapshot(item, actorName, branchName)];
  }));
}

export function AuditDetails({ before, after, actorName, branchName }: {
  before: unknown; after: unknown;
  actorName: (id: unknown) => string;
  branchName: (id: unknown) => string;
}) {
  return <div className="audit-snapshots">
    <section aria-label="Sebelum perubahan"><h3>Sebelum</h3>
      <StructuredValue value={snapshot(before, actorName, branchName)} />
    </section>
    <section aria-label="Sesudah perubahan"><h3>Sesudah</h3>
      <StructuredValue value={snapshot(after, actorName, branchName)} />
    </section>
  </div>;
}
