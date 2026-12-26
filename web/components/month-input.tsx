"use client";

import { currentMonthStart } from "@/lib/business-date";
import { Select } from "@/components/select";

const label = new Intl.DateTimeFormat("id-ID", { month: "long", year: "numeric", timeZone: "UTC" });

/** Bulan berjalan, lima tahun ke belakang, dan satu tahun ke depan. */
export function monthOptions(now = new Date()) {
  const current = new Date(`${currentMonthStart(now)}T00:00:00Z`);
  const offsets = [0, ...Array.from({ length: 60 }, (_, index) => -index - 1), ...Array.from({ length: 12 }, (_, index) => index + 1)];
  return offsets.map((offset) => {
    const date = new Date(Date.UTC(current.getUTCFullYear(), current.getUTCMonth() + offset, 1));
    return { value: date.toISOString().slice(0, 7), label: label.format(date) };
  });
}

/** Pengganti <input type="month">. */
export function MonthInput({ value, defaultValue, onChange, allowEmpty, ...rest }: React.SelectHTMLAttributes<HTMLSelectElement> & { allowEmpty?: boolean }) {
  return <Select value={value} defaultValue={defaultValue} onChange={onChange} {...rest}>
    {allowEmpty && <option value="">Semua periode</option>}
    {monthOptions().map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
  </Select>;
}
