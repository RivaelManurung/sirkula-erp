import { Brand } from "@/components/brand";
import { ThemePicker } from "@/components/theme";
import { LoginForm } from "./form";

export const metadata = { title: "Masuk" };

export default function LoginPage() {
  return (
    <main className="login" id="konten" tabIndex={-1}>
      <div className="login-top">
        <div className="login-brand"><Brand /> Sirkula ERP</div>
        <ThemePicker />
      </div>
      <div className="login-center">
        <section className="login-card" aria-labelledby="login-title">
          <h1 id="login-title">Masuk ke Sirkula</h1>
          <p>Gunakan akun yang diberikan oleh admin.</p>
          <LoginForm />
        </section>
      </div>
      <div className="login-footer">Sirkula ERP</div>
    </main>
  );
}
