import { BranchPage } from "@/features/admin";

export const metadata = { title: "Rincian cabang" };

export default async function Page({ params }: { params: Promise<{ id: string }> }) {
  const { id } = await params;
  return <BranchPage key={id} id={id} />;
}
