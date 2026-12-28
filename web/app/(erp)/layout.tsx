import { DisplayPreferencesProvider } from "@/components/display-preferences";
import { Shell } from "@/components/shell";

import { SessionGate } from "@/components/session";

export default function WorkspaceLayout({ children }: { children: React.ReactNode }) {
  return <SessionGate><DisplayPreferencesProvider><Shell>{children}</Shell></DisplayPreferencesProvider></SessionGate>;
}
