"use client";

import { useRef, useState, type FormEvent } from "react";
import { PageHeader } from "@/components/page-header";
import { Select } from "@/components/select";
import { useSession } from "@/components/session";
import { useDisplayPreferences } from "@/components/display-preferences";
import { api, has } from "@/lib/api";
import { accents, companyLogo, dashboardCards, densities, type CompanyPreferences, type UserPreferences } from "@/lib/display-preferences";

const presets: Record<string, string> = { indigo: "#6940da", blue: "#1d57a5", teal: "#126b6d", emerald: "#18734a", slate: "#4c5972", amber: "#8b5309" };

function AccentForm({ company, busy, onSave }: { company: CompanyPreferences; busy: boolean; onSave: (value: string) => void }) {
  const [value, setValue] = useState(company.accentColor);
  const hex = presets[value] ?? value;
  const valid = /^#[0-9a-f]{6}$/i.test(hex);
  return <form className="report-filters accent-form" onSubmit={(event) => { event.preventDefault(); if (valid) onSave(value); }}>
    <div className="form-field"><span>Warna aksen</span>
      <div className="inline-actions">
        {company.allowedAccentColors.map((name) => <button key={name} type="button" className="swatch" style={{ background: presets[name] }}
          aria-label={accents[name as keyof typeof accents] ?? name} title={accents[name as keyof typeof accents] ?? name}
          aria-pressed={value === name} disabled={busy} onClick={() => setValue(name)} />)}
        <input type="color" className="swatch" aria-label="Pilih warna lain" title="Pilih warna lain" disabled={busy}
          value={valid ? hex : "#000000"} onChange={(event) => setValue(event.target.value)} />
        <input className="hex-input" aria-label="Kode warna" value={hex} maxLength={7} disabled={busy} onChange={(event) => setValue(event.target.value.trim())} />
      </div>
    </div>
    <button className="button primary" disabled={busy || !valid}>Simpan warna</button>
  </form>;
}

