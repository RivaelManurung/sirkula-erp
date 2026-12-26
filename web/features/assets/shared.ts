export type Account = { id: string; code: string; name: string; rootType: string; accountType: string; isGroup: boolean; active: boolean };

export function accountOptions(accounts: Account[], keep: (account: Account) => boolean) {
  return accounts.filter((a) => a.active && !a.isGroup && keep(a)).map((a) => ({ value: a.id, label: `${a.code} · ${a.name}` }));
}
