import { Suspense } from "react";
import { SalesDocPage } from "@/features/sales/workspace";

export const metadata = { title: "Rincian dokumen penjualan" };

export default async function SalesDocDetailPage({ params }: { params: Promise<{ slug: string; id: string }> }) {
  const { slug, id } = await params;
  return (
    <Suspense fallback={<p className="notice" role="status">Memuat dokumen…</p>}>
      <SalesDocPage slug={slug} id={id} />
    </Suspense>
  );
}