export function AppearanceScreen() {
  const user = useSession();
  const { company, personal, companyError, personalError, setCompany, setPersonal } = useDisplayPreferences();
  const [companyFeedback, setCompanyFeedback] = useState<{ message: string; error?: boolean }>();
  const [personalFeedback, setPersonalFeedback] = useState<{ message: string; error?: boolean }>();
  const [companyBusy, setCompanyBusy] = useState(false);
  const [personalBusy, setPersonalBusy] = useState(false);
  const logoInput = useRef<HTMLInputElement>(null);
  const [selectedLogo, setSelectedLogo] = useState<File>();
  const logo = companyLogo(company);
  const canEditCompany = has(user, "admin_settings:create");

  async function saveCompany(path: string, options: RequestInit) {
    setCompanyBusy(true);
    setCompanyFeedback(undefined);
    try {
      const { data } = await api<{ data: CompanyPreferences }>(path, options);
      setCompany(data);
      setCompanyFeedback({ message: "Tampilan perusahaan disimpan." });
      return true;
    } catch (error) {
      setCompanyFeedback({ message: (error as Error).message, error: true });
      return false;
    } finally {
      setCompanyBusy(false);
    }
  }

  async function savePersonal(event: FormEvent<HTMLFormElement>) {
    event.preventDefault();
    const values = new FormData(event.currentTarget);
    const selected = new Set(values.getAll("visibleCards"));
    const hiddenDashboardCards = [
      ...(personal?.hiddenDashboardCards ?? []).filter((card) => !Object.hasOwn(dashboardCards, card)),
      ...Object.keys(dashboardCards).filter((card) => !selected.has(card)),
    ];
    setPersonalBusy(true);
    try {
      const { data } = await api<{ data: UserPreferences }>("/preferences/user", {
        method: "PUT", body: JSON.stringify({ tableDensity: values.get("tableDensity"), hiddenDashboardCards }),
      });
      setPersonal(data);
      setPersonalFeedback({ message: "Preferensi Anda disimpan." });
    } catch (error) {
      setPersonalFeedback({ message: (error as Error).message, error: true });
    } finally {
      setPersonalBusy(false);
    }
  }

  return <>
    <PageHeader title="Tampilan" />
    <div className="appearance-settings">
      {canEditCompany && <section>
        <h2>Tampilan perusahaan</h2>
        {companyError && <p role="alert">{companyError}</p>}
        {!company && !companyError && <p role="status">Memuat tampilan perusahaan…</p>}
        {company && <>
          <AccentForm key={company.accentColor} company={company} busy={companyBusy}
            onSave={(accentColor) => void saveCompany("/preferences/company", { method: "PUT", body: JSON.stringify({ accentColor }) })} />
          <form className="report-filters" onSubmit={async (event) => {
            event.preventDefault();
            if (!selectedLogo || selectedLogo.size === 0 || selectedLogo.size > 1048576 || !["image/png", "image/jpeg"].includes(selectedLogo.type)) {
              setCompanyFeedback({ message: "Pilih berkas PNG atau JPEG dengan ukuran maksimal 1 MB.", error: true });
              return;
            }
            const body = new FormData();
            body.set("file", selectedLogo);
            if (await saveCompany("/preferences/company/logo", { method: "POST", body })) setSelectedLogo(undefined);
          }}>
            {logo && <img className="company-logo-preview" src={logo} alt="Logo perusahaan" />}
            <div className="form-field"><span>Logo perusahaan</span>
              <input ref={logoInput} type="file" accept="image/png,image/jpeg" hidden onChange={(event) => {
                const file = event.currentTarget.files?.[0];
                if (file) setSelectedLogo(file);
                event.currentTarget.value = "";
              }} />
              <div className="inline-actions">
                <button type="button" className="button" disabled={companyBusy} onClick={() => logoInput.current?.click()}>Pilih berkas</button>
                <span className="muted selected-logo" role="status">{selectedLogo?.name ?? "Belum ada berkas dipilih"}</span>
              </div>
              <small className="muted">PNG atau JPEG, maksimal 1 MB dan 2048 × 2048 piksel</small>
            </div>
            <div className="inline-actions">
              <button className="button primary" disabled={companyBusy || !selectedLogo}>Unggah logo</button>
              {logo && <button type="button" className="button" disabled={companyBusy}
                onClick={() => void saveCompany("/preferences/company/logo", { method: "DELETE" })}>Hapus logo</button>}
            </div>
          </form>
        </>}
        {companyFeedback && <p role={companyFeedback.error ? "alert" : "status"}>{companyFeedback.message}</p>}
      </section>}
      <section>
        <h2>Tampilan saya</h2>
        {personalError && <p role="alert">{personalError}</p>}
        {!personal && !personalError && <p role="status">Memuat preferensi Anda…</p>}
        {personal && <form onSubmit={savePersonal}>
          <label className="form-field"><span>Kepadatan tabel</span>
            <Select name="tableDensity" defaultValue={personal.tableDensity} disabled={personalBusy}>
              {Object.entries(densities).map(([key, label]) => <option key={key} value={key}>{label}</option>)}
            </Select>
          </label>
          <fieldset className="form-group">
            <legend>Kartu Beranda yang ditampilkan</legend>
            <div className="form-choices dashboard-card-choices">
              {Object.entries(dashboardCards).map(([key, label]) => <label className="form-choice" key={key}>
                <input type="checkbox" name="visibleCards" value={key} disabled={personalBusy} defaultChecked={!personal.hiddenDashboardCards.includes(key)} /> {label}
              </label>)}
            </div>
          </fieldset>
          <button className="button primary" disabled={personalBusy}>Simpan preferensi</button>
        </form>}
        {personalFeedback && <p role={personalFeedback.error ? "alert" : "status"}>{personalFeedback.message}</p>}
      </section>
    </div>
  </>;
}
