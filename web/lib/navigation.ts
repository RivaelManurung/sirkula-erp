import {
  Building2, CalendarRange, ClipboardList, FileStack, GitBranch, Hash,
  House, Settings2, ShieldCheck, Users, type LucideIcon,
} from "lucide-react";

export type Screen = {
  path: string;
  title: string;
  description: string;
  feature: string;
  icon: LucideIcon;
  permissions?: string[];
};

export const home: Screen = {
  path: "/", title: "Beranda", description: "Ruang kerja Sirkula ERP",
  feature: "F0", icon: House,
};

export const documents: Screen = {
  path: "/dokumen", title: "Dokumen", description: "Kelola draft dan pantau status dokumen.",
  feature: "ADM-07", icon: FileStack, permissions: ["documents:view"],
};

export const periods: Screen = {
  path: "/keuangan/periode", title: "Periode", description: "Kelola periode akuntansi dan penguncian transaksi.",
  feature: "ADM-08", icon: CalendarRange, permissions: ["accounting:view", "documents:view", "admin_settings:view"],
};

export const settings: Screen[] = [
  { path: "/pengaturan/perusahaan", title: "Perusahaan", description: "Kelola identitas dan informasi perpajakan perusahaan.", feature: "ADM-05", icon: Building2 },
  { path: "/pengaturan/cabang", title: "Cabang", description: "Kelola cabang perusahaan.", feature: "ADM-03", icon: GitBranch, permissions: ["branches:view"] },
  { path: "/pengaturan/pengguna", title: "Pengguna & Peran", description: "Kelola akun, peran, dan cakupan cabang.", feature: "ADM-01–03", icon: Users, permissions: ["admin_settings:view"] },
  { path: "/pengaturan/penomoran", title: "Penomoran", description: "Atur pola nomor resmi dokumen.", feature: "ADM-06", icon: Hash, permissions: ["admin_settings:view"] },
  { path: "/pengaturan/audit", title: "Audit", description: "Telusuri aktivitas dan perubahan data.", feature: "ADM-04", icon: ClipboardList, permissions: ["audit_log:view"] },
  { path: "/pengaturan/sistem", title: "Sistem", description: "Pantau layanan, pekerjaan latar belakang, dan cadangan.", feature: "ADM-09–10", icon: ShieldCheck, permissions: ["admin_settings:view", "audit_log:view"] },
];

export const modules = [
  { title: "Ruang kerja", icon: House, screens: [home, documents] },
  { title: "Keuangan", icon: CalendarRange, screens: [periods] },
  { title: "Pengaturan", icon: Settings2, screens: settings },
];

export const screens = modules.flatMap((module) => module.screens);
