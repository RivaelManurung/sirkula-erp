"use client";

import Link from "next/link";
import { showDate } from "@/lib/business-date";
import { useEffect, useState } from "react";
import { Layers, RefreshCw, Scale, Search } from "lucide-react";
import { PageHeader } from "@/components/page-header";
import { str, type Row } from "@/components/resource-list";
import { Select } from "@/components/select";
import { useSession } from "@/components/session";
import { EmptyState, Status } from "@/components/table";
import { has } from "@/lib/api";
import { choices, pairs, statusColumn } from "@/lib/screen-fields";
import { useAll } from "@/lib/use-all";
import { childrenOf, get, mfg, money, pathWith, picks, qty, RowsTable, status } from "./shared";

export function WipScreen() {
  const user = useSession();
  const canCost = has(user, "costing:view");
  const [branchId, setBranchId] = useState("");
  const [revision, setRevision] = useState(0);
  const [result, setResult] = useState<{ branchId: string; revision: number; data?: Row; error?: string }>();

  useEffect(() => {
    let current = true;
    get(pathWith(mfg + "/wip-summary", { branchId })).then((data) => {
      if (current) setResult({ branchId, revision, data });
    }).catch((error: Error) => { if (current) setResult({ branchId, revision, error: error.message }); });
    return () => { current = false; };
  }, [branchId, revision]);

  const current = result?.branchId === branchId && result.revision === revision ? result : undefined;
  const columns = [...pairs({ docNo: "Perintah kerja", itemSku: "SKU" }), status,
    ...(canCost ? [money("actualTotalCost", "Biaya aktual"), money("finishedGoodsCost", "Nilai hasil"), money("wipBalance", "Saldo WIP")] : [])];
  const totals = [money("totalWipWorkOrders", "WIP perintah kerja"), money("wipAccountBalance", "Saldo akun WIP")];
  return <>
    <PageHeader title="Biaya Produksi & WIP"><button type="button" className="button icon-button" aria-label="Segarkan"
      onClick={() => setRevision((value) => value + 1)}><RefreshCw /></button></PageHeader>
    <div className="filters">
      <Select aria-label="Cabang" value={branchId} onChange={(event) => setBranchId(event.target.value)}>
        <option value="">Semua cabang</option>
        {picks(user.branches).map(({ value, label }) => <option key={value} value={value}>{label}</option>)}
      </Select>
    </div>
    {!current ? <EmptyState icon={Scale} title="Memuat saldo WIP…" />
      : current.error ? <p className="notice" role="alert">{current.error}</p>
      : current.data && <>
        {canCost && <dl className="detail-grid">
          {totals.map((total) => <div key={total.key}><dt>{total.label}</dt><dd>{total.render?.(current.data!)}</dd></div>)}
          {typeof current.data.balanced === "boolean" && <div><dt>Rekonsiliasi</dt><dd>
            <Status tone={current.data.balanced ? "good" : "warn"}>{current.data.balanced ? "Saldo cocok" : "Saldo berbeda"}</Status>
          </dd></div>}
        </dl>}
        <RowsTable title="Perintah kerja terbuka" columns={columns}
          rows={childrenOf(current.data, "openWorkOrders").map((row) => ({ ...row, id: str(row, "workOrderId") }))} />
      </>}
  </>;
}

const directions = { both: "Dua arah", backward: "Ke batch bahan", forward: "Ke batch hasil" };
const traceColumns = pairs({ batchNo: "Batch", itemSku: "SKU", workOrderNo: "Perintah kerja" });
const traceInputColumns = [...traceColumns, qty("allocatedQty", "Kuantitas bahan teralokasi")];
const traceOutputColumns = [
  ...traceColumns,
  qty("qty", "Kuantitas hasil"),
  qty("allocatedQty", "Kuantitas bahan teralokasi"),
];
const subcontractMovement = statusColumn("movementType", "Pergerakan", {
  send: "Kirim bahan", receive: "Terima hasil", return: "Kembalikan bahan", cancel_receive: "Batalkan penerimaan",
});
const quality = statusColumn("qualityStatus", "Status mutu", { tersedia: "Tersedia", ditahan: "Ditahan", ditolak: "Ditolak" },
  ["tersedia"], ["ditolak"], ["ditahan"]);

