import { toNextJsHandler } from "better-auth/next-js"
import { auth } from "@/domain/auth/better-auth"

export const { GET, POST } = toNextJsHandler(auth)
