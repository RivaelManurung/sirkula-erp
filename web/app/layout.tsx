import type { Metadata } from "next";
import "@fontsource-variable/inter";
import "./globals.css";

export const metadata: Metadata = {
  title: { default: "Sirkula ERP", template: "%s · Sirkula ERP" },
  description: "Ruang kerja Sirkula ERP",
};

const initialTheme = `try {
  const theme = localStorage.getItem("sirkula-theme");
  if (theme === "light" || theme === "dark") document.documentElement.dataset.theme = theme;
} catch {}`;

export default function RootLayout({ children }: { children: React.ReactNode }) {
  return (
    <html lang="id" suppressHydrationWarning>
      <head><script dangerouslySetInnerHTML={{ __html: initialTheme }} /></head>
      <body>
        <a href="#konten" className="skip-link">Lewati ke konten</a>
        {children}
      </body>
    </html>
  );
}
