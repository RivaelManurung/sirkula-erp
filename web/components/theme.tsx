"use client";

import { useEffect, useState } from "react";
import { Monitor, Moon, Sun } from "lucide-react";

const themes = [
  { value: "system", title: "Ikuti sistem", icon: Monitor },
  { value: "light", title: "Terang", icon: Sun },
  { value: "dark", title: "Gelap", icon: Moon },
] as const;

export function ThemePicker() {
  const [theme, setTheme] = useState("system");
  useEffect(() => {
    setTheme(document.documentElement.dataset.theme ?? "system");
  }, []);

  return (
    <fieldset className="theme-picker">
      <legend>Tampilan</legend>
      {themes.map(({ value, title, icon: Icon }) => (
        <button key={value} type="button" aria-label={title} title={title} className="button icon-button"
          aria-pressed={theme === value}
          onClick={() => {
            setTheme(value);
            if (value === "system") delete document.documentElement.dataset.theme;
            else document.documentElement.dataset.theme = value;
            try { localStorage.setItem("sirkula-theme", value); } catch {}
          }}>
          <Icon />
        </button>
      ))}
    </fieldset>
  );
}
