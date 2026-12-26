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
import { documentStatuses, reason as reasonField } from "@/lib/screen-fields";
import { docConfigs, docPerms, loadOpts, routeToSlug, type Ctx, type Dict, type DocAction, type DocConfig, type Opts, type Row } from "./model";
import "@/components/document-page.css";

const statusLabel: Record<string, string> = { ...documentStatuses, belum: "Belum", sebagian: "Sebagian", penuh: "Penuh", ditutup: "Ditutup", cocok: "Cocok", selisih: "Selisih", tidak_berlaku: "Tidak berlaku", lunas: "Lunas", menunggu: "Menunggu", disetujui: "Disetujui", ditolak: "Ditolak", aktif: "Aktif", dilepas: "Dilepas" };

function emptyHeader(cfg: DocConfig, o: Opts): Dict {
  const out: Dict = {};
  for (const f of cfg.header(o)) out[f.name] = typeof f.value === "string" ? f.value : "";
  return out;
}

function DecimalInput({ value, onChange, qty = false, label }: { value: string; onChange: (v: string) => void; qty?: boolean; label?: string }) {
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
  return <input aria-label={label} inputMode="decimal" aria-invalid={bad || undefined} value={text}
    onChange={(e) => {
      const t = e.target.value;
      setText(t);
      if (t.trim() === "") { setBad(false); onChange(""); return; }
      const parsed = parse(t);
      if (parsed === null) { setBad(true); onChange(t); } else { setBad(false); onChange(parsed); }
    }}
    onBlur={() => {
      const parsed = parse(text);
      if (parsed !== null) { onChange(parsed); setText(formatDecimal(parsed)); }
      else if (text.trim() !== "") setBad(true);
    }} />;
}

function HeaderInputs({ fields, values, onChange }: { fields: Field[]; values: Dict; onChange: (next: Dict) => void }) {
  return <div className="form-fields">
    {fields.map((f) => {
      const val = values[f.name] ?? "";
      const set = (v: string) => onChange({ ...values, [f.name]: v });
      return <label key={f.name} className={`form-field ${f.kind === "textarea" ? "wide" : ""}`}>
        <span>{f.label}{f.required ? " *" : ""}</span>
        {f.kind === "textarea" ? <textarea value={val} onChange={(e) => set(e.target.value)} rows={2} />
          : f.kind === "select" ? <select value={val} onChange={(e) => set(e.target.value)}>
            <option value="">Pilih {f.label.toLocaleLowerCase("id")}</option>
            {(f.options ?? []).map((opt) => <option key={opt.value} value={opt.value}>{opt.label}</option>)}
          </select>
            : f.kind === "decimal" ? <DecimalInput value={val} onChange={set} label={f.label} />
              : <input type={f.kind === "date" ? "date" : "text"} value={val} onChange={(e) => set(e.target.value)} />}
      </label>;
    })}
  </div>;
}

export function PurchaseDocPage({ slug, id }: { slug: string; id?: string }) {
  const user = useSession();
  const apiSlug = routeToSlug[slug] ?? slug;
  const cfg = docConfigs[apiSlug];
  const perms = cfg ? docPerms[cfg.slug] : undefined;
  const canView = !!perms && has(user, perms.view);
  if (!cfg || !perms || !canView) return <>
    <PageHeader title="Pembelian" />
    <EmptyState icon={ShieldAlert} title="Akses ditolak" description="Akun Anda tidak memiliki hak untuk membuka halaman ini." action={<Link className="button" href="/">Kembali ke beranda</Link>} />
  </>;
  return <Workspace key={(id ?? "new") + cfg.slug} cfg={cfg} id={id} />;
}

