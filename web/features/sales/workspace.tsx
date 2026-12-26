"use client";

import Link from "next/link";
import { useRouter } from "next/navigation";
import { ArrowLeft, CircleAlert, Plus, Printer, ShieldAlert, Trash2 } from "lucide-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { DocumentForm, type Field } from "@/components/document-form";
import { PageHeader } from "@/components/page-header";
import { useSession } from "@/components/session";
import { DataTable, EmptyState, Status } from "@/components/table";
import { api, ApiError, has } from "@/lib/api";
import { formatDecimal, parseIdrAmount, parseIdrQty } from "@/lib/decimal";
import {
  isZeroDecimal,
  salesChainTypeToHref,
  salesDocRouteMap,
  salesSlugToChainType,
  salesStatusLabels,
} from "@/lib/sales";
import { reason as reasonField } from "@/lib/screen-fields";
import {
  loadSalesOpts,
  salesDocConfigs,
  salesDocPerms,
  type Dict,
  type Row,
  type SalesCtx,
  type SalesDocAction,
  type SalesDocConfig,
  type SalesOpts,
} from "./model";
import "@/components/document-page.css";
import { Select } from "@/components/select";

function emptyHeader(cfg: SalesDocConfig, o: SalesOpts, ctx: SalesCtx): Dict {
  const out: Dict = {};
  for (const f of cfg.header(o, ctx)) {
    out[f.name] = typeof f.value === "string" ? f.value : "";
  }
  return out;
}

