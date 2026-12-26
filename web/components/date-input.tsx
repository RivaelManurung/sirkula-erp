"use client";

import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { Calendar, ChevronLeft, ChevronRight, ChevronsLeft, ChevronsRight } from "lucide-react";
import { usePopover } from "./use-popover";

const monthName = new Intl.DateTimeFormat("id-ID", { month: "long", year: "numeric", timeZone: "UTC" });
const display = new Intl.DateTimeFormat("id-ID", { day: "2-digit", month: "short", year: "numeric", timeZone: "UTC" });

const iso = (date: Date) => date.toISOString().slice(0, 10);

function today() {
  const now = new Date();
  return iso(new Date(Date.UTC(now.getFullYear(), now.getMonth(), now.getDate())));
}

function parse(value: string) {
  const date = new Date(`${value}T00:00:00Z`);
  return /^\d{4}-\d{2}-\d{2}$/.test(value) && !Number.isNaN(date.valueOf()) && iso(date) === value ? date : null;
}

// Menerima 26/12/2026, 26-12-2026, atau 2026-12-26.
function parseTyped(text: string) {
  const local = /^(\d{1,2})[/\-.](\d{1,2})[/\-.](\d{4})$/.exec(text.trim());
  const value = local ? `${local[3]}-${local[2].padStart(2, "0")}-${local[1].padStart(2, "0")}` : text.trim();
  return parse(value) ? value : null;
}

/** Pengganti <input type="date">: nilai tetap YYYY-MM-DD dan bekerja dengan onChange, FormData, serta required. */
export function DateInput({
  value, defaultValue, name, required, disabled, onChange, className, min, max, ...rest
}: React.InputHTMLAttributes<HTMLInputElement>) {
  const native = useRef<HTMLInputElement>(null);
  const [current, setCurrent] = useState(String(value ?? defaultValue ?? ""));
  const [month, setMonth] = useState(() => parse(current) ?? parse(today())!);
  const [typed, setTyped] = useState("");
  const popover = usePopover(272);
  const picked = parse(current);
  const label = rest["aria-label"];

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
    setMonth(parse(current) ?? parse(today())!);
    setTyped("");
  }, [popover.open]);

  function allowed(day: string) {
    return !(min && day < String(min)) && !(max && day > String(max));
  }

  function choose(next: string) {
    const element = native.current;
    if (!element || (next && !allowed(next))) return;
    // Setter asli agar React melihat perubahan dan memanggil onChange.
    Object.getOwnPropertyDescriptor(HTMLInputElement.prototype, "value")!.set!.call(element, next);
    element.dispatchEvent(new Event("input", { bubbles: true }));
    setCurrent(next);
    popover.close();
  }

  const shift = (months: number) => setMonth(new Date(Date.UTC(month.getUTCFullYear(), month.getUTCMonth() + months, 1)));
  const first = new Date(Date.UTC(month.getUTCFullYear(), month.getUTCMonth(), 1));
  const offset = (first.getUTCDay() + 6) % 7;
  const days = Array.from({ length: 42 }, (_, index) => new Date(Date.UTC(first.getUTCFullYear(), first.getUTCMonth(), index - offset + 1)));

  return (
    <span className="control">
      <button {...(rest as React.ButtonHTMLAttributes<HTMLButtonElement>)} {...popover.triggerProps} disabled={disabled}
        aria-haspopup="dialog" className={`control-trigger ${className ?? ""}`}
        onKeyDown={(event) => {
          if (event.key.toLowerCase() === "t" && !event.ctrlKey && !event.metaKey && !event.altKey) {
            event.preventDefault();
            choose(today());
          }
        }}>
        <span className={picked ? "control-value" : "control-value placeholder"}>{picked ? display.format(picked) : label ?? "Pilih tanggal"}</span>
        <Calendar aria-hidden="true" />
      </button>
      <input ref={native} type="date" className="control-native" tabIndex={-1} aria-hidden="true" name={name}
        required={required} value={value} defaultValue={defaultValue} min={min} max={max} disabled={disabled}
        onChange={onChange ?? (() => {})} onFocus={() => popover.trigger.current?.focus()} />
      <div {...popover.panelProps} className="control-panel calendar" onKeyDown={(event) => {
        if (event.key !== "Escape") return;
        event.preventDefault();
        event.stopPropagation();
        popover.close();
      }}>
        {popover.open && <>
          <input className="control-search" value={typed} placeholder="Ketik HH/BB/TTTT lalu Enter" aria-label="Ketik tanggal"
            onChange={(event) => {
              event.stopPropagation();
              setTyped(event.target.value);
              const next = parseTyped(event.target.value);
              if (next) setMonth(parse(next)!);
            }}
            onKeyDown={(event) => {
              if (event.key !== "Enter") return;
              event.preventDefault();
              const next = parseTyped(typed);
              if (next) choose(next);
            }} />
          <div className="calendar-head">
            <button type="button" className="button icon-button" aria-label="Tahun sebelumnya" onClick={() => shift(-12)}><ChevronsLeft /></button>
            <button type="button" className="button icon-button" aria-label="Bulan sebelumnya" onClick={() => shift(-1)}><ChevronLeft /></button>
            <strong>{monthName.format(month)}</strong>
            <button type="button" className="button icon-button" aria-label="Bulan berikutnya" onClick={() => shift(1)}><ChevronRight /></button>
            <button type="button" className="button icon-button" aria-label="Tahun berikutnya" onClick={() => shift(12)}><ChevronsRight /></button>
          </div>
          <div className="calendar-grid">
            {["Sn", "Sl", "Rb", "Km", "Jm", "Sb", "Mg"].map((day) => <span key={day} className="muted">{day}</span>)}
            {days.map((day) => {
              const key = iso(day);
              const outside = day.getUTCMonth() !== month.getUTCMonth();
              return <button key={key} type="button" disabled={!allowed(key)} aria-label={display.format(day)}
                aria-pressed={key === current}
                className={`calendar-day${outside ? " outside" : ""}${key === today() ? " today" : ""}`}
                onClick={() => choose(key)}>{day.getUTCDate()}</button>;
            })}
          </div>
          <div className="calendar-foot">
            <button type="button" className="button" onClick={() => choose(today())}>Hari ini</button>
            {!required && <button type="button" className="button" onClick={() => choose("")}>Kosongkan</button>}
          </div>
        </>}
      </div>
    </span>
  );
}
