import { getReport, modules } from "@/lib/catalog"

export function resolveRoute(segments: string[]) {
  const path = segments.join("/")
  if (!path || path === "ringkasan") return { view: "dashboard" as const }
  if (path === "baru") return { view: "new" as const }
  if (path === "aktivitas") return { view: "activity" as const }
  if (path === "laporan") return { view: "reports" as const }
  if (path === "pengaturan") return { view: "settings" as const }
  if (path === "pengaturan/profil") return { view: "profile" as const }

  const report = segments.length === 2 && segments[0] === "laporan" ? getReport(segments[1]) : undefined
  if (report) return { view: "report" as const, report }

  const nested = segments.slice(0, 2).join("/")
  const definition = Object.hasOwn(modules, nested) ? modules[nested] : Object.hasOwn(modules, segments[0]) ? modules[segments[0]] : undefined
  if (!definition) return null
  const rest = segments.slice(definition.path.split("/").length)
  if (!rest.length) return { view: "list" as const, module: definition }
  if (rest.length === 1 && rest[0] === "baru") return { view: "create" as const, module: definition }
  if (!rest[0].startsWith(`${definition.prefix}-`) || !/^[A-Z0-9-]+$/.test(rest[0])) return null
  if (rest.length === 1) return { view: "detail" as const, module: definition, id: rest[0] }
  if (rest.length === 2 && rest[1] === "edit") return { view: "edit" as const, module: definition, id: rest[0] }
  return null
}

export type WorkspaceRoute = NonNullable<ReturnType<typeof resolveRoute>>