export function ProductionBatchTraceScreen() {
  const user = useSession();
  const canViewOrder = has(user, "production:view");
  const items = useAll(has(user, "items:view") ? "/items" : null);
  const [result, setResult] = useState<Row>();
  const [error, setError] = useState("");
  const [busy, setBusy] = useState(false);
  const [direction, setDirection] = useState("both");
  const batch = result?.batch as Row | undefined;
  const subcontractRows = result ? childrenOf(result, "subcontractMovements") : [];

  return <>
    <PageHeader title="Telusur Batch Produksi" />
    <form className="filters" onSubmit={async (event) => {
      event.preventDefault();
      if (busy) return;
      const form = new FormData(event.currentTarget);
      const batchNo = String(form.get("batchNo") ?? "").trim();
      if (!batchNo) { setError("Masukkan nomor batch."); return; }
      setBusy(true);
      setError("");
      setResult(undefined);
      try {
        setDirection(String(form.get("direction") ?? "both"));
        setResult(await get(pathWith(mfg + "/traceability", {
          batchNo, itemId: String(form.get("itemId") ?? ""),
        })));
      } catch (error) {
        setError((error as Error).message);
      } finally {
        setBusy(false);
      }
    }}>
      <label className="filter-field"><input name="batchNo" aria-label="Nomor batch" placeholder="Nomor batch" required /></label>
      {!!items?.length && <Select name="itemId" aria-label="Barang">
        <option value="">Semua barang</option>
        {picks(items).map(({ value, label }) => <option key={value} value={value}>{label}</option>)}
      </Select>}
      <Select name="direction" defaultValue="both" aria-label="Arah penelusuran">
        {choices(directions).map(({ value, label }) => <option key={value} value={value}>{label}</option>)}
      </Select>
      <button type="submit" className="button primary" disabled={busy}><Search /> {busy ? "Menelusuri…" : "Telusuri"}</button>
    </form>
    {error && <p className="notice" role="alert">{error}</p>}
    {!result && !error && !busy && <EmptyState icon={Layers} title="Telusuri bahan dan hasil produksi"
      description="Masukkan nomor batch untuk melihat batch terkait dan perintah kerjanya." />}
    {result && batch && <>
      <dl className="detail-grid">
        <div><dt>Batch</dt><dd>{str(batch, "batchNo")}</dd></div>
        <div><dt>SKU</dt><dd>{str(batch, "itemSku") || "—"}</dd></div>
        <div><dt>Status mutu</dt><dd>{quality.render?.(batch)}</dd></div>
      </dl>
      {direction !== "forward" && <section className="document-section"><h2>Batch bahan</h2>
        <RowsTable title="Batch bahan" rows={childrenOf(result, "inputs")} columns={traceInputColumns} /></section>}
      {direction !== "backward" && <section className="document-section"><h2>Batch hasil</h2>
        <RowsTable title="Batch hasil" rows={childrenOf(result, "outputs")} columns={traceOutputColumns} /></section>}
      {subcontractRows.length > 0 && <section className="document-section"><h2>Order subkontrak</h2>
        <RowsTable title="Pergerakan subkontrak terkait" rows={subcontractRows}
          columns={[
            ...(canViewOrder ? [{ key: "subcontractOrderId", label: "Order", render: (row: Row) => {
              const orderId = str(row, "subcontractOrderId");
              return orderId ? <Link href={`/production/subcontract-orders?document=${encodeURIComponent(orderId)}`}>Buka order</Link> : "—";
            } }] : []),
            subcontractMovement, ...pairs({ batchNo: "Batch", reason: "Alasan" }),
            { key: "postingDate", label: "Tanggal", render: (row) => showDate(str(row, "postingDate")) },
            qty("qty", "Kuantitas"),
          ]} />
      </section>}
    </>}
  </>;
}
