"use client";

import { useEffect, useState } from "react";
import { Mail, Send, ShieldAlert } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { DataTable, EmptyState, Status } from "@/components/table";
import { DocumentForm } from "@/components/document-form";
import { api, ApiError, has } from "@/lib/api";
import { useSession } from "@/components/session";
import { screens } from "@/lib/navigation";
import { emailOutboxStatusLabels } from "@/lib/f5";

type Rec = Record<string, unknown> & { id: string };

export function EmailSettingsScreen({ path }: { path: string }) {
  const screen = screens.find((item) => item.path === path);
  const user = useSession();
  const [form, setForm] = useState({
    enabled: false,
    host: "",
    port: "587",
    username: "",
    password: "",
    fromEmail: "",
    fromName: "Sirkula ERP",
    useTls: true,
  });
  const [outbox, setOutbox] = useState<Rec[]>([]);
  const [showSendDoc, setShowSendDoc] = useState(false);
  const [problem, setProblem] = useState("");
  const [notice, setNotice] = useState("");
  const [revision, setRevision] = useState(0);

  useEffect(() => {
    api<{ data: Record<string, unknown> }>("/settings/email")
      .then((r) => {
        const d = r.data ?? {};
        setForm({
          enabled: Boolean(d.enabled),
          host: String(d.host ?? ""),
          port: String(d.port ?? "587"),
          username: String(d.username ?? ""),
          password: "",
          fromEmail: String(d.fromEmail ?? ""),
          fromName: String(d.fromName ?? "Sirkula ERP"),
          useTls: d.useTls !== false,
        });
      })
      .catch((e: unknown) => setProblem(e instanceof ApiError ? e.message : "Gagal memuat pengaturan email."));
    api<{ data: Rec[] }>("/email/outbox")
      .then((r) => setOutbox(r.data ?? []))
      .catch(() => undefined);
  }, [revision]);

  if (!screen) return <EmptyState icon={ShieldAlert} title="Halaman tidak tersedia" />;
  const canEdit = has(user, "admin_settings:create");

  async function saveSettings(event: React.FormEvent) {
    event.preventDefault();
    setProblem("");
    setNotice("");
    try {
      await api("/settings/email", {
        method: "PUT",
        body: JSON.stringify({
          enabled: form.enabled,
          host: form.host,
          port: parseInt(form.port || "587", 10),
          username: form.username,
          password: form.password || undefined,
          fromEmail: form.fromEmail,
          fromName: form.fromName,
          useTls: form.useTls,
        }),
      });
      setForm((p) => ({ ...p, password: "" }));
      setNotice("Pengaturan SMTP disimpan.");
      setRevision((x) => x + 1);
    } catch (e: unknown) {
      setProblem(e instanceof ApiError ? e.message : "Gagal menyimpan pengaturan SMTP.");
    }
  }

  return <>
    <PageHeader title={screen.title}>
      <button type="button" className="button" onClick={() => setShowSendDoc(true)}>
        <Send size={14} /> Kirim Dokumen via Email
      </button>
    </PageHeader>

    {problem && <div className="form-message" role="alert"><p>{problem}</p></div>}
    {notice && <p className="notice" role="status">{notice}</p>}

    <form onSubmit={(e) => void saveSettings(e)} style={{ maxWidth: 640, marginBottom: 28 }}>
      <div className="form-fields">
        <label className="form-field" style={{ flexDirection: "row", alignItems: "center", gap: 8 }}>
          <input type="checkbox" checked={form.enabled} disabled={!canEdit} onChange={(e) => setForm({ ...form, enabled: e.target.checked })} />
          <span>Aktifkan pengiriman SMTP</span>
        </label>
        <label className="form-field" style={{ flexDirection: "row", alignItems: "center", gap: 8 }}>
          <input type="checkbox" checked={form.useTls} disabled={!canEdit} onChange={(e) => setForm({ ...form, useTls: e.target.checked })} />
          <span>Gunakan TLS</span>
        </label>
        <label className="form-field"><span>Host SMTP</span>
          <input value={form.host} disabled={!canEdit} placeholder="smtp.perusahaan.id" onChange={(e) => setForm({ ...form, host: e.target.value })} />
        </label>
        <label className="form-field"><span>Port</span>
          <input type="number" value={form.port} disabled={!canEdit} onChange={(e) => setForm({ ...form, port: e.target.value })} />
        </label>
        <label className="form-field"><span>Username SMTP</span>
          <input value={form.username} disabled={!canEdit} onChange={(e) => setForm({ ...form, username: e.target.value })} />
        </label>
        <label className="form-field"><span>Kata sandi SMTP (tulis saja)</span>
          <input type="password" value={form.password} disabled={!canEdit} placeholder="Kosongkan bila tidak berubah" onChange={(e) => setForm({ ...form, password: e.target.value })} />
        </label>
        <label className="form-field"><span>Email pengirim</span>
          <input value={form.fromEmail} disabled={!canEdit} placeholder="noreply@perusahaan.id" onChange={(e) => setForm({ ...form, fromEmail: e.target.value })} />
        </label>
        <label className="form-field"><span>Nama pengirim</span>
          <input value={form.fromName} disabled={!canEdit} onChange={(e) => setForm({ ...form, fromName: e.target.value })} />
        </label>
      </div>
      {canEdit && (
        <div style={{ marginTop: 12 }}>
          <button type="submit" className="button primary"><Mail size={14} /> Simpan Pengaturan Email</button>
        </div>
      )}
    </form>

    <section style={{ borderTop: "1px solid var(--border)", paddingTop: 16 }}>
      <h2 style={{ marginTop: 0, fontSize: 15 }}>Kotak Keluar Email</h2>
      {outbox.length === 0 ? <EmptyState icon={ShieldAlert} title="Belum ada email keluar" description="Riwayat pengiriman notifikasi dan dokumen via email tampil di sini." /> : (
        <DataTable rows={outbox} title="Riwayat email keluar" columns={[
          { key: "createdAt", label: "Waktu", render: (r) => String(r.createdAt ?? "—") },
          { key: "to", label: "Tujuan", render: (r) => Array.isArray(r.to) ? r.to.join(", ") : String(r.to ?? "—") },
          { key: "subject", label: "Subjek", render: (r) => String(r.subject ?? "—") },
          { key: "entity", label: "Dokumen", render: (r) => String(r.entity ?? "—") },
          { key: "status", label: "Status", render: (r) => {
            const st = emailOutboxStatusLabels[String(r.status ?? "queued")] ?? { label: String(r.status ?? "queued") };
            return <Status tone={st.tone}>{st.label}</Status>;
          } },
        ]} />
      )}
    </section>

    {showSendDoc && (
      <DocumentForm
        title="Kirim Dokumen via Email"
        submitLabel="Kirim"
        fields={[
          {
            name: "entity",
            label: "Jenis dokumen",
            kind: "select",
            required: true,
            value: "sales_invoice",
            options: [
              { value: "sales_invoice", label: "Faktur Penjualan" },
              { value: "sales_order", label: "Pesanan Penjualan" },
              { value: "quotation", label: "Penawaran" },
              { value: "purchase_order", label: "Pesanan Pembelian" },
            ],
          },
          { name: "entityId", label: "Referensi dokumen", required: true, value: "" },
          { name: "to", label: "Alamat email tujuan (pisah koma)", required: true, value: "" },
          { name: "subject", label: "Subjek", required: true, value: "Dokumen dari Sirkula ERP" },
          { name: "body", label: "Pesan", kind: "textarea", value: "Terlampir dokumen transaksi untuk ditinjau." },
        ]}
        onClose={() => setShowSendDoc(false)}
        onSave={async (v) => {
          await api("/email/send-document", {
            method: "POST",
            body: JSON.stringify({
              entity: v.entity,
              entityId: v.entityId,
              to: String(v.to ?? "").split(",").map((s) => s.trim()).filter(Boolean),
              subject: v.subject,
              body: v.body,
            }),
          });
          setShowSendDoc(false);
          setNotice("Permintaan kirim dokumen dicatat di kotak keluar email.");
          setRevision((x) => x + 1);
        }}
      />
    )}
  </>;
}
