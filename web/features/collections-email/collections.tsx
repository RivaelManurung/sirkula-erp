"use client";

import { today } from "@/lib/business-date";
import { useEffect, useState, useCallback } from "react";
import { BellRing, CalendarClock, CircleAlert, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { api, ApiError, has } from "@/lib/api";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { compareDecimal, formatDecimal } from "@/lib/decimal";
import { promiseStatusLabels, reminderChannelLabels } from "@/lib/distribution-labels";
import { Toast } from "@/components/toast";

type Rec = Record<string, unknown> & { id: string };

export function CollectionsScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [overdue, setOverdue] = useState<Rec[]>();
  const [promises, setPromises] = useState<Rec[]>([]);
  const [remindTarget, setRemindTarget] = useState<Rec | null>(null);
  const [promiseTarget, setPromiseTarget] = useState<Rec | null>(null);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const clearNotice = useCallback(() => setNotice(""), []);
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    api<{ data: Rec[] }>("/collections/overdue")
      .then((r) => {
        setOverdue((r.data ?? []).map((x) => ({ ...x, id: String(x.id) })));
        setProblem("");
      })
      .catch((e: unknown) => { setOverdue([]); setProblem(e instanceof ApiError ? e.message : "Gagal memuat faktur lewat jatuh tempo."); });
    api<{ data: Rec[] }>("/collections/promises")
      .then((r) => setPromises(r.data ?? []))
      .catch(() => undefined);
  }, [revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canCreate = has(user, "invoices_payments:create");

  async function updatePromiseStatus(row: Rec, status: "kept" | "broken") {
    try {
      await api(`/collections/promises/${encodeURIComponent(row.id)}`, {
        method: "PUT",
        body: JSON.stringify({ status }),
      });
      setNotice("Status janji bayar diperbarui.");
      setRevision((x) => x + 1);
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal memperbarui janji bayar.");
    }
  }

  return <>
    <PageHeader title={screen.title} />
    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    <Toast message={notice} onShown={clearNotice} />

    {!overdue ? <EmptyState icon={CircleAlert} title="Memuat penagihan piutang…" />
      : overdue.length === 0 ? <EmptyState icon={ShieldAlert} title="Tidak ada faktur lewat jatuh tempo" description="Semua piutang jatuh tempo sudah tertagih atau belum melewati tanggal jatuh tempo." />
        : <DataTable rows={overdue} title="Faktur lewat jatuh tempo" columns={[
          { key: "invoiceNumber", label: "No. faktur", render: (r) => String(r.docNumber || "—") },
          { key: "customerName", label: "Pelanggan", render: (r) => String(r.customerName ?? "—") },
          { key: "dueDate", label: "Jatuh tempo", render: (r) => String(r.dueDate ?? "—") },
          { key: "daysOverdue", label: "Lewat (hari)", numeric: true, render: (r) => <Status tone="bad">{String(r.daysOverdue ?? 0)}</Status> },
          { key: "outstandingAmount", label: "Sisa piutang", numeric: true, render: (r) => formatDecimal(String(r.outstandingAmount ?? "0")) },
          { key: "latestReminderStage", label: "Pengingat terakhir", render: (r) => r.latestReminderStage ? `Tahap ${String(r.latestReminderStage)}` : "Belum ada" },
          { key: "id", label: "Aksi", render: (r) => canCreate ? (
            <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
              <button type="button" className="button" onClick={() => setRemindTarget(r)}><BellRing size={13} /> Pengingat</button>
              <button type="button" className="button" onClick={() => setPromiseTarget(r)}><CalendarClock size={13} /> Janji bayar</button>
            </div>
          ) : null },
        ]} />}

    {promises.length > 0 && (
      <section className="report-section">
        <h2 style={{ marginTop: 0, fontSize: 15 }}>Catatan Janji Bayar</h2>
        <DataTable rows={promises} title="Daftar janji bayar" columns={[
          { key: "customerName", label: "Pelanggan", render: (r) => String(r.customerName ?? "—") },
          { key: "invoiceNumber", label: "Faktur", render: (r) => String(r.invoiceNumber ?? "—") },
          { key: "promisedDate", label: "Tanggal janji", render: (r) => String(r.promisedDate ?? "—") },
          { key: "promisedAmount", label: "Nominal janji", numeric: true, render: (r) => {
            const amount = String(r.promisedAmount ?? "0");
            const invoice = overdue?.find((entry) => entry.docNumber === r.invoiceNumber);
            return r.status === "open" && invoice?.outstandingAmount && compareDecimal(amount, String(invoice.outstandingAmount)) > 0
              ? <Status tone="warn">{formatDecimal(amount)} · Melebihi sisa</Status> : formatDecimal(amount);
          } },
          { key: "status", label: "Status", render: (r) => {
            const st = promiseStatusLabels[String(r.status ?? "open")] ?? { label: String(r.status ?? "open") };
            return <Status tone={st.tone}>{st.label}</Status>;
          } },
          { key: "id", label: "Aksi", render: (r) => canCreate && r.status === "open" ? (
            <div style={{ display: "flex", gap: 6 }}>
              <button type="button" className="button" onClick={() => void updatePromiseStatus(r, "kept")}>Ditepati</button>
              <button type="button" className="button" onClick={() => void updatePromiseStatus(r, "broken")}>Terlewat</button>
            </div>
          ) : null },
        ]} />
      </section>
    )}

    {remindTarget && (
      <DocumentForm
        title={`Catat Pengingat Piutang: ${String(remindTarget.docNumber ?? "")}`}
        submitLabel="Simpan Pengingat"
        fields={[
          { name: "stage", label: "Tahap pengingat", kind: "select", required: true, value: "1", options: [{ value: "1", label: "Tahap 1 — Ramah" }, { value: "2", label: "Tahap 2 — Tegas" }, { value: "3", label: "Tahap 3 — Peringatan akhir" }] },
          { name: "channel", label: "Saluran", kind: "select", required: true, value: "manual", options: Object.entries(reminderChannelLabels).map(([value, label]) => ({ value, label })) },
          { name: "notes", label: "Catatan tindak lanjut", kind: "textarea", value: "" },
        ]}
        onClose={() => setRemindTarget(null)}
        onSave={async (v) => {
          await api("/collections/reminders", {
            method: "POST",
            body: JSON.stringify({
              invoiceId: remindTarget.id,
              customerId: remindTarget.customerId,
              stage: parseInt(String(v.stage ?? "1"), 10),
              channel: v.channel,
              notes: v.notes,
            }),
          });
          setRemindTarget(null);
          setNotice("Pengingat piutang dicatat.");
          setRevision((x) => x + 1);
        }}
      />
    )}

    {promiseTarget && (
      <DocumentForm
        title={`Catat Janji Bayar: ${String(promiseTarget.docNumber ?? "")}`}
        submitLabel="Simpan Janji"
        fields={[
          { name: "promisedDate", label: "Tanggal janji bayar", kind: "date", required: true, value: today() },
          { name: "promisedAmount", label: "Nominal janji", kind: "decimal", required: true, value: String(promiseTarget.outstandingAmount ?? "0.00") },
          { name: "notes", label: "Catatan", kind: "textarea", value: "" },
        ]}
        onClose={() => setPromiseTarget(null)}
        onSave={async (v) => {
          if (compareDecimal(String(v.promisedAmount), String(promiseTarget.outstandingAmount ?? "0")) > 0) {
            throw new Error("Nominal janji bayar melebihi sisa piutang.");
          }
          await api("/collections/promises", {
            method: "POST",
            body: JSON.stringify({
              invoiceId: promiseTarget.id,
              customerId: promiseTarget.customerId,
              promisedDate: v.promisedDate,
              promisedAmount: v.promisedAmount,
              status: "open",
              notes: v.notes,
            }),
          });
          setPromiseTarget(null);
          setNotice("Janji bayar dicatat.");
          setRevision((x) => x + 1);
        }}
      />
    )}
  </>;
}
