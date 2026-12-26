"use client";

import { useEffect, useState } from "react";
import { apiAll } from "./api";

export type AnyRow = { id: string; [key: string]: unknown };

/** Semua baris sebuah daftar untuk pilihan dan nama tampilan; `undefined` selama memuat, `[]` bila ditolak. */
export function useAll(path: string | null): AnyRow[] | undefined {
  const [loaded, setLoaded] = useState<{ path: string; rows: AnyRow[] }>();
  useEffect(() => {
    if (!path) return;
    let live = true;
    apiAll<AnyRow>(path)
      .then(({ data }) => { if (live) setLoaded({ path, rows: data }); })
      .catch(() => { if (live) setLoaded({ path, rows: [] }); });
    return () => { live = false; };
  }, [path]);
  return loaded?.path === path ? loaded.rows : undefined;
}
