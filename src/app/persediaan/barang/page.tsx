import { redirect } from "next/navigation"
import { getCurrentActor } from "@/domain/auth/authorize"
import { listItemCategories, listItems, listUoms } from "@/domain/master/service"
import { PageHeading } from "@/components/erp-ui"
import { ItemsClient } from "./items-client"

export default async function BarangPage() {
  const actor = await getCurrentActor()
  if (!actor) redirect("/login")
  const [items, uoms, categories] = await Promise.all([
    listItems(actor).catch(() => []),
    listUoms(actor).catch(() => []),
    listItemCategories(actor).catch(() => []),
  ])
  return (
    <div className="space-y-4">
      <PageHeading
        title="Barang & Jasa (MD-03, MD-04, MD-05)"
        description="Master SKU dengan mode lacak batch/kedaluwarsa atau nomor seri."
      />
      <ItemsClient initialItems={items} uoms={uoms} categories={categories} />
    </div>
  )
}
