import { StructuredValue } from "@/components/structured-value";

export const auditEntities: Record<string, string> = {
  accounting_period: "Periode akuntansi",
  app_user: "Pengguna",
  audit_log: "Audit",
  auth: "Sesi",
  backup_log: "Cadangan",
  branch: "Cabang",
  company: "Perusahaan",
  doc_counter: "Penomoran",
  doc_record: "Dokumen",
  job_record: "Antrean job",
  role: "Peran",
};

export const auditActions: Record<string, string> = {
  audit_export: "Ekspor audit",
  "auth.login_failed": "Masuk gagal",
  "auth.login_inactive": "Masuk ditolak karena akun nonaktif",
  "auth.login_locked": "Masuk ditolak karena akun terkunci",
  "auth.login_success": "Masuk berhasil",
  backup_create: "Buat cadangan",
  branch_create: "Tambah cabang",
  branch_export: "Ekspor cabang",
  branch_print: "Cetak cabang",
  branch_update: "Ubah cabang",
  company_update: "Ubah profil perusahaan",
  doc_amend: "Buat revisi dokumen",
  doc_approve: "Setujui dokumen",
  doc_cancel: "Batalkan dokumen",
  doc_create: "Buat draft",
  doc_post: "Posting dokumen",
  doc_reject: "Kembalikan ke draft",
  doc_submit: "Ajukan persetujuan",
  doc_update: "Ubah draft",
  job_enqueue: "Antrekan pemeriksaan",
  job_retry: "Jadwalkan ulang job",
  logout: "Keluar",
  numbering_upsert: "Simpan penomoran",
  period_create: "Tambah periode",
  period_lock: "Kunci periode",
  period_reopen: "Buka kembali periode",
  role_create: "Tambah peran",
  role_update: "Ubah peran",
  user_access_update: "Ubah akses pengguna",
  user_create: "Tambah pengguna",
  user_sessions_revoked: "Cabut sesi pengguna",
  user_unlock: "Buka kunci pengguna",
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
