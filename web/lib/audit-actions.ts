export const auditActions: Record<string, string> = {
  item_uoms_replace: "Konversi satuan barang diperbarui",
  purchase_order_hold: "Pesanan pembelian ditahan",
  purchase_order_release: "Pesanan pembelian dilepas",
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
  doc_create: "Buat draf",
  doc_post: "Diposting",
  doc_reject: "Kembalikan ke draf",
  doc_submit: "Ajukan persetujuan",
  doc_update: "Ubah draf",
  job_enqueue: "Antrekan pemeriksaan",
  job_retry: "Jadwalkan ulang job",
  logout: "Keluar",
  numbering_upsert: "Simpan penomoran",
  payment_create: "Pembayaran pemasok dibuat",
  payment_update: "Pembayaran pemasok diubah",
  period_create: "Tambah periode",
  period_lock: "Kunci periode",
  period_reopen: "Buka kembali periode",
  role_create: "Tambah peran",
  role_update: "Ubah peran",
  role_copy: "Salin peran",
  stock_transfer_dispatch: "Kirim transfer stok",
  stock_transfer_resolve_variance: "Selesaikan selisih transfer",
  stock_transfer_variance_defer: "Tunda selisih transfer",
  user_access_update: "Ubah akses pengguna",
  user_create: "Tambah pengguna",
  user_sessions_revoked: "Cabut sesi pengguna",
  user_unlock: "Buka kunci pengguna",
};

const verbs: Record<string, string> = {
  create: "Dibuat", insert: "Dibuat", add: "Ditambahkan", update: "Diubah", upsert: "Disimpan",
  replace: "Diperbarui", revise: "Direvisi", amend: "Direvisi", submit: "Diajukan",
  post: "Diposting", approve: "Disetujui", reject: "Ditolak", return: "Dikembalikan",
  cancel: "Dibatalkan", delete: "Dihapus", remove: "Dihapus", deactivate: "Dinonaktifkan",
  activate: "Diaktifkan", close: "Ditutup", reopen: "Dibuka kembali", lock: "Dikunci",
  hold: "Ditahan", release: "Dilepas", issue: "Dikeluarkan", receive: "Diterima",
  import: "Diimpor", export: "Diekspor", print: "Dicetak", assign: "Ditugaskan", unassign: "Penugasan dilepas",
  reverse: "Dibalik", confirm: "Dikonfirmasi", convert: "Dikonversi", copy: "Disalin",
  upload: "Diunggah", download: "Diunduh", sync: "Disinkronkan",
};

export function auditActionLabel(key: string): string {
  if (!key) return "—";
  if (Object.hasOwn(auditActions, key)) return auditActions[key];
  const verb = key.split(/[_.]/).at(-1) ?? "";
  return Object.hasOwn(verbs, verb) ? verbs[verb] : "Aktivitas tercatat";
}
