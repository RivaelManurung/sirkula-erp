import { Suspense, type ComponentProps } from "react";
import { PurchaseDocPage } from "@/features/purchasing/workspace";
import { notFound } from "next/navigation";
import { WorkScreen } from "@/components/screen";
import { screens } from "@/lib/navigation";

type RouteProps = { params: Promise<{ path: string[] }> };
type ScreenPath = ComponentProps<typeof WorkScreen>["path"];
const routes = screens.filter((screen) => screen.path !== "/");

export function generateStaticParams() {
  return routes.map((screen) => ({ path: screen.path.slice(1).split("/") }));
}

export async function generateMetadata({ params }: RouteProps) {
  const path = "/" + (await params).path.join("/");
  return { title: routes.find((screen) => screen.path === path)?.title ?? "Halaman tidak ditemukan" };
}

export default async function Route({ params }: RouteProps) {
  const path = "/" + (await params).path.join("/");
  const cash = /^\/finance\/(cash-transactions|cash-transfers)\/([^/]+)$/.exec(path);
  if (cash) return <Suspense fallback={<p className="notice" role="status">Memuat dokumen…</p>}>
    <PurchaseDocPage slug={cash[1]} id={cash[2] === "new" ? undefined : cash[2]} />
  </Suspense>;
  if (!routes.some((screen) => screen.path === path)) notFound();
  return <Suspense fallback={<p className="notice" role="status">Memuat halaman…</p>}>
    <WorkScreen path={path as ScreenPath} />
  </Suspense>;
}
