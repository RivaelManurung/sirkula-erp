const requestHeaders = ["accept", "authorization", "content-type", "cookie", "idempotency-key", "origin", "referer", "user-agent"];
const responseHeaders = [
  "content-disposition", "content-type", "location", "retry-after", "vary", "x-export-count", "x-request-id",
];

async function proxy(request: Request): Promise<Response> {
  let upstream: Response;
  try {
    const source = new URL(request.url);
    const target = new URL(process.env.API_INTERNAL_URL || "http://127.0.0.1:4600");
    target.pathname = source.pathname;
    target.search = source.search;
    const headers = new Headers();
    for (const name of requestHeaders) {
      const value = request.headers.get(name);
      if (value !== null) headers.set(name, value);
    }
    upstream = await fetch(target, {
      method: request.method,
      body: request.body ? await request.arrayBuffer() : undefined,
      headers,
      cache: "no-store",
      redirect: "manual",
      signal: request.signal,
    });
  } catch {
    return Response.json(
      { error: { code: "INTERNAL_ERROR", message: "API tidak dapat dijangkau. Coba lagi setelah layanan aktif." } },
      { status: 502, headers: { "Cache-Control": "no-store" } },
    );
  }

  const headers = new Headers({ "Cache-Control": "no-store" });
  for (const name of responseHeaders) {
    const value = upstream.headers.get(name);
    if (value !== null) headers.set(name, value);
  }
  for (const cookie of upstream.headers.getSetCookie()) headers.append("Set-Cookie", cookie);
  return new Response(upstream.body, { status: upstream.status, headers });
}

export { proxy as DELETE, proxy as GET, proxy as HEAD, proxy as PATCH, proxy as POST, proxy as PUT };
