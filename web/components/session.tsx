"use client";

import { createContext, useContext, useEffect, useState } from "react";
import { ShieldAlert } from "lucide-react";
import { api, ApiError, type SessionUser } from "@/lib/api";
import { EmptyState } from "./table";

const Session = createContext<SessionUser | null>(null);

export function useSession() {
  const user = useContext(Session);
  if (!user) throw new Error("Sesi tidak tersedia");
  return user;
}

export function SessionGate({ children }: { children: React.ReactNode }) {
  const [user, setUser] = useState<SessionUser>();
  const [error, setError] = useState("");
  const [attempt, setAttempt] = useState(0);

  useEffect(() => {
    const controller = new AbortController();
    api<{ user: SessionUser }>("/auth/me", { signal: controller.signal })
      .then(({ user }) => setUser(user))
      .catch((failure: Error) => {
        if (controller.signal.aborted) return;
        if (failure instanceof ApiError && failure.status === 401) {
          window.location.replace("/login");
        } else {
          setError(failure.message);
        }
      });
    return () => controller.abort();
  }, [attempt]);

  if (!user) {
    return (
      <main id="konten" className="session-gate" tabIndex={-1}>
        <EmptyState icon={ShieldAlert} title={error ? "Sesi gagal dimuat" : "Memeriksa sesi…"}
          description={error}
          action={error && <button className="button" onClick={() => { setError(""); setAttempt(attempt + 1); }}>Coba lagi</button>} />
      </main>
    );
  }

  return <Session.Provider value={user}>{children}</Session.Provider>;
}
