// Kode aksi audit (mis. "purchase_return_post") diterjemahkan dari kata kerjanya.
const verbs: [string, string][] = [
  ["short_close", "Sisa ditutup"], ["unhold", "Tahanan dilepas"], ["create", "Dibuat"], ["update", "Diubah"],
  ["revise", "Direvisi"], ["submit", "Diajukan"], ["approve", "Disetujui"], ["reject", "Ditolak"],
  ["post", "Diposting"], ["cancel", "Dibatalkan"], ["hold", "Ditahan"], ["release", "Dilepas"],
  ["inspect", "Diinspeksi"], ["receive", "Diterima"], ["dispatch", "Dikirim"], ["allocate", "Dialokasikan"],
  ["close", "Ditutup"], ["reopen", "Dibuka kembali"], ["delete", "Dihapus"], ["print", "Dicetak"],
];

export function actionLabel(code: unknown): string {
  const text = String(code ?? "");
  const found = verbs.find(([verb]) => new RegExp(`(^|[._])${verb}(d|ed)?$`).test(text));
  return found ? found[1] : text.replace(/[._]/g, " ");
}
