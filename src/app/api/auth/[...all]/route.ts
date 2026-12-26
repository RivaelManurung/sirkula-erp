import { toNextJsHandler } from "better-auth/next-js"
import { auth } from "@/domain/auth/better-auth"
import { POST as guardedLoginPost } from "../login/route"

const handler = toNextJsHandler(auth)

export const GET = handler.GET

export async function POST(req: Request) {
  const pathname = new URL(req.url).pathname
  // Route direct email sign-in through the guarded login handler (lockout, active check, audit)
  if (pathname.endsWith("/sign-in/email")) {
    return guardedLoginPost(req)
  }
  return handler.POST(req)
}
