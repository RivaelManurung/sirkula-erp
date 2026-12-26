import { redirect } from "next/navigation"
import { getCurrentActor } from "@/domain/auth/authorize"
import { LoginForm } from "./login-form"

export const dynamic = "force-dynamic"

export default async function LoginPage() {
  const actor = await getCurrentActor()
  if (actor) redirect("/")
  return <LoginForm />
}
