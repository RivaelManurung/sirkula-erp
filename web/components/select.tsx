"use client";

import { Children, Fragment, isValidElement, useEffect, useLayoutEffect, useRef, useState } from "react";
import { Check, ChevronsUpDown } from "lucide-react";
import { usePopover } from "./use-popover";

type Item = { value: string; label: string; disabled?: boolean };

function textOf(node: React.ReactNode): string {
  return Children.toArray(node).map((part) => typeof part === "string" || typeof part === "number" ? String(part) : "").join("");
}

function itemsOf(node: React.ReactNode): Item[] {
  return Children.toArray(node).flatMap((child) => {
    if (!isValidElement<{ value?: string | number; disabled?: boolean; children?: React.ReactNode }>(child)) return [];
    if (child.type === Fragment || child.type === "optgroup") return itemsOf(child.props.children);
    const label = textOf(child.props.children);
    return [{ value: String(child.props.value ?? label), label, disabled: child.props.disabled }];
  });
}

/**
 * Pengganti <select> dengan pencarian. Props dan anak <option> sama dengan elemen asli:
 * select asli tetap ada (tersembunyi) sehingga onChange, FormData, dan required bekerja.
 */
export function Select({
  children, value, defaultValue, name, required, disabled, onChange, className, ...rest
}: React.SelectHTMLAttributes<HTMLSelectElement> & { [key: `data-${string}`]: string | number | undefined }) {
  const native = useRef<HTMLSelectElement>(null);
  const search = useRef<HTMLInputElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const [current, setCurrent] = useState(String(value ?? defaultValue ?? ""));
  const [query, setQuery] = useState("");
  const [active, setActive] = useState(0);
  const popover = usePopover(220);
  const items = itemsOf(children);
  const searchable = items.length > 6;
  const shown = items.filter((item) => item.label.toLocaleLowerCase("id").includes(query.trim().toLocaleLowerCase("id")));
  const selected = items.find((item) => item.value === current) ?? items[0];

  useLayoutEffect(() => {
    const next = native.current?.value ?? "";
    if (next !== current) setCurrent(next);
  });

  useEffect(() => {
    const element = native.current;
    const reset = () => window.setTimeout(() => setCurrent(element?.value ?? ""), 0);
    element?.form?.addEventListener("reset", reset);
    return () => element?.form?.removeEventListener("reset", reset);
  }, []);

  useEffect(() => {
    if (!popover.open) return;
    setQuery("");
    setActive(Math.max(0, items.findIndex((item) => item.value === current)));
    (search.current ?? list.current)?.focus();
  }, [popover.open]);

  useEffect(() => {
    if (popover.open) list.current?.children[active]?.scrollIntoView({ block: "nearest" });
  }, [active, popover.open]);

  function choose(item: Item | undefined) {
    const element = native.current;
    if (!element || !item || item.disabled) return;
    element.value = item.value;
    element.dispatchEvent(new Event("change", { bubbles: true }));
    setCurrent(element.value);
    popover.close();
  }

  function onKey(event: React.KeyboardEvent) {
    if (event.key === "ArrowDown" || event.key === "ArrowUp") {
      event.preventDefault();
      const step = event.key === "ArrowDown" ? 1 : -1;
      setActive((index) => Math.min(shown.length - 1, Math.max(0, index + step)));
    } else if (event.key === "Enter") {
      event.preventDefault();
      choose(shown[active]);
    } else if (event.key === "Escape") {
      // Tutup daftar saja, jangan ikut menutup dialog di belakangnya.
      event.preventDefault();
      event.stopPropagation();
      popover.close();
    }
  }

  return (
    <span className="control">
      <button {...(rest as React.ButtonHTMLAttributes<HTMLButtonElement>)} {...popover.triggerProps}
        disabled={disabled} aria-haspopup="listbox" className={`control-trigger ${className ?? ""}`}>
        <span className={selected?.value ? "control-value" : "control-value placeholder"}>{selected?.label ?? "—"}</span>
        <ChevronsUpDown aria-hidden="true" />
      </button>
      <select ref={native} className="control-native" tabIndex={-1} aria-hidden="true" name={name}
        required={required} disabled={disabled} value={value} defaultValue={defaultValue}
        onChange={onChange ?? (() => {})} onFocus={() => popover.trigger.current?.focus()}>
        {children}
      </select>
      <div {...popover.panelProps} className="control-panel">
        {popover.open && <>
          {searchable && <input ref={search} className="control-search" value={query} placeholder="Cari…" aria-label="Cari pilihan"
            onChange={(event) => { event.stopPropagation(); setQuery(event.target.value); setActive(0); }} onKeyDown={onKey} />}
          <div ref={list} role="listbox" tabIndex={-1} className="control-list" onKeyDown={searchable ? undefined : onKey}>
            {shown.map((item, index) => (
              <button key={item.value} type="button" role="option" aria-selected={item.value === current} disabled={item.disabled}
                className={index === active ? "control-option highlight" : "control-option"}
                onPointerMove={() => setActive(index)} onClick={() => choose(item)}>
                <span>{item.label}</span>{item.value === current && <Check aria-hidden="true" />}
              </button>
            ))}
            {!shown.length && <p className="muted">Tidak ada hasil.</p>}
          </div>
        </>}
      </div>
    </span>
  );
}
