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
import {
  BalanceSheetScreen,
  BankReconciliationScreen,
  CashFlowScreen,
  ClosingScreen,
  ExpenseClaimsScreen,
  IncomeStatementScreen,
  PaymentBatchesScreen,
  PettyCashFundsScreen,
} from "@/features/finance-f4";
import {
  EFakturScreen,
  PPNSummaryScreen,
  StampDutyScreen,
  TaxCalendarScreen,
  UnificationTaxScreen,
} from "@/features/tax-f4";
import {
  AssignmentsScreen,
  MinStockScreen,
  RelatedEntriesScreen,
  StagingStatusScreen,
} from "@/features/ops-f4";
import {
  LandedCostsScreen,
  RestockSuggestionsScreen,
  RfqsScreen,
  VendorPriceListsScreen,
} from "@/features/purchasing-f5";
import {
  BundlesScreen,
  ItemSubstitutesScreen,
  ItemVariantsScreen,
  PartnerItemCodesScreen,
  PromosScreen,
  RepacksScreen,
} from "@/features/catalog-f5";
import {
  AtpScreen,
  BarcodeLabelsScreen,
  MobileWarehouseScreen,
  PickListsScreen,
  ShipmentsScreen,
} from "@/features/fulfillment-f5";
import { PosSessionsScreen, PosTerminalScreen } from "@/features/pos";
import { CollectionsScreen, EmailSettingsScreen } from "@/features/collections-email";
import { PageHeader } from "./page-header";
import { useSession } from "./session";
import { EmptyState } from "./table";
import { ExitsScreen, LoansScreen, PayrollRunsScreen, PayrollSetupScreen, PayslipsScreen } from "@/features/payroll-f7";
import { AttendanceScreen, ContractsScreen, EmployeesScreen, HrSettingsScreen, LeaveScreen, OvertimeScreen } from "@/features/hr-f7";
import { ActivitiesScreen, Customer360Screen, ForecastScreen, LeadsScreen, PipelineScreen, SalesTargetsScreen } from "@/features/crm-f7";
import { ApiTokensScreen, CustomFieldsScreen, WebhooksScreen } from "@/features/platform-f6";
import { AssetCategoriesScreen, FixedAssetsScreen } from "@/features/assets-f6";
import { BadDebtWriteoffsScreen, BudgetsScreen, CashProjectionScreen, CurrenciesScreen, DeferredSchedulesScreen, PostDatedChequesScreen, RecurringJournalsScreen } from "@/features/finance-f6";
import { DropShipsScreen, MarketplaceSettlementsScreen, Pph22MarketplaceScreen, UmkmTaxScreen, WarehouseBinsScreen } from "@/features/ops-f6";
import { ApprovalDelegationsScreen, BulkApprovalsScreen, DocumentArchiveScreen, OverdueApprovalsScreen, PivotScreen, PrintTemplatesScreen } from "@/features/workflow-f6";

import { BomsScreen, RoutingsScreen, WorkCentersScreen } from "@/features/production/masters";
import { JobCardsScreen, WorkOrdersScreen } from "@/features/production/orders";
import { ForecastsScreen, MrpScreen } from "@/features/production/planning";
import { QualityScreen } from "@/features/production/quality";
import { ProductionBatchTraceScreen, WipScreen } from "@/features/production/reports";
import { SubcontractScreen } from "@/features/production/subcontract";

