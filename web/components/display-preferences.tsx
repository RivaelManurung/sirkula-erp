"use client";

import { createContext, useContext, useEffect, useState, type ReactNode } from "react";
import { api } from "@/lib/api";
import type { CompanyPreferences, UserPreferences } from "@/lib/display-preferences";
import { onAccent } from "@/lib/display-preferences";

type Preferences = {
  company?: CompanyPreferences;
  personal?: UserPreferences;
  companyError: string;
  personalError: string;
  setCompany: (value: CompanyPreferences) => void;
  setPersonal: (value: UserPreferences) => void;
};

const DisplayPreferences = createContext<Preferences | null>(null);

export function useDisplayPreferences() {
  const preferences = useContext(DisplayPreferences);
  if (!preferences) throw new Error("Preferensi tampilan tidak tersedia");
  return preferences;
}

export function DisplayPreferencesProvider({ children }: { children: ReactNode }) {
  const [company, setCompany] = useState<CompanyPreferences>();
  const [personal, setPersonal] = useState<UserPreferences>();
  const [companyError, setCompanyError] = useState("");
  const [personalError, setPersonalError] = useState("");

  useEffect(() => {
    const controller = new AbortController();
    const options = { signal: controller.signal };
    api<{ data: CompanyPreferences }>("/preferences/company", options)
      .then(({ data }) => { if (!controller.signal.aborted) setCompany(data); })
      .catch((error: Error) => { if (!controller.signal.aborted) setCompanyError(error.message); });
    api<{ data: UserPreferences }>("/preferences/user", options)
      .then(({ data }) => { if (!controller.signal.aborted) setPersonal(data); })
      .catch((error: Error) => { if (!controller.signal.aborted) setPersonalError(error.message); });
    return () => controller.abort();
  }, []);

  useEffect(() => {
    const root = document.documentElement;
    const accent = company?.accentColor ?? "indigo";
    const custom = accent.startsWith("#");
    root.dataset.accent = custom ? "custom" : accent;
    if (custom) {
      root.style.setProperty("--custom-accent", accent);
      root.style.setProperty("--on-accent", onAccent(accent));
    }
    root.dataset.tableDensity = personal?.tableDensity ?? "normal";
    return () => {
      delete root.dataset.accent; delete root.dataset.tableDensity;
      root.style.removeProperty("--custom-accent"); root.style.removeProperty("--on-accent");
    };
  }, [company?.accentColor, personal?.tableDensity]);

  return <DisplayPreferences.Provider value={{ company, personal, companyError, personalError, setCompany, setPersonal }}>
    {children}
  </DisplayPreferences.Provider>;
}
