import { useEffect, useState } from "react";
import { api } from "@/lib/api";

export function useRbacData<T>(path: string | null, body?: string) {
  const key = path ? JSON.stringify([path, body]) : "";
  const [attempt, setAttempt] = useState(0);
  const [result, setResult] = useState<{ key: string; attempt: number; data?: T; error?: string }>();

  useEffect(() => {
    if (!path) return;
    const controller = new AbortController();
    const request = () => {
      api<T>(path, { signal: controller.signal, ...(body !== undefined && { method: "POST", body }) })
        .then((data) => { if (!controller.signal.aborted) setResult({ key, attempt, data }); })
        .catch((error: Error) => { if (!controller.signal.aborted) setResult({ key, attempt, error: error.message }); });
    };
    const delay = window.setTimeout(request, body === undefined ? 0 : 250);
    return () => { window.clearTimeout(delay); controller.abort(); };
  }, [path, body, key, attempt]);

  const current = result?.key === key && result.attempt === attempt ? result : undefined;
  return { data: current?.data, error: current?.error, loading: !!path && !current,
    retry: () => setAttempt((previous) => previous + 1) };
}
