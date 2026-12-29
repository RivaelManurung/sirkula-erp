"use client";

import { Dialog } from "@/components/dialog";
import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import Link from "next/link";
import { useFormHistory } from "./use-form-history";
import { DetailLayout } from "./detail-layout";
import { formatDecimal, groupTyping, idrInputError, parseIdrAmount } from "@/lib/decimal";
import type { Option } from "./filter-bar";
import { Select } from "@/components/select";
import { MonthInput } from "./month-input";
import { DateInput } from "@/components/date-input";
import { confirmDialog, guardLink } from "@/lib/confirm";

export type Field = {
  name: string;
  section?: string;
  label: string;
  kind?: "text" | "email" | "password" | "url" | "date" | "month" | "integer" | "decimal" | "textarea" | "check" | "select" | "multi";
  required?: boolean;
  value?: string | number | boolean | string[] | null;
  options?: Option[];
  hint?: string;
  min?: number;
  max?: number;
  render?: () => ReactNode;
};

export function DocumentForm({ title, description, fields, size, submitLabel = "Simpan", fullHref, page = false, pageList, fullPage, onClose, onSave, onReload, renderErrorDetails }: {
  page?: boolean;
  fullPage?: boolean;
  pageList?: { label: string; href: string };
  size?: "default" | "wide" | "full";
  fullHref?: string;
  title: string;
  description?: string;
  fields: Field[];
  submitLabel?: string;
  onClose: () => void;
  onSave: (values: Record<string, unknown>) => Promise<void>;
  onReload?: () => void;
  renderErrorDetails?: (details: unknown) => ReactNode;
}) {
  const form = useRef<HTMLFormElement>(null);
  const skipBackRef = useRef(false);
  const formId = useId();
  const sections = Array.from(new Set(fields.map((field) => field.section ?? "Informasi utama")));
  const [activeSection, setActiveSection] = useState(sections[0]);
  const [dirty, setDirty] = useState(false);
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");
  const [errorDetails, setErrorDetails] = useState<unknown>();
  const [conflict, setConflict] = useState(false);

  async function close() {
    if (!busy && (!dirty || await confirmDialog("Buang perubahan yang belum disimpan?"))) onClose();
  }

  useFormHistory(formId, !fullPage || dirty || busy, busy, dirty, onClose, skipBackRef);

  useEffect(() => {
    function keyboard(event: KeyboardEvent) {
      if ((event.metaKey || event.ctrlKey) && event.key.toLowerCase() === "s") {
        event.preventDefault();
        if (!busy) form.current?.requestSubmit();
      }
    }
    function beforeUnload(event: BeforeUnloadEvent) {
      if (dirty) event.preventDefault();
    }
    window.addEventListener("keydown", keyboard);
    window.addEventListener("beforeunload", beforeUnload);
    return () => {
      window.removeEventListener("keydown", keyboard);
      window.removeEventListener("beforeunload", beforeUnload);
    };
  }, [busy, dirty]);


  const pageForm = page && pageList;
  const buttons = <>{dirty && <span className="badge warn">Belum disimpan</span>}
    <button type="button" className="button outline" disabled={busy} onClick={close}>Batal</button>
    <button type="submit" form={formId} className="button primary" disabled={busy}>{busy ? "Memproses…" : submitLabel}</button>
  </>;
  const content = <form id={formId} ref={form} onChange={() => setDirty(true)} onInvalidCapture={(event) => {
      const control = event.target;
      if (!(control instanceof HTMLInputElement || control instanceof HTMLTextAreaElement || control instanceof HTMLSelectElement)) return;
      event.preventDefault();
      const section = control.closest<HTMLElement>("[data-form-section]")?.dataset.formSection;
      if (page && section) setActiveSection(section);
      const label = fields.find((entry) => entry.name === control.name)?.label || control.getAttribute("aria-label") || control.labels?.[0]?.textContent?.trim();
      const message = control.validity.valueMissing ? "wajib diisi." : control.validity.typeMismatch
        ? "format isian belum benar." : control.validity.customError ? control.validationMessage : "periksa nilai yang dimasukkan.";
      setError(`${label ? label.replace(/\s*\*$/, "") + " " : ""}${message}`);
    }} onSubmit={async (event) => {
      event.preventDefault();
      if (busy) return;
      setBusy(true);
      setError("");
      try {
        await onSave(readFormValues(event.currentTarget, fields));
      } catch (failure) {
        const problem = failure as Error & { status?: number; details?: unknown };
        setErrorDetails(problem.details);
        setError(problem.message);
        setConflict(problem.status === 409 && !!onReload);
        setBusy(false);
      }
    }}>
      {page && sections.length > 1 && <div className="tabs doc-tabs" role="tablist" aria-label="Bagian formulir">
        {sections.map((section) => <button key={section} type="button" role="tab" aria-selected={activeSection === section}
          onClick={() => setActiveSection(section)}>{section === "Informasi utama" ? "Rincian" : section}</button>)}
      </div>}
      <div className="form-fields">
        {error && <div className="form-message" role="alert">{error}
          {conflict && <div><button type="button" className="button" onClick={onReload}>Muat ulang data</button></div>}
        </div>}
        {error && renderErrorDetails?.(errorDetails)}
        {sections.map((section) => <fieldset key={section} data-form-section={section} hidden={page && activeSection !== section} className="form-group wide">
          <legend className={sections.length > 1 ? undefined : "sr-only"}>{section}</legend>
          <div className="form-fields"><FormFields fields={fields.filter((field) => (field.section ?? "Informasi utama") === section)} onChange={() => setDirty(true)} /></div>
        </fieldset>)}
      </div>
      {!pageForm && <footer className="form-footer">
        {fullHref && <Link replace className="button form-full-link" href={fullHref} onClick={(event) => {
          if (busy) {
            event.preventDefault();
            return;
          }
          if (dirty && guardLink(event, event.currentTarget, "Buka form lengkap dan buang perubahan di modal?")) return;
          skipBackRef.current = true;
        }}>Buka form lengkap</Link>}
        {buttons}
      </footer>}
    </form>;

  return pageForm
    ? <DetailLayout list={pageList} title={title} editing onBack={close} primary={buttons}>
      <div className="document-content document-form-page">{description && <p className="muted">{description}</p>}{content}</div>
    </DetailLayout>
    : <Dialog title={title} description={description} size={size === "default" ? undefined : size ?? (fields.some((field) => field.render) ? "full" : undefined)} inline={page} onClose={close} busy={busy} skipBackRef={skipBackRef}>{content}</Dialog>;
}

