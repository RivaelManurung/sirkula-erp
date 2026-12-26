"use client";

import { useEffect, useState } from "react";
import { useSession } from "@/components/session";
import { api, has } from "./api";

type Person = { id: string; name: string; email: string };

export function useActorName() {
  const user = useSession();
  const canListUsers = has(user, "admin_settings:view");
  const [people, setPeople] = useState<Person[]>([]);

  useEffect(() => {
    if (!canListUsers) return;
    const controller = new AbortController();
    api<{ data: Person[] | null }>("/users", { signal: controller.signal })
      .then(({ data }) => { if (!controller.signal.aborted) setPeople(data ?? []); })
      .catch(() => {});
    return () => controller.abort();
  }, [canListUsers, user.id]);

  return (id: unknown, email?: unknown): string => {
    const knownEmail = typeof email === "string" && email ? email : undefined;
    if (id === user.id || knownEmail === user.email) return user.name;
    const person = canListUsers ? people.find((person) => person.id === id || person.email === knownEmail) : undefined;
    return person?.name || knownEmail || (id ? "Pengguna" : "—");
  };
}
