"use client";

import { useEffect, useState } from "react";
import { Download } from "lucide-react";
import { api, has } from "@/lib/api";
import { downloadFile, exports, type ExportEntity, type ExportScope, type FileFormat, type TransferColumn } from "@/lib/data-transfer";
import { useSession } from "./session";
import { Select } from "./select";
import { FileFormatInput, TransferColumns } from "./transfer-options";

export function ExportButton({ entity, filters, advancedFilters }: { entity: ExportEntity; filters?: URLSearchParams; advancedFilters?: boolean }) {
  const user = useSession();
  const [open, setOpen] = useState(false);
  if (!has(user, exports[entity].permission)) return null;
  return <>
    <button type="button" className="button outline" onClick={() => setOpen(true)}><Download /> Ekspor</button>
    {open && <ExportDialog entity={entity} filters={filters} advancedFilters={advancedFilters} onClose={() => setOpen(false)} />}
  </>;
}

function ExportDialog({ entity, filters, onClose, advancedFilters }: { entity: ExportEntity; filters?: URLSearchParams; advancedFilters?: boolean; onClose: () => void }) {
  const [format, setFormat] = useState<FileFormat>("csv");
  const allowedFilters = new URLSearchParams();
  for (const key of exports[entity].filters) {
    const value = filters?.get(key);
    if (value) allowedFilters.set(key, value);
  }
  if (entity === "parties") {
    const kind = filters?.get("kind");
    if (kind === "customer") allowedFilters.set("isCustomer", "true");
    if (kind === "supplier") allowedFilters.set("isSupplier", "true");
  }
  const [scope, setScope] = useState<ExportScope>(allowedFilters.size && !advancedFilters ? "filtered" : "all");
  const [metadata, setMetadata] = useState<{ label: string; columns: TransferColumn[] }>();
  const [selected, setSelected] = useState<string[]>([]);
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const path = `/exports/${entity}`;

  useEffect(() => {
    const controller = new AbortController();
    api<{ data: NonNullable<typeof metadata> }>(`${path}/columns`, { signal: controller.signal })
      .then(({ data }) => {
        if (controller.signal.aborted) return;
        setMetadata(data);
        setSelected(data.columns.map((column) => column.key));
      })
      .catch((err: Error) => { if (!controller.signal.aborted) setError(err.message); });
    return () => controller.abort();
  }, [path]);

  return <dialog className="dialog" aria-label="Ekspor data"
    ref={(node) => { if (node && !node.open) node.showModal(); }}
    onCancel={(event) => { event.preventDefault(); if (!busy) onClose(); }}>
    <form onSubmit={async (event) => {
      event.preventDefault();
      if (!metadata || !selected.length || busy) return;
      const query = scope === "filtered" ? allowedFilters : new URLSearchParams();
      query.set("format", format);
      query.set("scope", scope);
      query.set("columns", metadata.columns.filter((column) => selected.includes(column.key)).map((column) => column.key).join(","));
      setBusy(true);
      setError("");
      try {
        await downloadFile(`${path}?${query}`, `${entity}.${format}`);
        onClose();
      } catch (err) {
        setError((err as Error).message);
        setBusy(false);
      }
    }}>
      <div className="form-header"><h2>{metadata ? `Ekspor ${metadata.label}` : "Ekspor data"}</h2></div>
      {error && <p className="form-message" role="alert">{error}</p>}
      {!metadata && !error && <p className="form-message" role="status">Memuat kolom…</p>}
      {metadata && <div className="form-fields">
        {advancedFilters && <p className="muted wide">Gunakan Unduh CSV halaman ini untuk menyertakan filter operator.</p>}
        <FileFormatInput value={format} onChange={setFormat} />
        <label className="form-field"><span>Isi berkas</span>
          <Select value={scope} onChange={(event) => setScope(event.target.value as ExportScope)}>
            <option value="all">Semua data</option>
            {!advancedFilters && <option value="filtered">Sesuai filter di layar</option>}
            <option value="template">Templat kosong</option>
          </Select>
        </label>
        <TransferColumns columns={metadata.columns} selected={selected} onChange={setSelected} />
      </div>}
      <div className="form-footer">
        <button type="button" className="button" disabled={busy} onClick={onClose}>Tutup</button>
        <button type="submit" className="button primary" disabled={busy || !selected.length}>{busy ? "Mengunduh…" : "Unduh"}</button>
      </div>
    </form>
  </dialog>;
}
