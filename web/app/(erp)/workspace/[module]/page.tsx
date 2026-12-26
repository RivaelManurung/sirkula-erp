"use client";

import { notFound, useParams } from "next/navigation";
import { WorkspaceHome } from "@/components/workspace-home";
import { workspaces } from "@/lib/workspaces";

export default function ModuleHome() {
  const { module } = useParams<{ module: string }>();
  const workspace = workspaces.find((item) => item.slug === module);
  if (!workspace) notFound();
  return <WorkspaceHome key={workspace.slug} workspace={workspace} />;
}