function DecimalInput({
  value,
  onChange,
  qty = false,
  label,
}: {
  value: string;
  onChange: (v: string) => void;
  qty?: boolean;
  label?: string;
}) {
  const parse = (t: string) => (qty ? parseIdrQty(t, 6) : parseIdrAmount(t));
  const [text, setText] = useState(() => (value ? formatDecimal(value) : ""));
  const [bad, setBad] = useState(false);

  useEffect(() => {
    setText((t) => {
      if (t === "") return value ? formatDecimal(value) : "";
      const parsed = parse(t);
      if (parsed !== null && parsed === value) return t;
      if (parsed === null && t === value) return t;
      return value ? formatDecimal(value) : "";
    });
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [value]);

  return (
    <input
      aria-label={label}
      inputMode="decimal"
      aria-invalid={bad || undefined}
      value={text}
      onChange={(e) => {
        const t = e.target.value;
        setText(t);
        if (t.trim() === "") {
          setBad(false);
          onChange("");
          return;
        }
        const parsed = parse(t);
        if (parsed === null) {
          setBad(true);
          onChange(t);
        } else {
          setBad(false);
          onChange(parsed);
        }
      }}
      onBlur={() => {
        const parsed = parse(text);
        if (parsed !== null) {
          onChange(parsed);
          setText(formatDecimal(parsed));
        } else if (text.trim() !== "") {
          setBad(true);
        }
      }}
    />
  );
}

function HeaderInputs({
  fields,
  values,
  onChange,
}: {
  fields: Field[];
  values: Dict;
  onChange: (next: Dict) => void;
}) {
  return (
    <div className="form-fields">
      {fields.map((f) => {
        const val = values[f.name] ?? "";
        const set = (v: string) => onChange({ ...values, [f.name]: v });
        if (f.kind === "check") {
          return (
            <label key={f.name} className="form-field form-check">
              <input
                type="checkbox"
                checked={val === "true"}
                onChange={(e) => set(e.target.checked ? "true" : "false")}
              />
              <span>{f.label}</span>
            </label>
          );
        }
        return (
          <label key={f.name} className={`form-field ${f.kind === "textarea" ? "wide" : ""}`}>
            <span>
              {f.label}
              {f.required ? " *" : ""}
            </span>
            {f.kind === "textarea" ? (
              <textarea value={val} onChange={(e) => set(e.target.value)} rows={2} />
            ) : f.kind === "select" ? (
              <Select value={val} onChange={(e) => set(e.target.value)}>
                <option value="">Pilih {f.label.toLocaleLowerCase("id")}</option>
                {(f.options ?? []).map((opt) => (
                  <option key={opt.value} value={opt.value}>
                    {opt.label}
                  </option>
                ))}
              </Select>
            ) : f.kind === "decimal" ? (
              <DecimalInput value={val} onChange={set} label={f.label} />
            ) : (
              <input
                type={f.kind === "date" ? "date" : "text"}
                value={val}
                onChange={(e) => set(e.target.value)}
              />
            )}
          </label>
        );
      })}
    </div>
  );
}

export function SalesDocPage({ slug, id }: { slug: string; id?: string }) {
  const user = useSession();
  const apiSlug = salesDocRouteMap[slug] ?? slug;
  const cfg = salesDocConfigs[apiSlug];
  const perms = cfg ? salesDocPerms[cfg.slug] : undefined;
  const canView = !!perms && has(user, perms.view);
  if (!cfg || !perms || !canView) {
    return (
      <>
        <PageHeader title="Penjualan" />
        <EmptyState
          icon={ShieldAlert}
          title="Akses ditolak"
          description="Akun Anda tidak memiliki hak untuk membuka halaman ini."
          action={
            <Link className="button" href="/">
              Kembali ke beranda
            </Link>
          }
        />
      </>
    );
  }
  return <SalesWorkspace key={(id ?? "new") + cfg.slug} cfg={cfg} id={id} />;
}

function rowFromDocLine(line: Row): Dict {
  const allocs = Array.isArray(line.allocations) ? (line.allocations as Row[]) : [];
  const firstAlloc = allocs[0] ?? {};
  const out: Dict = {};
  for (const [k, v] of Object.entries(line)) {
    if (v === null || v === undefined) out[k] = "";
    else if (typeof v === "string" || typeof v === "number" || typeof v === "boolean") out[k] = String(v);
  }
  if (!out.batchNo && firstAlloc.batchNo) out.batchNo = String(firstAlloc.batchNo);
  if (!out.serialNo && firstAlloc.serialNo) out.serialNo = String(firstAlloc.serialNo);
  if (!out.overrideReason && firstAlloc.overrideReason) out.overrideReason = String(firstAlloc.overrideReason);
  return out;
}

function SalesWorkspace({ cfg, id }: { cfg: SalesDocConfig; id?: string }) {
  const router = useRouter();
  const user = useSession();
  const perms = salesDocPerms[cfg.slug];
  const canCost = has(user, ["costing:view"]);
  const [opts, setOpts] = useState<SalesOpts>();
  const [doc, setDoc] = useState<Row>();
  const [header, setHeader] = useState<Dict>({});
  const [rows, setRows] = useState<Dict[]>([]);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const [saving, setSaving] = useState(false);
  const [editing, setEditing] = useState(!id);
  const [ready, setReady] = useState(false);
  const [activeAction, setActiveAction] = useState<SalesDocAction>();
  const [reasonAction, setReasonAction] = useState<"cancel">();
  const [reviseOpen, setReviseOpen] = useState(false);
  const [releaseOpen, setReleaseOpen] = useState(false);
  const [exposure, setExposure] = useState<Row>();
  const [chain, setChain] = useState<Row[]>([]);
  const [history, setHistory] = useState<Row[]>([]);
  const [orderLines, setOrderLines] = useState<SalesCtx["orderLines"]>([]);
  const [deliveryLines, setDeliveryLines] = useState<SalesCtx["deliveryLines"]>([]);
  const readyRef = useRef(false);
  const creating = !id;

  const ctx = useMemo<SalesCtx>(() => {
    const addresses = opts && header.customerId ? opts.addressesByParty[header.customerId] ?? [] : [];
    return { orderLines, deliveryLines, invoiceLines: [], addresses };
  }, [opts, header.customerId, orderLines, deliveryLines]);

  useEffect(() => {
    loadSalesOpts(user.branches)
      .then(setOpts)
      .catch((e: unknown) => setProblem(e instanceof Error ? e.message : "Gagal memuat data master."));
  }, [user.branches]);

  useEffect(() => {
    if (!opts) return;
    if (creating) {
      if (!readyRef.current) {
        readyRef.current = true;
        setHeader(emptyHeader(cfg, opts, ctx));
        setRows(cfg.columns.length ? [{}] : []);
        setReady(true);
      }
      return;
    }
    let alive = true;
    api<{ data: Row }>(`${cfg.apiBase}/${encodeURIComponent(id!)}`)
      .then((res) => {
        if (!alive) return;
        const d = res.data;
        setDoc(d);
        const h: Dict = {};
        for (const [k, v] of Object.entries(d)) {
          if (v === null || v === undefined) h[k] = "";
          else if (typeof v === "string" || typeof v === "number" || typeof v === "boolean") h[k] = String(v);
        }
        setHeader(h);
        const docLines = Array.isArray(d.lines) ? (d.lines as Row[]) : [];
        setRows(docLines.map(rowFromDocLine));
        setEditing(d.status === "draft");
        setReady(true);
      })
      .catch((e: unknown) => {
        if (!alive) return;
        setProblem(e instanceof Error ? e.message : "Gagal memuat dokumen.");
        setReady(true);
      });
    return () => {
      alive = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [opts, cfg.apiBase, id, creating]);

  // Load document chain & history for existing documents.
  useEffect(() => {
    if (!id) return;
    const chainType = salesSlugToChainType(cfg.slug);
    if (chainType) {
      api<{ data: Row[] }>(`/document-chain/${encodeURIComponent(chainType)}/${encodeURIComponent(id)}`)
        .then((r) => setChain(Array.isArray(r.data) ? r.data : []))
        .catch(() => setChain([]));
      api<{ data: Row[] }>(`/history/${encodeURIComponent(chainType)}/${encodeURIComponent(id)}`)
        .then((r) => setHistory(Array.isArray(r.data) ? r.data : []))
        .catch(() => setHistory([]));
    }
  }, [id, cfg.slug, doc?.version, doc?.status]);

  // Load credit exposure on Sales Orders.
  useEffect(() => {
    if (cfg.slug !== "sales-orders" || !header.customerId) {
      setExposure(undefined);
      return;
    }
    const params = new URLSearchParams();
    if (id) params.set("excludeOrderId", id);
    if (header.branchId) params.set("branchId", header.branchId);
    api<{ data: Row }>(`/customers/${encodeURIComponent(header.customerId)}/credit-exposure?${params.toString()}`)
      .then((r) => setExposure(r.data))
      .catch(() => setExposure(undefined));
  }, [cfg.slug, header.customerId, header.branchId, id]);

  // Load source SO lines for delivery notes.
  useEffect(() => {
    if (cfg.slug !== "delivery-notes" || !header.salesOrderId) {
      setOrderLines([]);
      return;
    }
    api<{ data: Row }>(`/sales-orders/${encodeURIComponent(header.salesOrderId)}`)
      .then((r) => {
        const lines = Array.isArray(r.data.lines) ? (r.data.lines as Row[]) : [];
        setOrderLines(
          lines.map((l) => ({
            id: String(l.id ?? ""),
            itemId: String(l.itemId ?? ""),
            uomId: String(l.uomId ?? ""),
            warehouseId: String(l.warehouseId ?? ""),
            label: `${String(l.itemName ?? l.itemId)} (sisa ${String(l.remainingQty ?? l.qty ?? "0")})`,
            remaining: String(l.remainingQty ?? l.qty ?? "0"),
          })),
        );
      })
      .catch(() => setOrderLines([]));
  }, [cfg.slug, header.salesOrderId]);

  // Load source DN lines for sales returns.
  useEffect(() => {
    if (cfg.slug !== "sales-returns" || !header.deliveryNoteId) {
      setDeliveryLines([]);
      return;
    }
    api<{ data: Row }>(`/delivery-notes/${encodeURIComponent(header.deliveryNoteId)}`)
      .then((r) => {
        const lines = Array.isArray(r.data.lines) ? (r.data.lines as Row[]) : [];
        setDeliveryLines(
          lines.map((l) => ({
            id: String(l.id ?? ""),
            itemId: String(l.itemId ?? ""),
            uomId: String(l.uomId ?? ""),
            label: `${String(l.itemName ?? l.itemId)} (kirim ${String(l.qty ?? "0")})`,
            remaining: String(l.qty ?? "0"),
          })),
        );
      })
      .catch(() => setDeliveryLines([]));
  }, [cfg.slug, header.deliveryNoteId]);

  async function reload(msg?: string) {
    if (!id) return;
    const res = await api<{ data: Row }>(`${cfg.apiBase}/${encodeURIComponent(id)}`);
    setDoc(res.data);
    setEditing(res.data.status === "draft");
    if (msg) setNotice(msg);
  }

  async function saveDraft() {
    if (!opts) return;
    setProblem("");
    setNotice("");
    setSaving(true);
    try {
      const baseBody = cfg.buildBody ? cfg.buildBody(header, opts) : { ...header };
      const body: Record<string, unknown> = { ...baseBody };
      if (cfg.columns.length && cfg.lineToApi) {
        body.lines = rows
          .filter((r) => Object.values(r).some((v) => String(v ?? "").trim() !== ""))
          .map((r) => cfg.lineToApi!(r, opts, header, ctx));
      }
      if (!creating && doc?.version !== undefined) {
        body.version = Number(doc.version);
      }
      const res = creating
        ? await api<{ data: Row }>(cfg.apiBase, { method: "POST", body: JSON.stringify(body) })
        : await api<{ data: Row }>(`${cfg.apiBase}/${encodeURIComponent(id!)}`, {
            method: "PUT",
            body: JSON.stringify(body),
          });
      if (creating && res.data?.id) {
        router.replace(`/sales/${cfg.route}/${encodeURIComponent(String(res.data.id))}`);
      } else {
        setDoc(res.data);
        setNotice("Draft tersimpan.");
      }
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal menyimpan dokumen.");
    } finally {
      setSaving(false);
    }
  }

  async function transition(path: string, body: unknown, idempotent = false, msg = "Berhasil diperbarui.") {
    if (!id) return;
    setProblem("");
    setNotice("");
    setSaving(true);
    try {
      const headers: Record<string, string> = {};
      if (idempotent) {
        headers["Idempotency-Key"] = `${cfg.slug}-${id}-${path}-${Date.now()}`;
      }
      const res = await api<{ data: Row }>(`${cfg.apiBase}/${encodeURIComponent(id)}${path}`, {
        method: "POST",
        headers,
        body: JSON.stringify(body),
      });
      if (path === "/copy" || path === "/to-order") {
        const nextId = String(res.data?.id ?? "");
        if (nextId) {
          const targetRoute = path === "/to-order" ? "orders" : cfg.route;
          router.push(`/sales/${targetRoute}/${encodeURIComponent(nextId)}`);
          return;
        }
      }
      if (res.data) setDoc(res.data);
      setEditing(res.data?.status === "draft");
      setNotice(msg);
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Aksi gagal.");
    } finally {
      setSaving(false);
    }
  }

  async function resolveLinePrice(idx: number, row: Dict) {
    if (!header.customerId || !row.itemId) return;
    const params = new URLSearchParams({
      customerId: header.customerId,
      itemId: row.itemId,
      uomId: row.uomId || "",
      qty: row.qty || "1",
      date: header.docDate || new Date().toISOString().slice(0, 10),
    });
    try {
      const res = await api<{ data: { unitPrice?: string } }>(`/price-lists/resolve?${params.toString()}`);
      if (res.data?.unitPrice) {
        setRows((prev) => prev.map((r, i) => (i === idx ? { ...r, unitPrice: String(res.data.unitPrice) } : r)));
      }
    } catch {
      // No matching price list; leave user price unchanged.
    }
  }

  async function suggestFefo(idx: number, row: Dict) {
    if (!row.itemId || !row.warehouseId) {
      setProblem("Pilih barang dan gudang terlebih dahulu untuk saran FEFO.");
      return;
    }
    const params = new URLSearchParams({
      itemId: row.itemId,
      warehouseId: row.warehouseId,
      qty: row.qty || "1",
      postingDate: header.postingDate || new Date().toISOString().slice(0, 10),
      customerId: header.customerId || "",
    });
    try {
      const res = await api<{ data: Row[] }>(`/delivery-notes/suggest-batches?${params.toString()}`);
      const first = Array.isArray(res.data) ? res.data[0] : undefined;
      if (first?.batchNo) {
        setRows((prev) =>
          prev.map((r, i) => (i === idx ? { ...r, batchNo: String(first.batchNo) } : r)),
        );
        setNotice(`Batch FEFO dipilih: ${String(first.batchNo)}.`);
      } else {
        setNotice("Tidak ada batch tersedia yang memenuhi syarat FEFO / sisa umur.");
      }
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal memuat saran FEFO.");
    }
  }

  if (!opts || !ready) {
    return (
      <>
        <PageHeader title={cfg.title} />
        <p className="notice" role="status">
          Memuat dokumen…
        </p>
      </>
    );
  }

  const status = String(doc?.status ?? "draft");
  const version = Number(doc?.version ?? 1);
  const docLines = Array.isArray(doc?.lines) ? (doc.lines as Row[]) : [];
  const docNumber = String(doc?.number ?? (creating ? `${cfg.title} baru` : id));
  const canCreate = has(user, [perms.create]);
  const canPost = has(user, [perms.post]);
  const canCancel = has(user, [perms.cancel]);
  const extraActions = doc && cfg.actions ? cfg.actions(doc, opts) : [];

  return (
    <>
      <div className="doc-header">
        <div className="doc-header-left">
          <Link href={cfg.listPath} className="doc-back" aria-label="Kembali ke daftar">
            <ArrowLeft size={16} />
            <span>{cfg.title}</span>
          </Link>
          <span className="doc-title">{docNumber}</span>
          {doc && (
            <Status
              tone={
                status === "posted"
                  ? "good"
                  : status === "cancelled"
                    ? "bad"
                    : status === "pending_approval" || status === "approved"
                      ? "warn"
                      : undefined
              }
            >
              {salesStatusLabels[status] ?? status}
            </Status>
          )}
        </div>
        <div className="doc-header-right">
          {id && cfg.print && (
            <a
              className="button"
              href={`/api${cfg.print.replace(":id", encodeURIComponent(id))}`}
              target="_blank"
              rel="noreferrer"
            >
              <Printer size={14} /> Cetak
            </a>
          )}
          {id && cfg.proforma && (
            <a
              className="button"
              href={`/api/sales-orders/${encodeURIComponent(id)}/proforma`}
              target="_blank"
              rel="noreferrer"
            >
              Proforma
            </a>
          )}
          {(creating || (editing && status === "draft")) && canCreate && (
            <button type="button" className="button primary" disabled={saving} onClick={() => void saveDraft()}>
              {saving ? "Menyimpan…" : "Simpan"}
            </button>
          )}
          {!creating && status === "draft" && canCreate && (
            <button
              type="button"
              className="button"
              disabled={saving}
              onClick={() => void transition("/submit", { version }, false, "Dokumen diajukan.")}
            >
              Ajukan
            </button>
          )}
          {!creating && (status === "draft" || status === "approved") && canPost && (
            <button
              type="button"
              className="button primary"
              disabled={saving}
              onClick={() => void transition("/post", { version }, true, "Dokumen diposting.")}
            >
              Posting
            </button>
          )}
          {!creating && status === "posted" && canCancel && (
            <button type="button" className="button" disabled={saving} onClick={() => setReasonAction("cancel")}>
              Batalkan
            </button>
          )}
          {!creating && cfg.slug === "sales-orders" && status === "posted" && canCreate && (
            <>
              <button type="button" className="button" onClick={() => setReviseOpen(true)}>
                Revisi baris
              </button>
              <button type="button" className="button" onClick={() => setReleaseOpen(true)}>
                Lepas reservasi
              </button>
            </>
          )}
          {!creating &&
            extraActions.map((a) => (
              <button
                key={a.key}
                type="button"
                className="button"
                disabled={saving}
                onClick={() => {
                  if (a.needsReason || a.extraFields) setActiveAction(a);
                  else void transition(a.path, a.body ? a.body(doc!, {}, version) : { version }, a.idempotent);
                }}
              >
                {a.label}
              </button>
            ))}
        </div>
      </div>

      <div className="doc-body">
        {problem && (
          <div className="form-message" role="alert">
            <CircleAlert size={16} />
            <p>{problem}</p>
          </div>
        )}
        {notice && (
          <p className="notice" role="status">
            {notice}
          </p>
        )}

        {chain.length > 0 && (
          <div className="doc-chain" aria-label="Dokumen terkait">
            <strong>Terkait:</strong>{" "}
            {chain.map((c, idx) => {
              const href = salesChainTypeToHref(String(c.type ?? ""), String(c.id ?? ""));
              const label = `${String(c.relation || c.type)}: ${String(c.number || c.id)}`;
              return (
                <span key={`${String(c.type)}-${String(c.id)}-${idx}`} style={{ marginRight: 12 }}>
                  {href ? <Link href={href}>{label}</Link> : label}
                </span>
              );
            })}
          </div>
        )}

        {cfg.slug === "sales-orders" && exposure && (
          <div className={`notice ${exposure.blocked ? "form-message" : ""}`} style={{ marginBottom: 16 }}>
            <strong>Eksposur kredit:</strong> {formatDecimal(String(exposure.totalExposure ?? "0.00"))} / limit{" "}
            {formatDecimal(String(exposure.creditLimit ?? "0.00"))} · piutang{" "}
            {formatDecimal(String(exposure.arOutstanding ?? "0.00"))} · terkirim belum faktur{" "}
            {formatDecimal(String(exposure.deliveredNotInvoiced ?? "0.00"))} · uang muka{" "}
            {formatDecimal(String(exposure.unallocatedAdvances ?? "0.00"))}
            {exposure.blocked ? " — DITAHAN (butuh override beralasan)" : ""}
          </div>
        )}

        <HeaderInputs
          fields={cfg.header(opts, ctx)}
          values={header}
          onChange={editing ? setHeader : () => undefined}
        />

        {cfg.columns.length > 0 && (
          <section style={{ marginTop: 20 }}>
            <div style={{ display: "flex", justifyContent: "space-between", alignItems: "center", marginBottom: 8 }}>
              <h2 style={{ fontSize: 14, margin: 0 }}>Baris dokumen</h2>
              {editing && (
                <button type="button" className="button" onClick={() => setRows((prev) => [...prev, {}])}>
                  <Plus size={14} /> Tambah baris
                </button>
              )}
            </div>
            <div className="table-scroll">
              <table className="data-table">
                <thead>
                  <tr>
                    <th>#</th>
                    {cfg.columns.map((c) => (
                      <th key={c.key} style={{ minWidth: c.width }}>
                        {c.label}
                      </th>
                    ))}
                    {cfg.hasLineAllocations && editing && <th>FEFO</th>}
                    {editing && <th />}
                  </tr>
                </thead>
                <tbody>
                  {rows.map((r, idx) => (
                    <tr key={idx}>
                      <td>{idx + 1}</td>
                      {cfg.columns.map((c) => {
                        const val = r[c.key] ?? "";
                        const update = (v: string) =>
                          setRows((prev) => prev.map((row, i) => (i === idx ? { ...row, [c.key]: v } : row)));
                        if (c.kind === "item") {
                          return (
                            <td key={c.key}>
                              <Select
                                aria-label={c.label}
                                value={val}
                                disabled={!editing}
                                onChange={(e) => {
                                  const itemId = e.target.value;
                                  const item = opts.itemById[itemId];
                                  setRows((prev) =>
                                    prev.map((row, i) =>
                                      i === idx
                                        ? { ...row, itemId, uomId: row.uomId || item?.baseUomId || "" }
                                        : row,
                                    ),
                                  );
                                  if (itemId && (cfg.slug === "quotations" || cfg.slug === "sales-orders")) {
                                    void resolveLinePrice(idx, { ...r, itemId });
                                  }
                                }}
                              >
                                <option value="">Pilih barang</option>
                                {opts.items.map((it) => (
                                  <option key={it.id} value={it.id}>
                                    {it.code} — {it.name}
                                  </option>
                                ))}
                              </Select>
                            </td>
                          );
                        }
                        if (c.kind === "uom") {
                          return (
                            <td key={c.key}>
                              <Select aria-label={c.label} value={val} disabled={!editing} onChange={(e) => update(e.target.value)}>
                                <option value="">Satuan</option>
                                {opts.uoms.map((u) => (
                                  <option key={u.value} value={u.value}>
                                    {u.label}
                                  </option>
                                ))}
                              </Select>
                            </td>
                          );
                        }
                        if (c.kind === "select") {
                          const optList = c.options ? c.options(opts, header, ctx) : [];
                          return (
                            <td key={c.key}>
                              <Select aria-label={c.label} value={val} disabled={!editing} onChange={(e) => update(e.target.value)}>
                                <option value="">Pilih</option>
                                {optList.map((op) => (
                                  <option key={op.value} value={op.value}>
                                    {op.label}
                                  </option>
                                ))}
                              </Select>
                            </td>
                          );
                        }
                        if (c.kind === "qty" || c.kind === "price") {
                          return (
                            <td key={c.key} className="numeric">
                              <DecimalInput
                                value={val}
                                qty={c.kind === "qty"}
                                label={c.label}
                                onChange={editing ? update : () => undefined}
                              />
                            </td>
                          );
                        }
                        return (
                          <td key={c.key}>
                            <input
                              type={c.kind === "date" ? "date" : "text"}
                              aria-label={c.label}
                              value={val}
                              disabled={!editing}
                              onChange={(e) => update(e.target.value)}
                            />
                          </td>
                        );
                      })}
                      {cfg.hasLineAllocations && editing && (
                        <td>
                          <button type="button" className="button" onClick={() => void suggestFefo(idx, r)}>
                            Saran FEFO
                          </button>
                        </td>
                      )}
                      {editing && (
                        <td>
                          <button
                            type="button"
                            className="icon-button"
                            aria-label="Hapus baris"
                            onClick={() => setRows((prev) => prev.filter((_, i) => i !== idx))}
                          >
                            <Trash2 size={14} />
                          </button>
                        </td>
                      )}
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </section>
        )}

        {doc && (
          <section style={{ marginTop: 20, display: "flex", justifyContent: "flex-end" }}>
            <div style={{ width: 320, fontSize: 13 }}>
              {doc.subtotal !== undefined && (
                <div style={{ display: "flex", justifyContent: "space-between", padding: "4px 0" }}>
                  <span>Subtotal</span>
                  <span className="numeric">{formatDecimal(String(doc.subtotal))}</span>
                </div>
              )}
              {doc.discountTotal !== undefined && !isZeroDecimal(String(doc.discountTotal)) && (
                <div style={{ display: "flex", justifyContent: "space-between", padding: "4px 0" }}>
                  <span>Diskon</span>
                  <span className="numeric">{formatDecimal(String(doc.discountTotal))}</span>
                </div>
              )}
              {doc.taxTotal !== undefined && (
                <div style={{ display: "flex", justifyContent: "space-between", padding: "4px 0" }}>
                  <span>PPN</span>
                  <span className="numeric">{formatDecimal(String(doc.taxTotal))}</span>
                </div>
              )}
              {doc.grandTotal !== undefined && (
                <div style={{ display: "flex", justifyContent: "space-between", padding: "6px 0", borderTop: "1px solid var(--border)", fontWeight: 600 }}>
                  <span>Total</span>
                  <span className="numeric">{formatDecimal(String(doc.grandTotal))}</span>
                </div>
              )}
              {canCost && doc.cogsTotal !== undefined && (
                <div style={{ display: "flex", justifyContent: "space-between", padding: "4px 0" }}>
                  <span>HPP</span>
                  <span className="numeric">{formatDecimal(String(doc.cogsTotal))}</span>
                </div>
              )}
              {canCost && doc.margin !== undefined && (
                <div style={{ display: "flex", justifyContent: "space-between", padding: "4px 0" }}>
                  <span>Margin</span>
                  <span className="numeric">{formatDecimal(String(doc.margin))}</span>
                </div>
              )}
            </div>
          </section>
        )}

        {doc && cfg.slug === "customer-receipts" && (
          <ReceiptAllocationsPanel doc={doc} opts={opts} onDone={(msg) => void reload(msg)} />
        )}

        {doc && cfg.slug === "credit-notes" && (
          <CreditNoteAllocationsPanel doc={doc} opts={opts} onDone={(msg) => void reload(msg)} />
        )}

        {history.length > 0 && (
          <section style={{ marginTop: 24 }}>
            <h2 style={{ fontSize: 14, marginBottom: 8 }}>Riwayat aktivitas</h2>
            <DataTable<Row & { id: string }>
              title="Riwayat aktivitas"
              rows={history.map((h, i) => ({ ...h, id: String(h.id ?? i) }))}
              columns={[
                { key: "at", label: "Waktu", render: (h) => String(h.at ?? "") },
                { key: "actorEmail", label: "Pelaku", render: (h) => String(h.actorEmail ?? "") },
                { key: "action", label: "Aksi", render: (h) => String(h.action ?? "") },
                { key: "reason", label: "Alasan", render: (h) => String(h.reason ?? "") },
              ]}
            />
          </section>
        )}
      </div>

      {reasonAction === "cancel" && doc && (
        <DocumentForm
          title="Batalkan dokumen"
          description="Pembatalan membuat entri pembalik. Alasan wajib diisi."
          submitLabel="Batalkan"
          fields={[reasonField(true)]}
          onClose={() => setReasonAction(undefined)}
          onSave={async (values) => {
            await transition("/cancel", { version, reason: String(values.reason ?? "") }, true, "Dokumen dibatalkan.");
            setReasonAction(undefined);
          }}
        />
      )}

      {activeAction && doc && (
        <DocumentForm
          title={activeAction.label}
          submitLabel="Konfirmasi"
          fields={activeAction.extraFields ?? [reasonField(!!activeAction.needsReason)]}
          onClose={() => setActiveAction(undefined)}
          onSave={async (values) => {
            const strValues: Dict = {};
            for (const [k, v] of Object.entries(values)) strValues[k] = String(v ?? "");
            await transition(
              activeAction.path,
              activeAction.body ? activeAction.body(doc, strValues, version) : { version, reason: strValues.reason ?? "" },
              activeAction.idempotent,
              `${activeAction.label} berhasil.`,
            );
            setActiveAction(undefined);
          }}
        />
      )}

      {reviseOpen && doc && (
        <DocumentForm
          title="Revisi baris pesanan penjualan"
          description="Qty tidak boleh di bawah terkirim atau tertagih. Persetujuan dan reservasi akan disesuaikan."
          submitLabel="Simpan revisi"
          fields={[
            {
              name: "lineId",
              label: "Baris pesanan",
              kind: "select",
              required: true,
              value: String(docLines[0]?.id ?? ""),
              options: docLines.map((l, i) => ({
                value: String(l.id),
                label: `${i + 1}. ${String(l.itemName ?? l.itemId)} (${formatDecimal(String(l.qty ?? "0"))})`,
              })),
            },
            { name: "qty", label: "Qty baru", kind: "decimal", required: true, value: String(docLines[0]?.qty ?? "") },
            { name: "unitPrice", label: "Harga baru", kind: "decimal", required: true, value: String(docLines[0]?.unitPrice ?? "") },
            reasonField(true),
          ]}
          onClose={() => setReviseOpen(false)}
          onSave={async (values) => {
            const targetId = String(values.lineId ?? "");
            const lines = docLines.map((l) => ({
              id: String(l.id),
              itemId: String(l.itemId),
              warehouseId: String(l.warehouseId ?? ""),
              uomId: String(l.uomId),
              qty: String(l.id) === targetId ? String(values.qty) : String(l.qty),
              unitPrice: String(l.id) === targetId ? String(values.unitPrice) : String(l.unitPrice),
              discountPercent: String(l.discountPercent ?? "0"),
              taxCodeId: String(l.taxCodeId ?? ""),
            }));
            const res = await api<{ data: Row }>(`/sales-orders/${encodeURIComponent(id!)}/revise-lines`, {
              method: "POST",
              body: JSON.stringify({ version, reason: String(values.reason ?? ""), lines }),
            });
            setDoc(res.data);
            setReviseOpen(false);
            setNotice("Revisi baris pesanan tersimpan.");
          }}
        />
      )}

      {releaseOpen && doc && (
        <DocumentForm
          title="Lepas reservasi stok"
          description="Melepas reservasi aktif pada baris pesanan."
          submitLabel="Lepas reservasi"
          fields={[
            {
              name: "lineId",
              label: "Baris pesanan",
              kind: "select",
              required: true,
              value: String(docLines[0]?.id ?? ""),
              options: docLines.map((l, i) => ({
                value: String(l.id),
                label: `${i + 1}. ${String(l.itemName ?? l.itemId)} (reservasi ${formatDecimal(String(l.reservedQty ?? "0"))})`,
              })),
            },
            { name: "qty", label: "Qty dilepas", kind: "decimal", required: true },
            reasonField(true),
          ]}
          onClose={() => setReleaseOpen(false)}
          onSave={async (values) => {
            const res = await api<{ data: Row }>(`/sales-orders/${encodeURIComponent(id!)}/release-reservations`, {
              method: "POST",
              body: JSON.stringify({
                version,
                lineId: String(values.lineId ?? ""),
                qty: String(values.qty ?? "0"),
                reason: String(values.reason ?? ""),
              }),
            });
            setDoc(res.data);
            setReleaseOpen(false);
            setNotice("Reservasi dilepas.");
          }}
        />
      )}
    </>
  );
}

function ReceiptAllocationsPanel({ doc, opts, onDone }: { doc: Row; opts: SalesOpts; onDone: (msg: string) => void }) {
  const [err, setErr] = useState("");
  const [invoiceId, setInvoiceId] = useState("");
  const [amount, setAmount] = useState("");
  const [releaseId, setReleaseId] = useState<string>();
  const allocs = Array.isArray(doc.allocations) ? (doc.allocations as Row[]) : [];
  const canAllocate = doc.status === "posted" && !isZeroDecimal(String(doc.unallocatedAmount ?? "0.00"));

  return (
    <section style={{ marginTop: 20 }}>
      <h2 style={{ fontSize: 14, marginBottom: 8 }}>Alokasi pembayaran pelanggan</h2>
      {err && (
        <div className="form-message" role="alert">
          <p>{err}</p>
        </div>
      )}
      {canAllocate && (
        <div className="form-fields" style={{ marginBottom: 12 }}>
          <label className="form-field">
            <span>Alokasikan ke faktur</span>
            <Select value={invoiceId} onChange={(e) => setInvoiceId(e.target.value)}>
              <option value="">Pilih faktur</option>
              {opts.invoices.map((i) => (
                <option key={i.value} value={i.value}>
                  {i.label}
                </option>
              ))}
            </Select>
          </label>
          <label className="form-field">
            <span>Jumlah alokasi</span>
            <DecimalInput value={amount} label="Jumlah alokasi" onChange={setAmount} />
          </label>
          <div className="form-field">
            <span>&nbsp;</span>
            <button
              type="button"
              className="button primary"
              onClick={() =>
                void (async () => {
                  if (!invoiceId || !amount) {
                    setErr("Pilih faktur dan isi jumlah alokasi.");
                    return;
                  }
                  setErr("");
                  try {
                    await api(`/customer-receipts/${encodeURIComponent(String(doc.id))}/allocate`, {
                      method: "POST",
                      body: JSON.stringify({
                        version: Number(doc.version ?? 1),
                        allocations: [{ invoiceId, amount }],
                      }),
                    });
                    setInvoiceId("");
                    setAmount("");
                    onDone("Alokasi tersimpan.");
                  } catch (e: unknown) {
                    setErr(e instanceof ApiError ? e.message : "Gagal mengalokasikan pembayaran.");
                  }
                })()
              }
            >
              Alokasikan
            </button>
          </div>
        </div>
      )}
      {allocs.length > 0 && (
        <DataTable<Row & { id: string }>
          title="Alokasi pembayaran pelanggan"
          rows={allocs.map((a) => ({ ...a, id: String(a.id) }))}
          columns={[
            { key: "invoiceNumber", label: "Faktur", render: (a) => String(a.invoiceNumber || a.invoiceId || "Uang muka") },
            { key: "amount", label: "Jumlah", numeric: true, render: (a) => formatDecimal(String(a.amount ?? "0")) },
            {
              key: "status",
              label: "Status",
              render: (a) => (
                <Status tone={a.status === "aktif" ? "good" : undefined}>
                  {a.status === "aktif" ? "Aktif" : "Dilepas"}
                </Status>
              ),
            },
            {
              key: "id",
              label: "Aksi",
              render: (a) =>
                a.status === "aktif" ? (
                  <button type="button" className="button" onClick={() => setReleaseId(String(a.id))}>
                    Lepas alokasi
                  </button>
                ) : null,
            },
          ]}
        />
      )}
      {releaseId && (
        <DocumentForm
          title="Lepas alokasi pembayaran"
          description="Sisa piutang faktur akan kembali dan nilai dicatat sebagai uang muka pelanggan."
          submitLabel="Lepas alokasi"
          fields={[reasonField(true)]}
          onClose={() => setReleaseId(undefined)}
          onSave={async (values) => {
            await api(`/customer-receipt-allocations/${encodeURIComponent(releaseId)}/release`, {
              method: "POST",
              body: JSON.stringify({ reason: String(values.reason ?? "") }),
            });
            setReleaseId(undefined);
            onDone("Alokasi dilepas.");
          }}
        />
      )}
    </section>
  );
}

function CreditNoteAllocationsPanel({ doc, opts, onDone }: { doc: Row; opts: SalesOpts; onDone: (msg: string) => void }) {
  const [allocateOpen, setAllocateOpen] = useState(false);
  const [refundOpen, setRefundOpen] = useState(false);
  if (doc.status !== "posted" || doc.direction !== "credit") return null;
  return (
    <section style={{ marginTop: 16, display: "flex", gap: 8 }}>
      <button type="button" className="button" onClick={() => setAllocateOpen(true)}>
        Alokasikan ke faktur
      </button>
      <button type="button" className="button" onClick={() => setRefundOpen(true)}>
        Refund nota kredit
      </button>
      {allocateOpen && (
        <DocumentForm
          title="Alokasikan nota kredit"
          submitLabel="Alokasikan"
          fields={[
            { name: "invoiceId", label: "Faktur", kind: "select", required: true, options: opts.invoices },
            { name: "amount", label: "Jumlah", kind: "decimal", required: true },
          ]}
          onClose={() => setAllocateOpen(false)}
          onSave={async (values) => {
            await api(`/credit-notes/${encodeURIComponent(String(doc.id))}/allocate`, {
              method: "POST",
              body: JSON.stringify({
                version: Number(doc.version ?? 1),
                allocations: [{ invoiceId: String(values.invoiceId), amount: String(values.amount) }],
              }),
            });
            setAllocateOpen(false);
            onDone("Nota kredit dialokasikan.");
          }}
        />
      )}
      {refundOpen && (
        <DocumentForm
          title="Refund nota kredit"
          submitLabel="Refund"
          fields={[
            { name: "bankAccountId", label: "Rekening kas/bank", kind: "select", required: true, options: opts.banks },
            { name: "postingDate", label: "Tanggal posting", kind: "date", required: true, value: new Date().toISOString().slice(0, 10) },
            { name: "amount", label: "Jumlah refund", kind: "decimal", required: true },
            reasonField(true),
          ]}
          onClose={() => setRefundOpen(false)}
          onSave={async (values) => {
            await api(`/credit-notes/${encodeURIComponent(String(doc.id))}/refund`, {
              method: "POST",
              body: JSON.stringify({
                version: Number(doc.version ?? 1),
                bankAccountId: String(values.bankAccountId),
                postingDate: String(values.postingDate),
                amount: String(values.amount),
                reason: String(values.reason ?? ""),
              }),
            });
            setRefundOpen(false);
            onDone("Refund nota kredit tersimpan.");
          }}
        />
      )}
    </section>
  );
}
