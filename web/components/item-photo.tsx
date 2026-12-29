"use client";

import { useCallback, useEffect, useState } from "react";
import { ImageOff } from "lucide-react";
import { api, has } from "@/lib/api";
import { useSession } from "./session";

type Attachment = { id: string; fileName: string; mimeType: string };

/** Foto barang: lampiran gambar terbaru milik barang tersebut. */
export function ItemPhoto({ itemId, name }: { itemId: string; name: string }) {
  const user = useSession();
  const canUpload = has(user, ["items:create", "items:edit"]);
  const [photo, setPhoto] = useState<Attachment | null>();
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState("");

  const load = useCallback(async () => {
    const query = new URLSearchParams({ entity: "item", entityId: itemId });
    const { data } = await api<{ data: Attachment[] | null }>(`/attachments?${query}`);
    setPhoto(data?.find((file) => file.mimeType === "image/png" || file.mimeType === "image/jpeg") ?? null);
  }, [itemId]);
  // Peran tanpa akses master barang tetap melihat halaman, hanya tanpa foto.
  useEffect(() => { load().catch(() => setPhoto(null)); }, [load]);

  async function upload(file: File) {
    const body = new FormData();
    body.set("entity", "item");
    body.set("entityId", itemId);
    body.set("file", file);
    setBusy(true);
    setError("");
    try {
      await api("/attachments", { method: "POST", body });
      await load();
    } catch (failure) {
      setError((failure as Error).message);
    } finally {
      setBusy(false);
    }
  }

  return <figure className="item-photo">
    {photo
      // eslint-disable-next-line @next/next/no-img-element -- berkas privat di balik sesi, bukan aset statis
      ? <img src={`/api/attachments/${encodeURIComponent(photo.id)}/download`} alt={`Foto ${name}`} />
      : <div className="item-photo-empty"><ImageOff aria-hidden /><span>{photo === undefined ? "Memuat foto…" : "Belum ada foto"}</span></div>}
    {canUpload && <label className="button">
      {busy ? "Mengunggah…" : photo ? "Ganti foto" : "Unggah foto"}
      <input type="file" className="sr-only" accept="image/png,image/jpeg" disabled={busy} onChange={(event) => {
        const file = event.target.files?.[0];
        event.target.value = "";
        if (file) void upload(file);
      }} />
    </label>}
    {error && <p className="form-message" role="alert">{error}</p>}
  </figure>;
}
