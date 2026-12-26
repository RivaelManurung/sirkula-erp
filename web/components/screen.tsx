"use client";

import Link from "next/link";
import { ShieldAlert } from "lucide-react";
import { has } from "@/lib/api";
import { screens } from "@/lib/navigation";
import { AuditScreen, BranchesScreen, CompanyScreen, NumberingScreen, UsersScreen } from "@/features/admin";
import { AppSettingsScreen, EffectiveAccessScreen, ImportsScreen, UserDefaultsScreen } from "@/features/admin/f1-admin";
import { DocumentsScreen } from "@/features/documents";
import { PeriodsScreen, SystemScreen } from "@/features/system";
import {
  AccountMappingsScreen,
  AccountsScreen,
  DimensionsScreen,
  FiscalYearsScreen,
  ItemCategoriesScreen,
  ItemsScreen,
  PartiesScreen,
  PartyGroupsScreen,
  PaymentTermsScreen,
  TaxCodesScreen,
  TerritoriesScreen,
  UomsScreen,
  WarehousesScreen,
} from "@/features/masters";
import {
  BatchSerialScreen,
  StockAdjustmentsScreen,
  StockBalancesScreen,
  StockCardScreen,
  StockCountsScreen,
  StockOpeningsScreen,
  StockTransfersScreen,
  StockValuationReportScreen,
} from "@/features/inventory";
import {
  FinanceOpeningsScreen,
  GeneralLedgerReportScreen,
  JournalsScreen,
  JournalTemplatesScreen,
  OpenItemsScreen,
  TrialBalanceReportScreen,
} from "@/features/accounting";
import {
  APAgingScreen,
  ApprovalRulesScreen,
  ApprovalsScreen,
  BankAccountsScreen,
  PurchaseListScreen,
  PurchasingReportScreen,
  WithholdingTypesScreen,
} from "@/features/purchasing";
import {
  ARAgingScreen,
  BatchTraceScreen,
  CustomerStatementScreen,
  DeliveredNotInvoicedScreen,
  PriceListsScreen,
  SalesListScreen,
  SalesReportScreen,
  SalesSettingsScreen,
  StockReservationsScreen,
  TaxWithholdingSlipsScreen,
} from "@/features/sales";
import { PageHeader } from "./page-header";
import { useSession } from "./session";
import { EmptyState } from "./table";

