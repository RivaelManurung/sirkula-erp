export type ToastTone = "success" | "warn";

const visible = new Map<string, () => void>();
let region: HTMLElement | null = null;

/** Pesan singkat di kanan bawah. Sukses hilang sendiri; peringatan menunggu ditutup. */
export function toast(message: string, tone: ToastTone = "success") {
  if (!message) return;
  visible.get(message)?.();
  if (!region?.isConnected) {
    visible.clear();
    region = document.createElement("div");
    region.className = "toasts";
    region.setAttribute("popover", "manual");
  }
  // Isi di luar modal tidak bisa diklik (inert), jadi toast ikut masuk ke modal yang terbuka.
  const modals = document.querySelectorAll("dialog:modal");
  const parent = modals.length ? modals[modals.length - 1] : document.body;
  if (region.parentElement !== parent) parent.append(region);
  const item = document.createElement("div");
  item.className = `toast ${tone}`;
  item.setAttribute("role", tone === "warn" ? "alert" : "status");
  const text = document.createElement("p");
  text.textContent = message;
  const close = document.createElement("button");
  close.type = "button";
  close.className = "toast-close";
  close.setAttribute("aria-label", "Tutup pesan");
  close.textContent = "×";
  item.append(text, close);

  const host = region;
  let timer = 0;
  const remove = () => {
    window.clearTimeout(timer);
    visible.delete(message);
    item.remove();
    if (!host.childElementCount && host.matches(":popover-open")) host.hidePopover();
  };
  const wait = () => { if (tone === "success") timer = window.setTimeout(remove, 4000); };
  close.addEventListener("click", remove);
  // Berhenti menghitung selagi dibaca dengan penunjuk di atasnya.
  item.addEventListener("mouseenter", () => window.clearTimeout(timer));
  item.addEventListener("mouseleave", wait);
  host.append(item);
  // Dibuka ulang supaya berada di atas modal yang sedang terbuka.
  if (host.matches(":popover-open")) host.hidePopover();
  host.showPopover();
  visible.set(message, remove);
  wait();
}