const content = {
  "/production/work-centers": WorkCentersScreen,
  "/production/routings": RoutingsScreen,
  "/production/boms": BomsScreen,
  "/production/work-orders": WorkOrdersScreen,
  "/production/job-cards": JobCardsScreen,
  "/production/wip": WipScreen,
  "/production/batch-trace": ProductionBatchTraceScreen,
  "/production/quality-inspections": QualityScreen,
  "/production/subcontract-orders": SubcontractScreen,
  "/production/demand-forecasts": ForecastsScreen,
  "/production/mrp": MrpScreen,
  "/dokumen": DocumentsScreen,
  "/assignments": () => <AssignmentsScreen path="/assignments" />,
  "/related-entries": () => <RelatedEntriesScreen path="/related-entries" />,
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
  "/sales/promos": () => <PromosScreen path="/sales/promos" />,
  "/sales/collections": () => <CollectionsScreen path="/sales/collections" />,
  "/pos/sessions": () => <PosSessionsScreen path="/pos/sessions" />,
  "/pos/terminal": () => <PosTerminalScreen path="/pos/terminal" />,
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
  "/inventory/min-stock": () => <MinStockScreen path="/inventory/min-stock" />,
  "/inventory/restock": () => <RestockSuggestionsScreen path="/inventory/restock" />,
  "/inventory/variants": () => <ItemVariantsScreen path="/inventory/variants" />,
  "/inventory/bundles": () => <BundlesScreen path="/inventory/bundles" />,
  "/inventory/substitutes": () => <ItemSubstitutesScreen path="/inventory/substitutes" />,
  "/inventory/partner-codes": () => <PartnerItemCodesScreen path="/inventory/partner-codes" />,
  "/inventory/repacks": () => <RepacksScreen path="/inventory/repacks" />,
  "/inventory/atp": () => <AtpScreen path="/inventory/atp" />,
  "/inventory/pick-lists": () => <PickListsScreen path="/inventory/pick-lists" />,
  "/inventory/shipments": () => <ShipmentsScreen path="/inventory/shipments" />,
  "/inventory/mobile": () => <MobileWarehouseScreen path="/inventory/mobile" />,
  "/inventory/labels": () => <BarcodeLabelsScreen path="/inventory/labels" />,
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
  "/purchasing/rfqs": () => <RfqsScreen path="/purchasing/rfqs" />,
  "/purchasing/vendor-price-lists": () => <VendorPriceListsScreen path="/purchasing/vendor-price-lists" />,
  "/purchasing/landed-costs": () => <LandedCostsScreen path="/purchasing/landed-costs" />,
  "/keuangan/rekening": () => <BankAccountsScreen path="/keuangan/rekening" />,
  "/keuangan/transfer-kas": () => <PurchaseListScreen path="/keuangan/transfer-kas" />,
  "/keuangan/transaksi-kas": () => <PurchaseListScreen path="/keuangan/transaksi-kas" />,
  "/keuangan/jenis-pph": () => <WithholdingTypesScreen path="/keuangan/jenis-pph" />,
  "/finance/petty-cash": () => <PettyCashFundsScreen path="/finance/petty-cash" />,
  "/finance/expense-claims": () => <ExpenseClaimsScreen path="/finance/expense-claims" />,
  "/finance/bank-reconciliation": () => <BankReconciliationScreen path="/finance/bank-reconciliation" />,
  "/finance/payment-batches": () => <PaymentBatchesScreen path="/finance/payment-batches" />,
  "/finance/balance-sheet": () => <BalanceSheetScreen path="/finance/balance-sheet" />,
  "/finance/income-statement": () => <IncomeStatementScreen path="/finance/income-statement" />,
  "/finance/cash-flow": () => <CashFlowScreen path="/finance/cash-flow" />,
  "/finance/closing": () => <ClosingScreen path="/finance/closing" />,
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
  "/tax/efaktur": () => <EFakturScreen path="/tax/efaktur" />,
  "/tax/ppn-summary": () => <PPNSummaryScreen path="/tax/ppn-summary" />,
  "/tax/unification": () => <UnificationTaxScreen path="/tax/unification" />,
  "/tax/calendar": () => <TaxCalendarScreen path="/tax/calendar" />,
  "/tax/stamp-duty": () => <StampDutyScreen path="/tax/stamp-duty" />,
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
  "/accounting/fixed-assets": () => <FixedAssetsScreen path="/accounting/fixed-assets" />,
  "/accounting/asset-categories": () => <AssetCategoriesScreen path="/accounting/asset-categories" />,
  "/sales/drop-ships": () => <DropShipsScreen path="/sales/drop-ships" />,
  "/sales/marketplace-settlements": () => <MarketplaceSettlementsScreen path="/sales/marketplace-settlements" />,
  "/tax/umkm": () => <UmkmTaxScreen path="/tax/umkm" />,
  "/tax/pph22-marketplace": () => <Pph22MarketplaceScreen path="/tax/pph22-marketplace" />,
  "/inventory/bins": () => <WarehouseBinsScreen path="/inventory/bins" />,
  "/purchasing/approval-delegations": () => <ApprovalDelegationsScreen path="/purchasing/approval-delegations" />,
  "/purchasing/bulk-approvals": () => <BulkApprovalsScreen path="/purchasing/bulk-approvals" />,
  "/purchasing/overdue-approvals": () => <OverdueApprovalsScreen path="/purchasing/overdue-approvals" />,
  "/settings/print-templates": () => <PrintTemplatesScreen path="/settings/print-templates" />,
  "/settings/document-archive": () => <DocumentArchiveScreen path="/settings/document-archive" />,
  "/finance/pivot": () => <PivotScreen path="/finance/pivot" />,
  "/finance/recurring-journals": () => <RecurringJournalsScreen path="/finance/recurring-journals" />,
  "/finance/deferred-schedules": () => <DeferredSchedulesScreen path="/finance/deferred-schedules" />,
  "/finance/budgets": () => <BudgetsScreen path="/finance/budgets" />,
  "/finance/bad-debt-writeoffs": () => <BadDebtWriteoffsScreen path="/finance/bad-debt-writeoffs" />,
  "/finance/post-dated-cheques": () => <PostDatedChequesScreen path="/finance/post-dated-cheques" />,
  "/finance/cash-projection": () => <CashProjectionScreen path="/finance/cash-projection" />,
  "/finance/currencies": () => <CurrenciesScreen path="/finance/currencies" />,
  "/settings/custom-fields": () => <CustomFieldsScreen path="/settings/custom-fields" />,
  "/settings/api-tokens": () => <ApiTokensScreen path="/settings/api-tokens" />,
  "/settings/webhooks": () => <WebhooksScreen path="/settings/webhooks" />,
  "/crm/pipeline": () => <PipelineScreen path="/crm/pipeline" />,
  "/crm/leads": () => <LeadsScreen path="/crm/leads" />,
  "/crm/activities": () => <ActivitiesScreen path="/crm/activities" />,
  "/crm/customers": () => <Customer360Screen path="/crm/customers" />,
  "/crm/targets": () => <SalesTargetsScreen path="/crm/targets" />,
  "/crm/forecast": () => <ForecastScreen path="/crm/forecast" />,
  "/hr/employees": () => <EmployeesScreen path="/hr/employees" />,
  "/hr/contracts": () => <ContractsScreen path="/hr/contracts" />,
  "/hr/attendance": () => <AttendanceScreen path="/hr/attendance" />,
  "/hr/leave": () => <LeaveScreen path="/hr/leave" />,
  "/hr/overtime": () => <OvertimeScreen path="/hr/overtime" />,
  "/hr/settings": () => <HrSettingsScreen path="/hr/settings" />,
  "/hr/payroll": () => <PayrollRunsScreen path="/hr/payroll" />,
  "/hr/payroll-setup": () => <PayrollSetupScreen path="/hr/payroll-setup" />,
  "/hr/loans": () => <LoansScreen path="/hr/loans" />,
  "/hr/exits": () => <ExitsScreen path="/hr/exits" />,
  "/hr/payslips": () => <PayslipsScreen />,
  "/settings/staging": () => <StagingStatusScreen path="/settings/staging" />,
  "/settings/email": () => <EmailSettingsScreen path="/settings/email" />,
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
