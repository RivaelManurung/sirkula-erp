import { Suspense } from "react"
import { notFound, redirect } from "next/navigation"
import { WorkspacePage } from "@/components/workspace-page"
import { getCurrentActor } from "@/domain/auth/authorize"
import { resolveRoute } from "@/lib/routes"

export const dynamic = "force-dynamic"

export default async function Page({ params }: { params: Promise<{ path: string[] }> }) {
  const actor = await getCurrentActor()
  if (!actor) redirect("/login")

  const { path } = await params
  const route = resolveRoute(path)
  if (!route) notFound()
  return (
    <Suspense fallback={<p className="page-loading">Memuat halaman…</p>}>
      <WorkspacePage route={route} />
    </Suspense>
  )
}
