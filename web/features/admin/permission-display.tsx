import type { Named } from "@/lib/api";
import { formatDecimal } from "@/lib/decimal";
import type { PermissionDisplay } from "@/lib/rbac";

export function PermissionText({ permission, branches }: { permission: PermissionDisplay; branches?: Named[] }) {
  const { key, label, summary, constraints, sensitive } = permission;
  const readableLabel = label && label !== key ? label : "Izin tidak tersedia";
  const readableSummary = summary && !summary.startsWith(key) ? summary : "";
  const branchIds = constraints?.branchIds ?? [];
  const branchNames = branchIds.flatMap((id) => {
    const branch = branches?.find((item) => item.id === id);
    return branch ? [branch.name] : [];
  });
  const amount = constraints?.maxAmount;
  const text = readableSummary || [
    readableLabel,
    amount ? `sampai Rp ${formatDecimal(amount)}` : "",
    branchIds.length ? branchNames.length === branchIds.length ? `di ${branchNames.join(", ")}` : "dengan batasan cabang" : "",
    constraints?.ownOnly ? "untuk data sendiri" : "",
    constraints?.hideCost ? "dengan harga pokok dan margin disembunyikan" : "",
  ].filter(Boolean).join(" ");
  return <span>{text}{sensitive && <> <span className="badge warn">Sensitif</span></>}</span>;
}

export function RiskWarnings({ pairs, empty = true }: { pairs: unknown; empty?: boolean }) {
  const list = Array.isArray(pairs) ? pairs as { id: string; label: string }[] : [];
  return list.length ? <div className="role-risk" role="status">
    <strong>Pasangan hak berisiko</strong>
    <ul className="plain-list">{list.map((pair) => <li key={pair.id}>{pair.label}</li>)}</ul>
  </div> : empty ? <span className="muted">Tidak ada pasangan hak berisiko.</span> : null;
}
