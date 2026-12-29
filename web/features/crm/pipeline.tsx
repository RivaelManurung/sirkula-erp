"use client";

import { showDate, today } from "@/lib/business-date";
import { useEffect, useRef, useState, useCallback } from "react";
import { Toast } from "@/components/toast";
import { ChevronLeft, ChevronRight, CircleAlert, Plus, Settings2, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { ActionMenu } from "@/components/action-menu";
import { Select } from "@/components/select";
import { useSession } from "@/components/session";
import { has } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { formatDecimal, sumDecimals, formatQty } from "@/lib/decimal";
import { ActivityForm } from "./activity-form";
import { QuoteForm } from "./quote-form";
import { options, post, useList, type Named, type Opportunity, type Stage } from "./shared";
import "./pipeline.css";

type FormState =
  | { kind: "create" }
  | { kind: "edit" | "quote" | "activity"; row: Opportunity }
  | { kind: "lost" | "reopen"; row: Opportunity; stageId: string }
  | { kind: "stage"; stage?: Stage };

export function PipelineScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [branchId, setBranchId] = useState("");
  const [ownerId, setOwnerId] = useState("");
  const [revision, setRevision] = useState(0);
  const [form, setForm] = useState<FormState | null>(null);
  const [showStages, setShowStages] = useState(false);
  const [message, setMessage] = useState("");
  const clearMessage = useCallback(() => setMessage(""), []);
  const [error, setError] = useState("");
  const [moving, setMoving] = useState(false);
  const focusId = useRef("");
  const query = new URLSearchParams({ ...(branchId && { branchId }), ...(ownerId && { ownerId }) }).toString();
  const { rows, problem } = useList<Opportunity>(`/crm/opportunities${query ? `?${query}` : ""}`, revision);
  const { rows: stages = [] } = useList<Stage>("/crm/stages", revision);
  const { rows: branches = [] } = useList<Named>("/branches");
  const { rows: owners = [] } = useList<Named>("/crm/owners");
  const { rows: customers = [] } = useList<Named>("/parties?kind=customer&limit=200");
  const { rows: leads = [] } = useList<{ id: string; name: string; companyName: string; status: string }>("/crm/leads", revision);

  // Fokus tetap pada kartu yang baru dipindah agar bisa lanjut dengan keyboard.
  useEffect(() => {
    if (!focusId.current) return;
    document.querySelector<HTMLElement>(`[data-card="${CSS.escape(focusId.current)}"]`)?.focus();
    focusId.current = "";
  }, [rows]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canEdit = has(user, "sales_orders:create");
  const canConfigure = has(user, "sales_orders:approve");
  const columns = stages.filter((s) => s.active);
  const done = (text: string) => { setForm(null); setError(""); setMessage(text); setRevision((x) => x + 1); };

  async function move(row: Opportunity, stageId: string) {
    const stage = stages.find((s) => s.id === stageId);
    if (!stage || stage.id === row.stageId || moving) return;
    if (stage.kind === "lost") { setForm({ kind: "lost", row, stageId }); return; }
    if (row.stageKind === "won" && stage.kind === "open") { setForm({ kind: "reopen", row, stageId }); return; }
    setMoving(true);
    try {
      await post(`/crm/opportunities/${encodeURIComponent(row.id)}/move`, { stageId, version: row.version });
      focusId.current = row.id;
      done(`${row.title} dipindah ke ${stage.name}.`);
    } catch (failure) {
      setError((failure as Error).message);
      setRevision((x) => x + 1);
    } finally {
      setMoving(false);
    }
  }

  const step = (row: Opportunity, delta: number) => {
    const next = columns[columns.findIndex((s) => s.id === row.stageId) + delta];
    if (next) void move(row, next.id);
  };

  const editing = form?.kind === "edit" ? form.row : undefined;
  const stage = form?.kind === "stage" ? form.stage : undefined;

  return <>
    <PageHeader title={screen.title}>
      {canConfigure && <button type="button" className="button" aria-expanded={showStages} onClick={() => setShowStages((x) => !x)}><Settings2 size={15} /> Atur tahap</button>}
      {canEdit && <button type="button" className="button primary" onClick={() => setForm({ kind: "create" })}><Plus size={15} /> Tambah peluang</button>}
    </PageHeader>
    <div className="filters">
      <Select aria-label="Cabang" value={branchId} onChange={(e) => setBranchId(e.target.value)}>
        <option value="">Semua cabang</option>
        {branches.map((b) => <option key={b.id} value={b.id}>{b.name}</option>)}
      </Select>
      <Select aria-label="Sales" value={ownerId} onChange={(e) => setOwnerId(e.target.value)}>
        <option value="">Semua sales</option>
        {owners.map((o) => <option key={o.id} value={o.id}>{o.name}</option>)}
      </Select>
      {canEdit && <span className="muted">Shift + panah kiri/kanan memindah kartu yang difokus.</span>}
    </div>
    {(problem || error) && <div className="form-message" role="alert"><p>{error || problem}</p></div>}
    <Toast message={message} onShown={clearMessage} />

    {showStages && <>
      <DataTable rows={stages} title="Tahap pipeline" compact columns={[
        { key: "name", label: "Tahap", render: (s) => s.name },
        { key: "sortOrder", label: "Urutan", numeric: true, render: (s) => s.sortOrder },
        { key: "probability", label: "Probabilitas (%)", numeric: true, render: (s) => formatQty(s.probability) },
        { key: "active", label: "Aktif", render: (s) => s.active ? "Ya" : "Tidak" },
        { key: "actions", label: "Aksi", render: (s) => <button type="button" className="button" onClick={() => setForm({ kind: "stage", stage: s })}>Ubah</button> },
      ]} />
      <div className="filters"><button type="button" className="button" onClick={() => setForm({ kind: "stage" })}><Plus size={14} /> Tambah tahap</button></div>
    </>}

    {!rows ? <EmptyState icon={CircleAlert} title="Memuat pipeline…" />
      : <div className="crm-board">
        {columns.map((column, columnIndex) => {
          const cards = rows.filter((r) => r.stageId === column.id);
          return <section key={column.id} className="crm-column" aria-label={`Tahap ${column.name}`}
            onDragOver={(e) => { if (canEdit) e.preventDefault(); }}
            onDrop={(e) => {
              e.preventDefault();
              const row = rows.find((r) => r.id === e.dataTransfer.getData("text/plain"));
              if (row && canEdit) void move(row, column.id);
            }}>
            <header>
              <h2>{column.name}</h2>
              <span className="muted">{cards.length} peluang · Rp {formatDecimal(sumDecimals(cards.map((c) => c.value)))}</span>
            </header>
            <ul>
              {cards.map((row) => <li key={row.id} className="crm-card" tabIndex={0} data-card={row.id} draggable={canEdit}
                aria-label={`${row.title}, tahap ${column.name}`}
                onDragStart={(e) => e.dataTransfer.setData("text/plain", row.id)}
                onKeyDown={(e) => {
                  if (!canEdit || e.target !== e.currentTarget || !e.shiftKey) return;
                  if (e.key !== "ArrowLeft" && e.key !== "ArrowRight") return;
                  e.preventDefault();
                  step(row, e.key === "ArrowLeft" ? -1 : 1);
                }}>
                <strong>{row.title}</strong>
                <span className="muted">{row.subjectName}</span>
                <span>Rp {formatDecimal(row.value)} · {formatQty(row.probability)}%</span>
                <span className="muted">{row.ownerName}{row.expectedCloseDate && ` · tutup ${showDate(row.expectedCloseDate)}`}</span>
                {row.expectedCloseDate && row.expectedCloseDate < today() && !["won", "lost"].includes(row.stageKind)
                  && <Status tone="warn">Lewat perkiraan tutup</Status>}
                {row.quotationNumber && <span className="muted">Penawaran: {row.quotationNumber}</span>}
                {row.lossReason && <span className="muted">Alasan kalah: {row.lossReason}</span>}
                {canEdit && <>
                  <Select aria-label={`Pindah tahap ${row.title}`} value={row.stageId} disabled={moving} onChange={(e) => void move(row, e.target.value)}>
                    {columns.map((s) => <option key={s.id} value={s.id}>{s.name}</option>)}
                  </Select>
                  <div className="crm-card-actions">
                    <button type="button" className="button icon-button" aria-label={`Tahap sebelumnya untuk ${row.title}`} disabled={moving || columnIndex === 0} onClick={() => step(row, -1)}><ChevronLeft /></button>
                    <button type="button" className="button icon-button" aria-label={`Tahap berikutnya untuk ${row.title}`} disabled={moving || columnIndex === columns.length - 1} onClick={() => step(row, 1)}><ChevronRight /></button>
                    <ActionMenu label="Aksi">
                    <button type="button" className="button" onClick={() => setForm({ kind: "edit", row })}>Ubah</button>
                    <button type="button" className="button" onClick={() => setForm({ kind: "activity", row })}>Aktivitas</button>
                    {!row.quotationId && row.stageKind !== "lost" && <button type="button" className="button" onClick={() => setForm({ kind: "quote", row })}>Penawaran</button>}
                    </ActionMenu>
                  </div>
                </>}
              </li>)}
            </ul>
          </section>;
        })}
      </div>}

    {(form?.kind === "create" || editing) && <DocumentForm
      title={editing ? "Ubah peluang" : "Tambah peluang"}
      description={editing?.subjectName ?? "Pilih calon pelanggan atau pelanggan. Cabang dan nama mengikuti calon pelanggan."}
      fields={[
        ...(editing ? [] : [
          { name: "leadId", label: "Calon pelanggan", kind: "select" as const, options: leads.filter((l) => l.status !== "disqualified").map((l) => ({ value: l.id, label: l.companyName || l.name })) },
          { name: "partyId", label: "Pelanggan (bila bukan dari calon pelanggan)", kind: "select" as const, options: options(customers) },
          { name: "branchId", label: "Cabang (bila dari pelanggan)", kind: "select" as const, options: options(branches) },
        ]),
        { name: "title", label: "Judul", value: editing?.title, required: !!editing, hint: editing ? undefined : "Kosongkan untuk memakai nama lead." },
        { name: "value", label: "Nilai", kind: "decimal", required: true, value: editing?.value },
        ...(editing ? [{ name: "probability", label: "Probabilitas (%)", value: formatQty(editing.probability).replace(",00", ""), required: true }] : []),
        { name: "expectedCloseDate", label: "Perkiraan tutup", kind: "date", value: editing?.expectedCloseDate },
        { name: "ownerId", label: "Sales", kind: "select", value: editing?.ownerId, options: options(owners) },
      ]}
      onClose={() => setForm(null)}
      onSave={async (values) => {
        const closeDate = String(values.expectedCloseDate ?? "");
        if (closeDate && closeDate !== editing?.expectedCloseDate && closeDate < today()) {
          throw new Error("Perkiraan tutup harus hari ini atau sesudahnya.");
        }
        const body = { ...values, probability: String(values.probability ?? "").replace(",", "."), version: editing?.version };
        await post(editing ? `/crm/opportunities/${encodeURIComponent(editing.id)}` : "/crm/opportunities", body, editing ? "PUT" : "POST");
        done("Peluang disimpan.");
      }}
    />}

    {form?.kind === "reopen" && <DocumentForm title="Buka kembali peluang"
      description={`Pindahkan ${form.row.title} ke tahap ${stages.find((entry) => entry.id === form.stageId)?.name ?? "terbuka"}?`}
      submitLabel="Pindahkan" fields={[]} onClose={() => setForm(null)} onSave={async () => {
        await post(`/crm/opportunities/${encodeURIComponent(form.row.id)}/move`, { stageId: form.stageId, version: form.row.version });
        focusId.current = form.row.id;
        done("Peluang dibuka kembali.");
      }} />}

    {form?.kind === "lost" && <DocumentForm
      title="Tandai kalah"
      description={form.row.title}
      fields={[{ name: "lossReason", label: "Alasan kalah", kind: "textarea", required: true }]}
      onClose={() => setForm(null)}
      onSave={async (values) => {
        await post(`/crm/opportunities/${encodeURIComponent(form.row.id)}/move`, { ...values, stageId: form.stageId, version: form.row.version });
        focusId.current = form.row.id;
        done(`${form.row.title} ditandai kalah.`);
      }}
    />}

    {form?.kind === "quote" && <QuoteForm opportunity={form.row} onClose={() => setForm(null)} onSaved={() => done("Draf penawaran dibuat.")} />}

    {form?.kind === "activity" && <ActivityForm link={{ opportunityId: form.row.id }} linkName={form.row.title} branches={branches} owners={owners}
      onClose={() => setForm(null)} onSaved={() => done("Aktivitas dicatat.")} />}

    {form?.kind === "stage" && <DocumentForm
      title={stage ? "Ubah tahap" : "Tambah tahap"}
      fields={[
        { name: "name", label: "Nama", required: true, value: stage?.name },
        { name: "sortOrder", label: "Urutan", kind: "integer", required: true, value: stage?.sortOrder ?? 50 },
        { name: "probability", label: "Probabilitas (%)", required: true, value: stage ? formatQty(stage.probability).replace(",00", "") : "" },
        ...(stage?.kind === "open" ? [{ name: "active", label: "Aktif", kind: "check" as const, value: stage.active }] : []),
      ]}
      onClose={() => setForm(null)}
      onSave={async (values) => {
        const body = { ...values, probability: String(values.probability).replace(",", "."), version: stage?.version };
        await post(stage ? `/crm/stages/${encodeURIComponent(stage.id)}` : "/crm/stages", body, stage ? "PUT" : "POST");
        done("Tahap disimpan.");
      }}
    />}
  </>;
}
