export function PageHeader({ title, children }: { title: string; children?: React.ReactNode }) {
  return <header className="page-header"><h1>{title}</h1><div className="header-actions">{children}</div></header>;
}
