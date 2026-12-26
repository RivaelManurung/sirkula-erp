"use client";

import { Select } from "@/components/select";

const label = new Intl.DateTimeFormat("id-ID", { month: "long", year: "numeric", timeZone: "UTC" });

/** Lima tahun ke belakang sampai satu tahun ke depan, terbaru di atas; nilai tetap "YYYY-MM". */
export function monthOptions(now = new Date()) {
  return Array.from({ length: 73 }, (_, index) => {
    const date = new Date(Date.UTC(now.getFullYear(), now.getMonth() + 12 - index, 1));
    return { value: date.toISOString().slice(0, 7), label: label.format(date) };
  });
}

/** Pengganti <input type="month">. */
export function MonthInput({ value, onChange, ...rest }: React.SelectHTMLAttributes<HTMLSelectElement>) {
  return <Select value={value} onChange={onChange} {...rest}>
    {monthOptions().map((option) => <option key={option.value} value={option.value}>{option.label}</option>)}
  </Select>;
}
