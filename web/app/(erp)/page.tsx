"use client";

import Link from "next/link";
import { PageHeader } from "@/components/page-header";
import { useSession } from "@/components/session";
import { has } from "@/lib/api";
import { home, modules } from "@/lib/navigation";

export default function Home() {
  const user = useSession();
  const groups = modules.map((module) => ({
    title: module.title,
    screens: module.screens.filter((screen) => screen !== home && (!screen.permissions || has(user, screen.permissions))),
  })).filter((group) => group.screens.length);

  return (
    <>
      <PageHeader title="Beranda" />
      <div className="home-content">
        {groups.map((group) => (
          <section key={group.title} className="home-group">
            <h2>{group.title}</h2>
            {group.screens.map(({ path, title, icon: Icon }) => (
              <Link key={path} href={path} className="home-link"><Icon />{title}</Link>
            ))}
          </section>
        ))}
      </div>
    </>
  );
}
