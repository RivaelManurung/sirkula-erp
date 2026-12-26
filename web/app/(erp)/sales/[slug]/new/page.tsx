import { Suspense } from "react";
import { SalesDocPage } from "@/features/sales/workspace";

export const metadata = { title: "Dokumen penjualan baru" };

export default async function NewSalesDocPage({ params }: { params: Promise<{ slug: string }> }) {
  const { slug } = await params;
  return (
    <Suspense fallback={<p className="notice" role="status">Memuat dokumen…</p>}>
      <SalesDocPage slug={slug} />
    </Suspense>
  );
}
