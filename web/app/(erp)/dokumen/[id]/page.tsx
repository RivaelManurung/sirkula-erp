import { Suspense } from "react";
import { DocumentPage } from "@/features/documents";

export const metadata = { title: "Rincian dokumen" };

export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <Suspense fallback={<p className="notice" role="status">Memuat dokumen…</p>}><DocumentPage id={id} /></Suspense>;
}
