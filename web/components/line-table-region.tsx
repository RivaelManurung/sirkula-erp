"use client";

import { useEffect, useId, useRef, useState, type ReactNode } from "react";

export function LineTableRegion({ label, children }: { label: string; children: ReactNode }) {
  const viewport = useRef<HTMLDivElement>(null);
  const hint = useId();
  const [overflow, setOverflow] = useState(false);

  useEffect(() => {
    const element = viewport.current;
    if (!element) return;
    const observer = new ResizeObserver(() => setOverflow(element.scrollWidth > element.clientWidth + 1));
    observer.observe(element);
    if (element.firstElementChild) observer.observe(element.firstElementChild);
    return () => observer.disconnect();
  }, []);

  return <>
    {overflow && <p id={hint} className="line-grid-hint">Gulir mendatar untuk melihat kolom lainnya.</p>}
    <div className="document-line-scroll" role="region" aria-label={label} aria-describedby={overflow ? hint : undefined}
      tabIndex={overflow ? 0 : undefined} ref={viewport}>{children}</div>
  </>;
}
