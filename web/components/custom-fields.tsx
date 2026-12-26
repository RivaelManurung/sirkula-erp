"use client";

import { useCallback, useEffect, useState } from "react";
import { api } from "@/lib/api";
import { formatDecimal, groupTyping } from "@/lib/decimal";
import { Select } from "@/components/select";
import { DateInput } from "@/components/date-input";

export type CustomEntity = "item" | "party" | "sales_order" | "purchase_order";
export type CustomDef = {
  id: string; entity: CustomEntity; key: string; label: string; type: string; required: boolean;
  options: string[]; linkEntity: string; sortOrder: number; showInList: boolean; filterable: boolean; active: boolean;
};
type Values = Record<string, unknown>;
type Stored = { custom: Values; linkLabels: Record<string, string>; locked: boolean };

export type CustomState = {
  defs: CustomDef[];
  values: Values;
  linkLabels: Record<string, string>;
  set: (key: string, value: unknown) => void;
  /** Nilai untuk properti "custom" pada badan permintaan; undefined bila tidak ada yang perlu dikirim. */
  payload: Values | undefined;
  reload: () => void;
  error: string;
};

/** Definisi dan nilai isian tambahan satu data. `id` kosong berarti data baru. */
export function useCustomFields(entity: CustomEntity | undefined, id?: string): CustomState {
  const [defs, setDefs] = useState<CustomDef[]>([]);
  const [values, setValues] = useState<Values>({});
  const [linkLabels, setLinkLabels] = useState<Record<string, string>>({});
  const [ready, setReady] = useState(false);
  const [error, setError] = useState("");
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    if (!entity) return;
    let alive = true;
    setReady(false);
    Promise.all([
      api<{ data: CustomDef[] }>(`/custom-fields?entity=${entity}`),
      id ? api<{ data: Stored }>(`/custom-values/${entity}/${encodeURIComponent(id)}`) : undefined,
    ]).then(([found, stored]) => {
      if (!alive) return;
      setDefs(found.data ?? []);
      setValues(stored?.data.custom ?? {});
      setLinkLabels(stored?.data.linkLabels ?? {});
      setError("");
      setReady(true);
    }).catch((failure: unknown) => { if (alive) setError((failure as Error).message); });
    return () => { alive = false; };
  }, [entity, id, revision]);

  const set = useCallback((key: string, value: unknown) => setValues((current) => ({ ...current, [key]: value })), []);
  const reload = useCallback(() => setRevision((current) => current + 1), []);
  const payload = ready && defs.length ? Object.fromEntries(defs.map((def) => [def.key, values[def.key] ?? null])) : undefined;
  return { defs, values, linkLabels, set, payload, reload, error };
}

export function customText(def: CustomDef, value: unknown, linkLabel?: string): string {
  if (value === null || value === undefined || value === "") return "—";
  if (def.type === "boolean") return value ? "Ya" : "Tidak";
  if (def.type === "number") return formatDecimal(String(value));
  if (def.type === "link") return linkLabel ?? "Tidak tersedia";
  if (def.type === "date") {
    return new Intl.DateTimeFormat("id-ID", { day: "2-digit", month: "short", year: "numeric", timeZone: "UTC" }).format(new Date(`${value}T00:00:00Z`));
  }
  return Array.isArray(value) ? value.join(", ") || "—" : String(value);
}

function NumberInput({ value, required, disabled, onChange }: { value: string; required: boolean; disabled?: boolean; onChange: (next: string) => void }) {
  const [text, setText] = useState(() => formatDecimal(value));
  return <input inputMode="decimal" value={text} required={required} disabled={disabled} onChange={(event) => {
    groupTyping(event.currentTarget, event.nativeEvent);
    const next = event.currentTarget.value;
    setText(next);
    onChange(next.replaceAll(".", "").replace(",", "."));
  }} />;
}

function LinkSelect({ def, value, label, required, disabled, onChange }: {
  def: CustomDef; value: string; label?: string; required: boolean; disabled?: boolean; onChange: (next: string) => void;
}) {
  const [items, setItems] = useState<{ id: string; label: string }[]>([]);
  useEffect(() => {
    api<{ data: { id: string; label: string }[] }>(`/custom-links/${def.linkEntity}`)
      .then((result) => setItems(result.data ?? [])).catch(() => setItems([]));
  }, [def.linkEntity]);
  return <Select aria-label={def.label} value={value} required={required} disabled={disabled} onChange={(event) => onChange(event.target.value)}>
    <option value="">Pilih data</option>
    {value && !items.some((item) => item.id === value) && <option value={value}>{label ?? "Tidak tersedia"}</option>}
    {items.map((item) => <option key={item.id} value={item.id}>{item.label}</option>)}
  </Select>;
}

