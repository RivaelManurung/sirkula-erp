import { Suspense } from "react";
import { DocumentPage } from "@/features/documents";

export const metadata = { title: "Dokumen baru" };

export default function Page() {
  return <Suspense fallback={<p className="notice" role="status">Memuat dokumen…</p>}><DocumentPage /></Suspense>;
}