function Workspace({ cfg, id }: { cfg: DocConfig; id?: string }) {
  const router = useRouter();
  const user = useSession();
  const perms = docPerms[cfg.slug];
  const [opts, setOpts] = useState<Opts>();
  const [doc, setDoc] = useState<Row>();
  const [header, setHeader] = useState<Dict>({});
  const [rows, setRows] = useState<Dict[]>([]);
  const [charges, setCharges] = useState<Dict[]>([]);
  const [ctx, setCtx] = useState<Ctx>({ poLines: [], receiptLines: [] });
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const [saving, setSaving] = useState(false);
  const [editing, setEditing] = useState(!id);
  const [ready, setReady] = useState(false);
  const [action, setAction] = useState<DocAction>();
  const readyRef = useRef(false);
  const creating = !id;

  useEffect(() => {
    loadOpts(user.branches).then(setOpts).catch((e: unknown) => setProblem(e instanceof Error ? e.message : "Gagal memuat data master."));
  }, [user.branches]);

  useEffect(() => {
    if (!id) return;
    api<{ data: Row }>(`${cfg.apiBase}/${encodeURIComponent(id)}`).then(({ data }) => { setDoc(data); setEditing(false); })
      .catch((e: unknown) => setProblem(e instanceof Error ? e.message : "Gagal memuat dokumen."));
  }, [id, cfg.apiBase]);

  const poId = header.poId ?? (doc?.poId as string | undefined) ?? "";
  useEffect(() => {
    if (cfg.slug !== "goods-receipts" || !poId) { setCtx((c) => (c.poLines.length ? { ...c, poLines: [] } : c)); return; }
    api<{ data: Row }>(`/purchase-orders/${encodeURIComponent(poId)}`).then(({ data }) => {
      const lines = (data.lines as Row[] | undefined) ?? [];
      setCtx((c) => ({ ...c, poLines: lines.map((l) => {
        const qty = Number(l.qty ?? 0) * Number(l.conversionFactor ?? 1);
        const rec = Number(l.qtyReceived ?? 0);
        return { id: String(l.id), itemId: String(l.itemId), uomId: String(l.uomId), label: `${String(l.itemName ?? l.itemId)} (${formatDecimal(String(l.qty ?? "0"))} ${String(l.uomId)})`, remaining: formatDecimal(String(qty - rec)) };
      }) }));
    }).catch(() => undefined);
  }, [cfg.slug, poId]);

  const receiptId = header.receiptId ?? (doc?.receiptId as string | undefined) ?? "";
  useEffect(() => {
    if (cfg.slug !== "purchase-returns" || !receiptId) { setCtx((c) => (c.receiptLines.length ? { ...c, receiptLines: [] } : c)); return; }
    api<{ data: Row }>(`/goods-receipts/${encodeURIComponent(receiptId)}`).then(({ data }) => {
      const lines = (data.lines as Row[] | undefined) ?? [];
      setCtx((c) => ({ ...c, receiptLines: lines.map((l) => ({
        id: String(l.id), label: `${String(l.itemName ?? l.itemId)} (${formatDecimal(String(l.qtyReceived ?? "0"))} ${String(l.uomId ?? "")})`,
        remaining: formatDecimal(String(Number(l.baseQty ?? 0) - Number(l.qtyReturned ?? 0))),
      })) }));
    }).catch(() => undefined);
  }, [cfg.slug, receiptId]);

  useEffect(() => {
    if (!creating || !opts || readyRef.current) return;
    readyRef.current = true;
    const h = emptyHeader(cfg, opts);
    const branch = user.branches[0]?.id ?? "";
    if (branch) {
      if ("branchId" in h) h.branchId = branch;
      if ("requesterBranchId" in h) h.requesterBranchId = branch;
      if ("sourceBranchId" in h) h.sourceBranchId = branch;
    }
    setHeader(h);
    setRows([cfg.emptyRow ? cfg.emptyRow() : {}]);
    setCharges(cfg.chargeColumns ? [emptyChargeRow()] : []);
    setReady(true);
  }, [opts, creating, cfg, user.branches]);

  const fields = useMemo(() => (opts ? cfg.header(opts) : []), [opts, cfg]);

  function docHeader(): Dict {
    if (creating || editing) return header;
    const out: Dict = {};
    for (const f of fields) {
      const v = doc?.[f.name];
      out[f.name] = v === null || v === undefined ? "" : String(v);
    }
    return out;
  }

  function buildPayload(): Record<string, unknown> {
    if (!opts) return {};
    if (cfg.buildBody) return cfg.buildBody(header, opts);
    const lines = rows.filter((r) => Object.values(r).some((v) => v !== "")).map((r) => (cfg.lineToApi ? cfg.lineToApi(r, opts, header, ctx) : r));
    const body: Record<string, unknown> = {};
    for (const f of fields) body[f.name] = header[f.name] ?? "";
    body.lines = lines;
    if (cfg.chargeColumns) {
      const list = charges.filter((c) => (c.description ?? "").trim() !== "" || (c.amount ?? "") !== "");
      body.charges = list.map((c) => (cfg.chargeToApi ? cfg.chargeToApi(c) : c));
    }
    return body;
  }

  async function save() {
    if (!opts) return;
    setProblem(""); setNotice(""); setSaving(true);
    try {
      const body = buildPayload();
      if (editing && id && doc) {
        const { data } = await api<{ data: Row }>(`${cfg.apiBase}/${encodeURIComponent(id)}`, { method: "PUT", body: JSON.stringify({ ...body, version: doc.version }) });
        setDoc(data); setEditing(false); setNotice("Dokumen tersimpan.");
      } else {
        const { data } = await api<{ data: Row }>(`${cfg.apiBase}`, { method: "POST", body: JSON.stringify(body) });
        router.replace(`/pembelian/${cfg.route}/${encodeURIComponent(String(data.id))}`);
      }
    } catch (e) {
      setProblem(e instanceof ApiError ? e.message : "Gagal menyimpan dokumen.");
    } finally { setSaving(false); }
  }

  async function runAction(values: Record<string, unknown>) {
    if (!doc || !action) return;
    const reason = String(values.reason ?? "");
    const version = Number(doc.version ?? 1);
    const payload = action.body ? action.body(doc, reason, version) : { version, ...(action.needsReason ? { reason } : {}) };
    const { data } = await api<{ data: Row }>(action.path, {
      method: "POST", body: JSON.stringify(payload),
      headers: action.idempotent ? { "Idempotency-Key": crypto.randomUUID() } : undefined,
    });
    setAction(undefined);
    if (action.key === "copy" && data?.id) {
      router.replace(`/pembelian/${cfg.route}/${encodeURIComponent(String(data.id))}`);
      return;
    }
    if (action.key === "create-transfer") {
      setNotice(`Transfer stok ${String(data?.number ?? data?.id ?? "")} dibuat sebagai draft.`);
      return;
    }
    setDoc(data);
    setNotice(`Status: ${statusLabel[String(data.status)] ?? String(data.status)}.`);
  }

  function startEdit() {
    if (!doc || !opts) return;
    const h: Dict = {};
    for (const f of fields) { const v = doc[f.name]; h[f.name] = v === null || v === undefined ? "" : String(v); }
    setHeader(h);
    const lines = ((doc.lines as Row[] | undefined) ?? []).map((l) => {
      const r: Dict = {};
      for (const c of cfg.columns) { const v = l[c.key]; r[c.key] = v === null || v === undefined ? "" : String(v); }
      if (cfg.slug === "goods-receipts") { r.qtyReceived = String(l.qtyReceived ?? ""); r.qtyRejected = String(l.qtyRejected ?? ""); r.poLineId = String(l.poLineId ?? ""); }
      return r;
    });
    setRows(lines.length ? lines : [cfg.emptyRow ? cfg.emptyRow() : {}]);
    if (cfg.chargeColumns) {
      const cs = ((doc.charges as Row[] | undefined) ?? []).map((c) => ({
        description: String(c.description ?? ""), amount: String(c.amount ?? ""),
        addsToStock: c.addsToStock ? "true" : "false", addsToPayable: c.addsToPayable ? "true" : "false", accountId: String(c.accountId ?? ""),
      }));
      setCharges(cs.length ? cs : [emptyChargeRow()]);
    }
    setEditing(true);
  }

  function reloadDoc(message?: string) {
    if (!id) return;
    api<{ data: Row }>(`${cfg.apiBase}/${encodeURIComponent(id)}`).then(({ data }) => { setDoc(data); if (message) setNotice(message); }).catch(() => undefined);
  }

  if (!opts) return <><PageHeader title={cfg.title} /><EmptyState icon={CircleAlert} title="Memuat data…" description={problem || undefined} /></>;

  const status = String(doc?.status ?? (creating ? "draft" : ""));
  const canCreate = has(user, perms.create);
  const canPost = has(user, perms.post);
  const canCancel = has(user, perms.cancel);
  const extraActions = doc && opts ? (cfg.actions?.(doc, opts) ?? []) : [];
  const showLines = cfg.columns.length > 0;
  const docLines = ((doc?.lines as Row[] | undefined) ?? []);
  const docCharges = ((doc?.charges as Row[] | undefined) ?? []);
  const h = docHeader();
  const approval = doc?.approval as Row | undefined;
  const emptyCtx: Ctx = { poLines: [], receiptLines: [] };

  function updateRow(idx: number, key: string, value: string) {
    setRows((prev) => prev.map((r, i) => (i === idx ? { ...r, [key]: value } : r)));
  }
  function updateCharge(idx: number, key: string, value: string) {
    setCharges((prev) => prev.map((r, i) => (i === idx ? { ...r, [key]: value } : r)));
  }

  function cellEditor(c: DocConfig["columns"][number], row: Dict, idx: number) {
    if (c.kind === "select") return <select value={row[c.key] ?? ""} onChange={(e) => updateRow(idx, c.key, e.target.value)}>
      <option value="">—</option>
      {(c.options?.(opts!, header, ctx) ?? []).map((opt) => <option key={opt.value} value={opt.value}>{opt.label}</option>)}
    </select>;
    if (c.kind === "item") return <select value={row[c.key] ?? ""} onChange={(e) => {
      const v = e.target.value;
      const item = opts!.itemById[v];
      setRows((prev) => prev.map((r, i) => (i === idx ? { ...r, [c.key]: v, uomId: r.uomId || item?.baseUomId || "" } : r)));
    }}>
      <option value="">—</option>
      {opts!.items.map((it) => <option key={it.id} value={it.id}>{it.code} - {it.name}</option>)}
    </select>;
    if (c.kind === "uom") return <select value={row[c.key] ?? ""} onChange={(e) => updateRow(idx, c.key, e.target.value)}>
      <option value="">—</option>
      {opts!.uoms.map((u) => <option key={u.value} value={u.value}>{u.label}</option>)}
    </select>;
    if (c.kind === "qty" || c.kind === "price") return <DecimalInput value={row[c.key] ?? ""} qty={c.kind === "qty"} label={c.label} onChange={(v) => updateRow(idx, c.key, v)} />;
    return <input type={c.kind === "date" ? "date" : "text"} value={row[c.key] ?? ""} onChange={(e) => updateRow(idx, c.key, e.target.value)} />;
  }

  function cellDisplay(c: DocConfig["columns"][number], l: Row) {
    const raw = l[c.key];
    if (c.key === "itemId") return String(l.itemName ?? l.itemSku ?? opts!.itemById[String(raw)]?.name ?? raw ?? "—");
    if (c.kind === "select") {
      const opt = (c.options?.(opts!, h, ctx) ?? []).find((o) => o.value === String(raw));
      if (opt) return opt.label;
      if (c.key === "accountId") return opts!.accounts.find((a) => a.value === String(raw))?.label ?? String(raw ?? "—");
      if (c.key === "poLineId") return "Baris PO " + String(raw ?? "—");
      if (c.key === "receiptLineId") return "Baris penerimaan " + String(raw ?? "—");
      return raw === null || raw === undefined ? "—" : String(raw);
    }
    if (c.kind === "uom") return opts!.uoms.find((u) => u.value === String(raw))?.label ?? String(raw ?? "—");
    if (c.kind === "qty" || c.kind === "price") return raw === null || raw === undefined || raw === "" ? "—" : formatDecimal(String(raw));
    return raw === null || raw === undefined || raw === "" ? "—" : String(raw);
  }

  return <>
    <header className="page-header document-header">
      <div className="document-heading">
        <Link href={cfg.listPath} className="document-back"><ArrowLeft aria-hidden="true" /> {cfg.title}</Link>
        <span className="muted" aria-hidden="true">/</span>
        <h1>{creating ? "Dokumen baru" : String(doc?.number ?? doc?.vendorBillNo ?? doc?.id ?? "…")}</h1>
        {status && <Status tone={status === "posted" ? "good" : status === "cancelled" ? "bad" : status === "pending_approval" ? "warn" : undefined}>{statusLabel[status] ?? status}</Status>}
      </div>
      <div className="header-actions document-actions">
        {!creating && doc && cfg.print && <a className="button outline" href={`/api/${cfg.print}/${encodeURIComponent(String(doc.id))}/print`} target="_blank" rel="noopener noreferrer"><Printer /> Cetak</a>}
        {!creating && doc && !editing && status === "draft" && canCreate && <button className="button" onClick={startEdit}>Ubah</button>}
        {!creating && doc && !editing && (status === "draft" || status === "approved") && canCreate && <button className="button" onClick={() => setAction({ key: "submit", label: "Ajukan", path: `${cfg.apiBase}/${encodeURIComponent(String(doc.id))}/submit` })}>Ajukan</button>}
        {!creating && doc && !editing && (status === "draft" || status === "approved") && canPost && <button className="button primary" onClick={() => setAction({ key: "post", label: "Posting", idempotent: true, path: `${cfg.apiBase}/${encodeURIComponent(String(doc.id))}/post` })}>Posting</button>}
        {!creating && doc && !editing && status !== "cancelled" && status !== "draft" && canCancel && <button className="button" onClick={() => setAction({ key: "cancel", label: "Batalkan", needsReason: true, path: `${cfg.apiBase}/${encodeURIComponent(String(doc.id))}/cancel` })}>Batalkan</button>}
        {!creating && doc && !editing && extraActions.map((a) => <button key={a.key} className="button" onClick={() => setAction(a)}>{a.label}</button>)}
        {editing && <button className="button primary" disabled={saving} onClick={() => void save()}>{saving ? "Menyimpan…" : "Simpan"}</button>}
      </div>
    </header>
    <div className="document-content">
      {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
      {notice && <p className="document-notice muted" role="status">{notice}</p>}
      <section className="document-section" aria-label="Rincian dokumen">
        {editing ? <>
          <HeaderInputs fields={fields} values={header} onChange={setHeader} />
          {showLines && <div className="table-wrap" style={{ marginTop: 12 }}>
            <table className="data-table">
              <thead><tr><th>#</th>{cfg.columns.map((c) => <th key={c.key}>{c.label}</th>)}<th /></tr></thead>
              <tbody>
                {rows.map((row, idx) => <tr key={idx}>
                  <td>{idx + 1}</td>
                  {cfg.columns.map((c) => <td key={c.key} style={c.width ? { minWidth: c.width } : undefined}>{cellEditor(c, row, idx)}</td>)}
                  <td><button type="button" className="button icon-button" aria-label="Hapus baris" onClick={() => setRows(rows.length > 1 ? rows.filter((_, i) => i !== idx) : [cfg.emptyRow ? cfg.emptyRow() : {}])}><Trash2 /></button></td>
                </tr>)}
              </tbody>
            </table>
            <button type="button" className="button" style={{ marginTop: 8 }} onClick={() => setRows([...rows, cfg.emptyRow ? cfg.emptyRow() : {}])}><Plus /> Tambah baris</button>
          </div>}
          {cfg.chargeColumns && <div style={{ marginTop: 16 }}>
            <h2>Biaya tambahan</h2>
            <div className="table-wrap">
              <table className="data-table">
                <thead><tr><th>#</th>{cfg.chargeColumns.map((c) => <th key={c.key}>{c.label}</th>)}<th /></tr></thead>
                <tbody>
                  {charges.map((row, idx) => <tr key={idx}>
                    <td>{idx + 1}</td>
                    {cfg.chargeColumns!.map((c) => <td key={c.key} style={c.width ? { minWidth: c.width } : undefined}>
                      {c.kind === "select" ? <select value={row[c.key] ?? ""} onChange={(e) => updateCharge(idx, c.key, e.target.value)}>
                        <option value="">—</option>
                        {(c.options?.(opts, header, ctx) ?? []).map((opt) => <option key={opt.value} value={opt.value}>{opt.label}</option>)}
                      </select>
                        : c.kind === "price" || c.kind === "qty" ? <DecimalInput value={row[c.key] ?? ""} qty={c.kind === "qty"} label={c.label} onChange={(v) => updateCharge(idx, c.key, v)} />
                          : <input type={c.kind === "date" ? "date" : "text"} value={row[c.key] ?? ""} onChange={(e) => updateCharge(idx, c.key, e.target.value)} />}
                    </td>)}
                    <td><button type="button" className="button icon-button" aria-label="Hapus biaya" onClick={() => setCharges(charges.length > 1 ? charges.filter((_, i) => i !== idx) : [emptyChargeRow()])}><Trash2 /></button></td>
                  </tr>)}
                </tbody>
              </table>
              <button type="button" className="button" style={{ marginTop: 8 }} onClick={() => setCharges([...charges, emptyChargeRow()])}><Plus /> Tambah biaya</button>
            </div>
          </div>}
        </> : doc && <>
          <dl className="detail-grid document-fields">
            {fields.filter((f) => h[f.name]).map((f) => <div key={f.name}><dt>{f.label}</dt><dd>{f.kind === "select" ? (f.options?.find((o) => o.value === h[f.name])?.label ?? h[f.name]) : f.kind === "decimal" ? formatDecimal(h[f.name]) : h[f.name]}</dd></div>)}
            <div><dt>Cabang</dt><dd>{opts.branchName[String(doc.branchId ?? doc.requesterBranchId)] ?? String(doc.branchId ?? doc.requesterBranchId ?? "—")}</dd></div>
            <div><dt>Status</dt><dd>{statusLabel[String(doc.status)] ?? String(doc.status)}</dd></div>
            {doc.vendorName !== undefined && doc.vendorName !== "" && <div><dt>Pemasok</dt><dd>{String(doc.vendorName)}</dd></div>}
            {doc.matchStatus !== undefined && <div><dt>Hasil cocok 3 arah</dt><dd>{statusLabel[String(doc.matchStatus)] ?? String(doc.matchStatus)} {doc.matchNotes ? "— " + String(doc.matchNotes) : ""}</dd></div>}
            {doc.paymentHold === true && <div><dt>Tahan pembayaran</dt><dd>Ya {doc.paymentHoldReason ? "— " + String(doc.paymentHoldReason) : ""}</dd></div>}
            {doc.subtotal !== undefined && <div><dt>Subtotal</dt><dd className="numeric">{formatDecimal(String(doc.subtotal))}</dd></div>}
            {doc.taxTotal !== undefined && <div><dt>Pajak</dt><dd className="numeric">{formatDecimal(String(doc.taxTotal))}</dd></div>}
            {doc.chargesTotal !== undefined && Number(doc.chargesTotal) !== 0 && <div><dt>Biaya tambahan</dt><dd className="numeric">{formatDecimal(String(doc.chargesTotal))}</dd></div>}
            {doc.grandTotal !== undefined && <div><dt>Total</dt><dd className="numeric">{formatDecimal(String(doc.grandTotal))}</dd></div>}
            {doc.withholdingAmount !== undefined && <div><dt>Potongan PPh</dt><dd className="numeric">{formatDecimal(String(doc.withholdingAmount))}</dd></div>}
            {doc.amountPayable !== undefined && <div><dt>Jumlah dibayar</dt><dd className="numeric">{formatDecimal(String(doc.amountPayable))}</dd></div>}
            {doc.paidAmount !== undefined && <div><dt>Sudah dibayar</dt><dd className="numeric">{formatDecimal(String(doc.paidAmount))}</dd></div>}
            {doc.outstandingAmount !== undefined && <div><dt>Sisa utang</dt><dd className="numeric">{formatDecimal(String(doc.outstandingAmount))}</dd></div>}
            {doc.bankAmount !== undefined && <div><dt>Kas/bank keluar</dt><dd className="numeric">{formatDecimal(String(doc.bankAmount))}</dd></div>}
            {doc.unallocatedAmount !== undefined && <div><dt>Belum dialokasikan</dt><dd className="numeric">{formatDecimal(String(doc.unallocatedAmount))}</dd></div>}
            {doc.dispatchStatus !== undefined && <div><dt>Status pengiriman</dt><dd>{statusLabel[String(doc.dispatchStatus)] ?? String(doc.dispatchStatus)}</dd></div>}
            {approval && approval.requiredRole ? <div><dt>Persetujuan</dt><dd>{statusLabel[String(approval.status)] ?? String(approval.status)} — peran {String(approval.requiredRole)}</dd></div> : null}
          </dl>
          {showLines && docLines.length > 0 && <div className="table-wrap" style={{ marginTop: 12 }}>
            <table className="data-table">
              <thead><tr>{cfg.columns.map((c) => <th key={c.key}>{c.label}</th>)}</tr></thead>
              <tbody>
                {docLines.map((l, i) => <tr key={String(l.id ?? i)}>
                  {cfg.columns.map((c) => <td key={c.key}>{cellDisplay(c, l)}</td>)}
                </tr>)}
              </tbody>
            </table>
          </div>}
          {docCharges.length > 0 && <div className="table-wrap" style={{ marginTop: 12 }}>
            <table className="data-table">
              <thead><tr><th>Biaya tambahan</th><th>Nilai</th><th>Tambah nilai stok</th><th>Tambah utang</th></tr></thead>
              <tbody>
                {docCharges.map((c, i) => <tr key={String(c.id ?? i)}>
                  <td>{String(c.description ?? "—")}</td><td className="numeric">{formatDecimal(String(c.amount ?? "0"))}</td>
                  <td>{c.addsToStock ? "Ya" : "Tidak"}</td><td>{c.addsToPayable ? "Ya" : "Tidak"}</td>
                </tr>)}
              </tbody>
            </table>
          </div>}
          {cfg.slug === "payments" && <PaymentAllocations doc={doc} opts={opts} onDone={(msg) => reloadDoc(msg)} />}
        </>}
      </section>
    </div>
    {action && <DocumentForm title={action.label} description="Tindakan ini dicatat dalam audit." submitLabel={action.label}
      fields={action.needsReason ? [reasonField(true)] : []}
      onClose={() => setAction(undefined)}
      onSave={async (values) => { await runAction(values); }} />}
  </>;
}

function emptyChargeRow(): Dict {
  return { description: "", amount: "", addsToStock: "false", addsToPayable: "false", accountId: "" };
}

function PaymentAllocations({ doc, opts, onDone }: { doc: Row; opts: Opts; onDone: (msg: string) => void }) {
  const [problem, setProblem] = useState("");
  const [billId, setBillId] = useState("");
  const [amount, setAmount] = useState("");
  const allocs = ((doc.allocations as Row[] | undefined) ?? []);
  const unallocated = String(doc.unallocatedAmount ?? "0.00");
  const posted = doc.status === "posted";
  const canAllocate = posted && !/^0(\.0+)?$/.test(unallocated);

  async function release(id: string) {
    const reason = window.prompt("Alasan melepas alokasi:");
    if (!reason) return;
    setProblem("");
    try {
      await api(`/payment-allocations/${encodeURIComponent(id)}/release`, { method: "POST", body: JSON.stringify({ reason }) });
      onDone("Alokasi dilepas.");
    } catch (e) { setProblem(e instanceof ApiError ? e.message : "Gagal melepas alokasi."); }
  }

  async function allocate() {
    if (!billId || !amount) { setProblem("Pilih tagihan dan isi jumlah alokasi."); return; }
    setProblem("");
    try {
      await api(`/payments/${encodeURIComponent(String(doc.id))}/allocate`, {
        method: "POST", body: JSON.stringify({ version: Number(doc.version ?? 1), allocations: [{ billId, amount }] }),
      });
      setBillId(""); setAmount("");
      onDone("Alokasi tersimpan.");
    } catch (e) { setProblem(e instanceof ApiError ? e.message : "Gagal mengalokasikan pembayaran."); }
  }

  return <div style={{ marginTop: 16 }}>
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {canAllocate && <div className="form-fields" style={{ marginBottom: 12 }}>
      <label className="form-field"><span>Alokasikan ke tagihan</span>
        <select value={billId} onChange={(e) => setBillId(e.target.value)}>
          <option value="">Pilih tagihan</option>
          {opts.bills.map((b) => <option key={b.value} value={b.value}>{b.label}</option>)}
        </select></label>
      <label className="form-field"><span>Jumlah alokasi</span>
        <DecimalInput value={amount} label="Jumlah alokasi" onChange={setAmount} /></label>
      <div className="form-field"><span>&nbsp;</span><button type="button" className="button primary" onClick={() => void allocate()}>Alokasikan</button></div>
    </div>}
    {allocs.length > 0 && <DataTable title="Alokasi pembayaran" rows={allocs.map((a): Record<string, unknown> & { id: string } => ({ ...a, id: String(a.id) }))} columns={[
      { key: "billNumber", label: "Tagihan", render: (r) => String(r.billNumber || (r.targetType === "advance" ? "Uang muka" : "—")) },
      { key: "amount", label: "Jumlah", numeric: true, render: (r) => formatDecimal(String(r.amount ?? "0")) },
      { key: "status", label: "Status", render: (r) => <Status tone={r.status === "aktif" ? "good" : undefined}>{String(r.status === "aktif" ? "Aktif" : "Dilepas")}</Status> },
      { key: "id", label: "Aksi", render: (r) => r.status === "aktif" && r.billId ? <button className="button" onClick={() => void release(String(r.id))}>Lepas alokasi</button> : null },
    ]} />}
  </div>;
}