export function CustomControl({ def, value, linkLabel, disabled, onChange }: {
  def: CustomDef; value: unknown; linkLabel?: string; disabled?: boolean; onChange: (next: unknown) => void;
}) {
  const text = value === null || value === undefined ? "" : String(value);
  const required = def.required;
  switch (def.type) {
    case "textarea":
      return <textarea rows={3} value={text} required={required} disabled={disabled} onChange={(event) => onChange(event.target.value)} />;
    case "number":
      return <NumberInput value={text} required={required} disabled={disabled} onChange={onChange} />;
    case "date":
      return <DateInput aria-label={def.label} value={text} required={required} disabled={disabled} onChange={(event) => onChange(event.target.value)} />;
    case "boolean":
      return <Select aria-label={def.label} value={text} required={required} disabled={disabled}
        onChange={(event) => onChange(event.target.value === "" ? null : event.target.value === "true")}>
        <option value="">Pilih</option><option value="true">Ya</option><option value="false">Tidak</option>
      </Select>;
    case "select":
      return <Select aria-label={def.label} value={text} required={required} disabled={disabled} onChange={(event) => onChange(event.target.value)}>
        <option value="">Pilih</option>
        {text && !def.options.includes(text) && <option value={text}>{text}</option>}
        {def.options.map((option) => <option key={option} value={option}>{option}</option>)}
      </Select>;
    case "multiselect": {
      const picked = Array.isArray(value) ? value as string[] : [];
      return <div className="form-choices" role="group" aria-label={def.label}>
        {def.options.map((option) => <label key={option} className="form-choice">
          <input type="checkbox" checked={picked.includes(option)} disabled={disabled}
            onChange={(event) => onChange(event.target.checked ? [...picked, option] : picked.filter((entry) => entry !== option))} />
          {option}
        </label>)}
      </div>;
    }
    case "link":
      return <LinkSelect def={def} value={text} label={linkLabel} required={required} disabled={disabled} onChange={onChange} />;
    default:
      return <input value={text} required={required} disabled={disabled} onChange={(event) => onChange(event.target.value)} />;
  }
}

export function CustomFields({ state, disabled }: { state: CustomState; disabled?: boolean }) {
  if (state.error) return <p className="form-message" role="alert">Isian tambahan gagal dimuat: {state.error}</p>;
  if (!state.defs.length) return null;
  return <div className="form-fields" style={{ padding: 0, marginTop: 12 }}>
    {state.defs.map((def) => <div key={def.id} className={`form-field ${def.type === "textarea" ? "wide" : ""}`}>
      <span>{def.label}{def.required ? " *" : ""}</span>
      <CustomControl def={def} value={state.values[def.key]} linkLabel={state.linkLabels[def.key]} disabled={disabled}
        onChange={(next) => state.set(def.key, next)} />
    </div>)}
  </div>;
}

export function CustomFieldsView({ state }: { state: CustomState }) {
  if (!state.defs.length) return null;
  return <dl className="detail-grid document-fields">
    {state.defs.map((def) => <div key={def.id}><dt>{def.label}</dt><dd>{customText(def, state.values[def.key], state.linkLabels[def.key])}</dd></div>)}
  </dl>;
}

/** Apakah entitas punya field tambahan aktif; dipakai agar form tidak berubah bila belum ada. */
export function useHasCustomFields(entity: CustomEntity): boolean {
  return useCustomFields(entity).defs.length > 0;
}

/** Untuk form berbasis FormData: menaruh nilai sebagai JSON pada input tersembunyi "custom". */
export function CustomFieldsInput({ entity, id, disabled }: { entity: CustomEntity; id?: string; disabled?: boolean }) {
  const state = useCustomFields(entity, id);
  return <>
    <CustomFields state={state} disabled={disabled} />
    {state.payload && <input type="hidden" name="custom" value={JSON.stringify(state.payload)} />}
  </>;
}

/** Mengubah nilai "custom" hasil readFormValues menjadi objek pada badan permintaan. */
export function withCustomValues(values: Record<string, unknown>): Record<string, unknown> {
  const { custom, ...rest } = values;
  return typeof custom === "string" && custom ? { ...rest, custom: JSON.parse(custom) as Values } : rest;
}

// Sel daftar meminta nilai satu per satu; permintaannya digabung per giliran render.
const waiting = new Map<CustomEntity, Map<string, ((value: Stored | undefined) => void)[]>>();

function requestValues(entity: CustomEntity, id: string, done: (value: Stored | undefined) => void) {
  let batch = waiting.get(entity);
  if (!batch) {
    const next = new Map<string, ((value: Stored | undefined) => void)[]>();
    waiting.set(entity, batch = next);
    window.setTimeout(() => {
      waiting.delete(entity);
      api<{ data: Record<string, Stored> }>(`/custom-values/${entity}?ids=${[...next.keys()].map(encodeURIComponent).join(",")}`)
        .then(({ data }) => next.forEach((callbacks, key) => callbacks.forEach((callback) => callback(data[key]))))
        .catch(() => next.forEach((callbacks) => callbacks.forEach((callback) => callback(undefined))));
    }, 0);
  }
  batch.set(id, [...(batch.get(id) ?? []), done]);
}

function CustomCell({ def, id }: { def: CustomDef; id: string }) {
  const [stored, setStored] = useState<Stored>();
  useEffect(() => {
    let alive = true;
    requestValues(def.entity, id, (value) => { if (alive) setStored(value); });
    return () => { alive = false; };
  }, [def.entity, id]);
  return <>{customText(def, stored?.custom[def.key], stored?.linkLabels[def.key])}</>;
}

/** Kolom daftar untuk field yang ditandai "Tampil di daftar". */
export function useCustomColumns(entity: CustomEntity) {
  const { defs } = useCustomFields(entity);
  return defs.filter((def) => def.showInList).map((def) => ({
    key: `custom.${def.key}`,
    label: def.label,
    render: (row: { id: string }) => <CustomCell def={def} id={row.id} />,
  }));
}
