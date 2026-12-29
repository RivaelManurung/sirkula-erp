/** Konfirmasi dengan dialog aplikasi, pengganti window.confirm bawaan browser. */
export function confirmDialog(message: string, confirmLabel = "Ya, lanjutkan"): Promise<boolean> {
  return new Promise((resolve) => {
    const dialog = document.createElement("dialog");
    dialog.className = "confirm-dialog";
    dialog.setAttribute("role", "alertdialog");
    dialog.setAttribute("aria-label", message);
    const text = document.createElement("p");
    text.textContent = message;
    const actions = document.createElement("div");
    const done = (answer: boolean) => {
      dialog.close();
      dialog.remove();
      resolve(answer);
    };
    const button = (label: string, className: string, answer: boolean) => {
      const element = document.createElement("button");
      element.type = "button";
      element.className = className;
      element.textContent = label;
      element.addEventListener("click", () => done(answer));
      actions.append(element);
      return element;
    };
    const cancel = button("Batal", "button outline", false);
    button(confirmLabel, "button primary", true);
    dialog.addEventListener("cancel", (event) => { event.preventDefault(); done(false); });
    dialog.append(text, actions);
    document.body.append(dialog);
    dialog.showModal();
    cancel.focus();
  });
}

let passing: Element | null = null;

/** Tahan klik tautan, tanyakan dulu, lalu klik ulang bila disetujui. */
export function guardLink(event: { preventDefault(): void; stopPropagation(): void }, link: HTMLAnchorElement, message: string) {
  if (passing === link) return false;
  event.preventDefault();
  event.stopPropagation();
  void confirmDialog(message).then((ok) => {
    if (!ok || !link.isConnected) return;
    passing = link;
    link.click();
    passing = null;
  });
  return true;
}
