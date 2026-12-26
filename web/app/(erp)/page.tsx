"use client";

import Link from "next/link";
import { ArrowUpRight } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { documents, periods, settings, type Screen } from "@/lib/navigation";

import { useSession } from "@/components/session";
import { has } from "@/lib/api";

function ShortcutGroup({ title, screens }: { title: string; screens: Screen[] }) {
  const user = useSession();
  const visible = screens.filter((screen) => !screen.permissions || has(user, screen.permissions));
  if (!visible.length) return null;
  return (
    <section className="shortcut-section">
      <h3>{title}</h3>
      <div className="shortcut-grid">
        {visible.map(({ icon: Icon, ...screen }) => (
          <Link key={screen.path} href={screen.path} className="shortcut">
            <span className="shortcut-icon"><Icon /></span>
            <div><strong>{screen.title}</strong><p>{screen.description}</p></div>
            <ArrowUpRight className="shortcut-arrow" />
          </Link>
        ))}
      </div>
    </section>
  );
}

export default function Home() {
  return (
    <>
      <PageHeader title="Beranda" />
      <div className="home-content">
        <div className="home-intro">
          <h2>Ruang kerja</h2>
          <p>Akses dokumen, periode akuntansi, dan pengaturan Sirkula ERP.</p>
        </div>
        <ShortcutGroup title="Operasional" screens={[documents, periods]} />
        <ShortcutGroup title="Pengaturan" screens={settings} />
      </div>
    </>
  );
}
