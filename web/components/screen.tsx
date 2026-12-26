"use client";

import Link from "next/link";
import { ShieldAlert } from "lucide-react";
import { has } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { AuditScreen, BranchesScreen, CompanyScreen, NumberingScreen, UsersScreen } from "@/features/admin";
import { DocumentsScreen } from "@/features/documents";
import { PeriodsScreen, SystemScreen } from "@/features/system";
import { PageHeader } from "./page-header";
import { useSession } from "./session";
import { EmptyState } from "./table";

const content = {
  "/dokumen": DocumentsScreen,
  "/keuangan/periode": PeriodsScreen,
  "/pengaturan/perusahaan": CompanyScreen,
  "/pengaturan/cabang": BranchesScreen,
  "/pengaturan/pengguna": UsersScreen,
  "/pengaturan/penomoran": NumberingScreen,
  "/pengaturan/audit": AuditScreen,
  "/pengaturan/sistem": SystemScreen,
};

export function WorkScreen({ path }: { path: keyof typeof content }) {
  const user = useSession();
  const screen = screens.find((item) => item.path === path);
  const Content = content[path];
  if (!screen || !Content) return null;
  if (screen.permissions && !has(user, screen.permissions)) return <>
    <PageHeader title={screen.title} />
    <EmptyState icon={ShieldAlert} title="Akses ditolak" description="Akun Anda tidak memiliki hak untuk membuka halaman ini."
      action={<Link href="/" className="button">Kembali ke beranda</Link>} />
  </>;
  return <Content />;
}
