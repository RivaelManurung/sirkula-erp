import { Shell } from "@/components/shell";

import { SessionGate } from "@/components/session";

export default function WorkspaceLayout({ children }: { children: React.ReactNode }) {
  return <SessionGate><Shell>{children}</Shell></SessionGate>;
}