export function readFormValues(form: HTMLFormElement, fields: Field[]): Record<string, unknown> {
  const values = new FormData(form);
  return Object.fromEntries(fields.map((field) => {
    const value = String(values.get(field.name) ?? "");
    switch (field.kind) {
      case "check": return [field.name, values.has(field.name)];
      case "integer": return [field.name, value ? Number.parseInt(value, 10) : undefined];
      case "decimal": {
        if (!value.trim() && !field.required) return [field.name, ""];
        const parsed = parseIdrAmount(value);
        if (parsed === null) throw new Error(`${field.label}. ${idrInputError}`);
        return [field.name, parsed];
      }
      case "multi": return [field.name, values.getAll(field.name)];
      case "password": return [field.name, value];
      default: return [field.name, value.trim()];
    }
  }));
}

function DecimalField({ name, label, value, required, hint }: {
  name: string;
  label: string;
  value: string;
  required?: boolean;
  hint?: string;
}) {
  const noteId = useId();
  const [error, setError] = useState("");
  function validate(input: HTMLInputElement) {
    const invalid = input.value !== "" && parseIdrAmount(input.value) === null;
    input.setCustomValidity(invalid ? idrInputError : "");
    setError(invalid ? idrInputError : "");
    return invalid;
  }
  return <label className="form-field">
    <span>{label}{required && " *"}</span>
    <input name={name} inputMode="decimal" required={required} defaultValue={formatDecimal(value)}
      aria-describedby={error || hint ? noteId : undefined} aria-invalid={!!error}
      onChange={(event) => { groupTyping(event.currentTarget, event.nativeEvent); validate(event.currentTarget); }}
      onInvalid={() => setError(required ? "Isi nominal yang valid." : idrInputError)}
      onBlur={(event) => {
        const input = event.currentTarget;
        const amount = parseIdrAmount(input.value);
        if (amount !== null) input.value = formatDecimal(amount);
      }} />
    {(error || hint) && <span id={noteId} className={error ? "form-note field-error" : "form-note"}>{error || hint}</span>}
  </label>;
}

export function FormFields({ fields, onChange }: { fields: Field[]; onChange?: () => void }) {
  return <>{fields.map(({ name, label, kind, value, options, required, hint, min, max, render }) => {
    if (render) return <div className="wide" key={name}>{render()}</div>;
    const text = value === null || value === undefined ? "" : String(value);
    if (kind === "decimal") return <DecimalField key={name} name={name} label={label}
      value={text} required={required} hint={hint} />;
    if (kind === "multi") return <div key={name} className="form-field wide" role="group" aria-label={label}>
      <span>{label}</span>
      <div className="form-choices">
        {options?.length ? options.map((item) => <label key={item.value} className="form-choice">
          <input type="checkbox" name={name} value={item.value} defaultChecked={Array.isArray(value) && value.includes(item.value)} />
          {item.label}
        </label>) : <span className="muted">Tidak ada pilihan tersedia.</span>}
      </div>
    </div>;
    return <label key={name} className={`form-field ${kind === "textarea" ? "wide" : ""}`}>
      <span>{label}{required && " *"}</span>
      {kind === "textarea" ? <textarea name={name} defaultValue={text} required={required} rows={3} />
        : kind === "check" ? <input name={name} type="checkbox" defaultChecked={value === true} />
        : kind === "select" ? <Select name={name} required={required} defaultValue={text}>
          <option value="">Pilih {label.toLocaleLowerCase("id")}</option>
          {options?.map((item) => <option value={item.value} key={item.value}>{item.label}</option>)}
        </Select> : kind === "month" ? <MonthInput name={name} required={required} defaultValue={text} />
        : kind === "date" ? <DateInput name={name} required={required} defaultValue={text} />
        : <input name={name} type={kind === "integer" ? "number" : kind ?? "text"}
          min={min} max={max}
          autoComplete={kind === "password" ? "new-password" : undefined}
          defaultValue={text} maxLength={kind === "integer" ? undefined : max} required={required} />}
      {hint && <span className="form-note">{hint}</span>}
    </label>;
  })}</>;
}
