import { Suspense } from "react";
import { PurchaseDocPage } from "@/features/purchasing/workspace";

export const metadata = { title: "Rincian dokumen pembelian" };

export default async function Page({ params }: { params: Promise<{ slug: string; id: string }> }) {
  const { slug, id } = await params;
  return <Suspense fallback={<p className="notice" role="status">Memuat dokumen…</p>}><PurchaseDocPage slug={slug} id={id} /></Suspense>;
}
