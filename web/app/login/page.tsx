import { BookOpen, Boxes, ShoppingCart, Truck } from "lucide-react";
import { Brand } from "@/components/brand";
import { ThemePicker } from "@/components/theme";
import { LoginForm } from "./form";

export const metadata = { title: "Masuk" };

const modules = [
  { icon: ShoppingCart, name: "Penjualan", detail: "Penawaran, pesanan, faktur, dan pelunasan" },
  { icon: Truck, name: "Pembelian", detail: "Permintaan, pesanan, penerimaan, dan tagihan" },
  { icon: Boxes, name: "Persediaan", detail: "Stok per gudang, batch, nomor seri, dan opname" },
  { icon: BookOpen, name: "Akuntansi", detail: "Jurnal, buku besar, neraca, dan laba rugi" },
];

export default function LoginPage() {
  return (
    <main className="login" id="konten" tabIndex={-1}>
      <aside className="login-aside">
        <div className="login-brand"><Brand /> Sirkula ERP</div>
        <div className="login-pitch">
          <h2>Jual, beli, stok, dan buku dalam satu tempat.</h2>
          <ul>
            {modules.map(({ icon: Icon, name, detail }) => (
              <li key={name}>
                <Icon aria-hidden="true" />
                <div><strong>{name}</strong><span>{detail}</span></div>
              </li>
            ))}
          </ul>
        </div>
        <div className="login-footer">Untuk distributor, dijalankan di server sendiri.</div>
      </aside>
      <div className="login-panel">
        <div className="login-top">
          <div className="login-brand login-brand-small"><Brand /> Sirkula ERP</div>
          <ThemePicker />
        </div>
        <section className="login-box" aria-labelledby="login-title">
          <h1 id="login-title">Masuk</h1>
          <p>Gunakan akun yang diberikan oleh admin.</p>
          <LoginForm />
        </section>
      </div>
    </main>
  );
}
