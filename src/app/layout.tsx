import "@fontsource/inter/400.css"
import "@fontsource/inter/500.css"
import "@fontsource/inter/600.css"
import "@fontsource/inter/700.css"
import type { Metadata } from "next"
import type { ReactNode } from "react"
import { F0Shell, type ShellUser } from "@/components/f0-shell"
import { getCurrentActor } from "@/domain/auth/authorize"
import { getCompanyProfile, listBranches } from "@/domain/system/admin-service"
import "./globals.css"

export const metadata: Metadata = {
  title: "Sirkula ERP",
  description: "ERP distribusi self-hosted (Fase F0 Fondasi).",
}

export default async function RootLayout({ children }: { children: ReactNode }) {
  const actor = await getCurrentActor()
  let shellUser: ShellUser | null = null

  if (actor) {
    const [company, branches] = await Promise.all([
      getCompanyProfile().catch(() => null),
      listBranches(actor).catch(() => []),
    ])
    shellUser = {
      name: actor.name,
      email: actor.email,
      roles: actor.roles,
      branches: branches.map((b) => ({ id: b.id, code: b.code, name: b.name })),
      companyName: company?.name ?? "Sirkula ERP",
    }
  }

  return (
    <html lang="id">
      <body>
        <F0Shell user={shellUser}>{children}</F0Shell>
      </body>
    </html>
  )
}
