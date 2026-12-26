import { Suspense } from "react";
import { PurchaseDocPage } from "@/features/purchasing/workspace";

export const metadata = { title: "Dokumen pembelian baru" };

export default async function Page({ params }: { params: Promise<{ slug: string }> }) {
  const { slug } = await params;
  return <Suspense fallback={<p className="notice" role="status">Memuat dokumen…</p>}><PurchaseDocPage slug={slug} /></Suspense>;
}
