import { Suspense } from "react"
import { notFound } from "next/navigation"
import { WorkspacePage } from "@/components/workspace-page"
import { resolveRoute } from "@/lib/routes"

export default async function Page({ params }: { params: Promise<{ path: string[] }> }) {
  const { path } = await params
  const route = resolveRoute(path)
  if (!route) notFound()
  return <Suspense fallback={<p className="page-loading">Memuat halaman…</p>}><WorkspacePage route={route} /></Suspense>
}
