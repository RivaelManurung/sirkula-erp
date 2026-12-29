"use client";

import { useEffect } from "react";
import { toast, type ToastTone } from "@/lib/toast";

/** Menampilkan isi state pesan sebagai toast, lalu mengosongkannya agar pesan yang sama bisa muncul lagi. */
export function Toast({ message, tone, onShown }: { message?: string; tone?: ToastTone; onShown: () => void }) {
  useEffect(() => {
    if (!message) return;
    toast(message, tone);
    onShown();
  }, [message, tone, onShown]);
  return null;
}
