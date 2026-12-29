"use client";

import { useEffect, useState } from "react";
import { api, has } from "@/lib/api";
import { showDate } from "@/lib/business-date";
import { DocumentForm } from "./document-form";
import { useSession } from "./session";

const signable = ["quotation", "sales_order", "sales_invoice", "purchase_order"];
const states: Record<string, [string, string]> = {
  valid: ["Berlaku", "status posted"], changed: ["Dokumen berubah", "warn"],
  cancelled: ["Dibatalkan", "status cancelled"], tampered: ["Tidak sah", "status cancelled"],
};

type Status = { enabled: boolean; enrolled: boolean; resetAt?: string; resetBy?: string };
type Signature = { signerName: string; signerTitle?: string; signedAt: string; state: string; verifyUrl: string; mine: boolean };
type Enrollment = { secret: string; qr: string };
type Step = "password" | "sign" | { enrollment: Enrollment };

const post = <T,>(path: string, body: unknown) => api<{ data: T }>(path, { method: "POST", body: JSON.stringify(body) });

/** Tanda tangan elektronik dokumen: daftar, aktivasi authenticator, dan tanda tangani. */
export function SignaturePanel({ entity, id, posted, updatedAt, onSigned }: { entity: string; id: string; posted: boolean; updatedAt?: string; onSigned: () => void }) {
  const user = useSession();
  const [status, setStatus] = useState<Status>();
  const [list, setList] = useState<Signature[]>([]);
  const [documentHash, setDocumentHash] = useState("");
  const [problem, setProblem] = useState("");
  const [step, setStep] = useState<Step>();
  const [revision, setRevision] = useState(0);
  const supported = signable.includes(entity);
  const path = `/signatures/${encodeURIComponent(entity)}/${encodeURIComponent(id)}`;

  useEffect(() => {
    if (!supported) return;
    const controller = new AbortController();
    Promise.all([api<{ data: Status }>("/signing/status", { signal: controller.signal }), api<{ data: Signature[]; documentHash: string }>(path, { signal: controller.signal })])
      .then(([current, signatures]) => { if (!controller.signal.aborted) { setStatus(current.data); setList(signatures.data ?? []); setDocumentHash(signatures.documentHash); setProblem(""); } })
      .catch((error: Error) => { if (!controller.signal.aborted) setProblem(error.message); });
    return () => controller.abort();
  }, [supported, path, updatedAt, revision]);

  if (!supported || (!problem && !status?.enabled)) return null;
  const canSign = posted && has(user, "signatures:approve") && !list.some((item) => item.mine && item.state === "valid");
  const close = () => setStep(undefined);

  return <section>
    <h3>Tanda tangan</h3>
    {problem && <p role="alert">{problem}</p>}
    {list.map((item) => <div className="signature-row" key={item.verifyUrl}>
      <strong>{item.signerName}</strong>
      <span className="muted">{item.signerTitle ? `${item.signerTitle} · ` : ""}{showDate(item.signedAt, true)}</span>
      <span className="inline-actions">
        <span className={`badge ${states[item.state]?.[1] ?? ""}`}>{states[item.state]?.[0] ?? item.state}</span>
        <a href={item.verifyUrl} target="_blank" rel="noreferrer">Verifikasi</a>
      </span>
    </div>)}
    {!problem && !list.length && <p className="muted">{posted ? "Belum ditandatangani." : "Bisa ditandatangani setelah diposting."}</p>}
    {status?.resetAt && <p className="muted">Authenticator direset {status.resetBy} pada {status.resetAt}.</p>}
    {canSign && <button type="button" className="button" onClick={() => setStep(status?.enrolled ? "sign" : "password")}>
      {status?.enrolled ? "Tanda tangani" : "Aktifkan tanda tangan"}
    </button>}

    {step === "password" && <DocumentForm key="password" title="Aktifkan tanda tangan" submitLabel="Lanjut"
      description="Anda perlu aplikasi authenticator di ponsel, misalnya Google Authenticator. Gambar tanda tangan tidak disimpan."
      fields={[{ name: "password", label: "Kata sandi Anda", kind: "password", required: true }]} onClose={close}
      onSave={async (body) => { setStep({ enrollment: (await post<Enrollment>("/signing/enroll", body)).data }); }} />}
    {typeof step === "object" && <DocumentForm key="code" title="Pindai kode QR" submitLabel="Aktifkan" size="default"
      description="Pindai dengan aplikasi authenticator, lalu isi kode 6 digit yang muncul. Jangan bagikan layar ini."
      fields={[
        { name: "qr", label: "Kode QR", render: () => <div className="signing-enroll">
          {/* eslint-disable-next-line @next/next/no-img-element */}
          <img src={step.enrollment.qr} alt="Kode QR authenticator" width={180} height={180} />
          <p className="muted">Tidak bisa memindai? Ketik kunci ini: <code>{step.enrollment.secret}</code></p>
        </div> },
        { name: "code", label: "Kode 6 digit", required: true, max: 7 },
      ]} onClose={close}
      onSave={async ({ code }) => {
        await post("/signing/confirm", { code: String(code) });
        setStatus((current) => current && { ...current, enrolled: true, resetAt: undefined });
        setStep(undefined);
      }} />}
    {step === "sign" && <DocumentForm key="sign" title="Tanda tangani dokumen" submitLabel="Tanda tangani"
      description={`Anda menandatangani atas nama ${user.name}. Periksa dokumennya lebih dulu. Tunggu kode baru bila kode sebelumnya sudah dipakai.`}
      fields={[{ name: "password", label: "Kata sandi Anda", kind: "password", required: true }, { name: "code", label: "Kode 6 digit", required: true, max: 7 }]}
      onClose={close} onSave={async (body) => {
        await post(path, { ...body, documentHash });
        setStep(undefined);
        setRevision((value) => value + 1);
        onSigned();
      }} />}
  </section>;
}