const content = {
  "/dokumen": DocumentsScreen,
  "/sales/quotations": () => <SalesListScreen path="/sales/quotations" />,
  "/sales/orders": () => <SalesListScreen path="/sales/orders" />,
  "/sales/deliveries": () => <SalesListScreen path="/sales/deliveries" />,
  "/sales/invoices": () => <SalesListScreen path="/sales/invoices" />,
  "/sales/receipts": () => <SalesListScreen path="/sales/receipts" />,
  "/sales/returns": () => <SalesListScreen path="/sales/returns" />,
  "/sales/credit-notes": () => <SalesListScreen path="/sales/credit-notes" />,
  "/sales/offsets": () => <SalesListScreen path="/sales/offsets" />,
  "/sales/price-lists": () => <PriceListsScreen path="/sales/price-lists" />,
  "/sales/withholding-slips": () => <TaxWithholdingSlipsScreen path="/sales/withholding-slips" />,
  "/sales/reservations": () => <StockReservationsScreen path="/sales/reservations" />,
  "/sales/batch-trace": () => <BatchTraceScreen path="/sales/batch-trace" />,
  "/sales/disposals": () => <SalesListScreen path="/sales/disposals" />,
  "/sales/ar-aging": () => <ARAgingScreen path="/sales/ar-aging" />,
  "/sales/customer-statement": () => <CustomerStatementScreen path="/sales/customer-statement" />,
  "/sales/reports": () => <SalesReportScreen path="/sales/reports" />,
  "/sales/delivered-not-invoiced": () => <DeliveredNotInvoicedScreen path="/sales/delivered-not-invoiced" />,
  "/sales/settings": () => <SalesSettingsScreen path="/sales/settings" />,
  "/persediaan/barang": ItemsScreen,
  "/persediaan/stok": StockBalancesScreen,
  "/persediaan/batch-seri": BatchSerialScreen,
  "/persediaan/saldo-awal": StockOpeningsScreen,
  "/persediaan/penyesuaian": StockAdjustmentsScreen,
  "/persediaan/transfer": StockTransfersScreen,
  "/persediaan/opname": StockCountsScreen,
  "/persediaan/gudang": WarehousesScreen,
  "/persediaan/kartu-stok": StockCardScreen,
  "/persediaan/laporan-stok": StockValuationReportScreen,
  "/persediaan/satuan": UomsScreen,
  "/persediaan/kategori": ItemCategoriesScreen,
  "/pembelian/permintaan": () => <PurchaseListScreen path="/pembelian/permintaan" />,
  "/pembelian/pesanan": () => <PurchaseListScreen path="/pembelian/pesanan" />,
  "/pembelian/penerimaan": () => <PurchaseListScreen path="/pembelian/penerimaan" />,
  "/pembelian/tagihan": () => <PurchaseListScreen path="/pembelian/tagihan" />,
  "/pembelian/pembayaran": () => <PurchaseListScreen path="/pembelian/pembayaran" />,
  "/pembelian/retur": () => <PurchaseListScreen path="/pembelian/retur" />,
  "/pembelian/nota-koreksi": () => <PurchaseListScreen path="/pembelian/nota-koreksi" />,
  "/pembelian/permintaan-transfer": () => <PurchaseListScreen path="/pembelian/permintaan-transfer" />,
  "/pembelian/template-syarat": () => <PurchaseListScreen path="/pembelian/template-syarat" />,
  "/pembelian/persetujuan": () => <ApprovalsScreen path="/pembelian/persetujuan" />,
  "/pembelian/aturan-persetujuan": () => <ApprovalRulesScreen path="/pembelian/aturan-persetujuan" />,
  "/pembelian/aging-utang": () => <APAgingScreen path="/pembelian/aging-utang" />,
  "/pembelian/laporan": () => <PurchasingReportScreen path="/pembelian/laporan" />,
  "/keuangan/rekening": () => <BankAccountsScreen path="/keuangan/rekening" />,
  "/keuangan/transfer-kas": () => <PurchaseListScreen path="/keuangan/transfer-kas" />,
  "/keuangan/transaksi-kas": () => <PurchaseListScreen path="/keuangan/transaksi-kas" />,
  "/keuangan/jenis-pph": () => <WithholdingTypesScreen path="/keuangan/jenis-pph" />,
  "/kontak/daftar": PartiesScreen,
  "/kontak/termin": PaymentTermsScreen,
  "/kontak/grup": PartyGroupsScreen,
  "/kontak/wilayah": TerritoriesScreen,
  "/keuangan/jurnal": JournalsScreen,
  "/keuangan/template-jurnal": JournalTemplatesScreen,
  "/keuangan/saldo-awal": FinanceOpeningsScreen,
  "/keuangan/open-item": OpenItemsScreen,
  "/keuangan/akun": AccountsScreen,
  "/keuangan/periode": PeriodsScreen,
  "/keuangan/tahun-buku": FiscalYearsScreen,
  "/keuangan/buku-besar": GeneralLedgerReportScreen,
  "/keuangan/neraca-saldo": TrialBalanceReportScreen,
  "/keuangan/dimensi": DimensionsScreen,
  "/keuangan/pemetaan-akun": AccountMappingsScreen,
  "/pajak/kode": TaxCodesScreen,
  "/pengaturan/perusahaan": CompanyScreen,
  "/pengaturan/cabang": BranchesScreen,
  "/pengaturan/pengguna": UsersScreen,
  "/pengaturan/hak-efektif": EffectiveAccessScreen,
  "/pengaturan/default-saya": UserDefaultsScreen,
  "/pengaturan/penomoran": NumberingScreen,
  "/pengaturan/impor": ImportsScreen,
  "/pengaturan/sistem-aplikasi": AppSettingsScreen,
  "/pengaturan/audit": AuditScreen,
  "/pengaturan/sistem": SystemScreen,
};

export function WorkScreen({ path }: { path: keyof typeof content }) {
  const user = useSession();
  const screen = screens.find((item) => item.path === path);
  const Content = content[path];
  if (!screen || !Content) return null;
  if (screen.permissions && !has(user, screen.permissions)) return <>
    <PageHeader title={screen.title} />
    <EmptyState icon={ShieldAlert} title="Akses ditolak" description="Akun Anda tidak memiliki hak untuk membuka halaman ini."
      action={<Link href="/" className="button">Kembali ke beranda</Link>} />
  </>;
  return <Content />;
}
