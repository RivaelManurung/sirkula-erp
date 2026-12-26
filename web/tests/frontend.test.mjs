import assert from "node:assert/strict";
import { test } from "node:test";
import { GET, POST } from "../app/api/[...path]/route.ts";
import { formatDecimal, parseIdrAmount } from "../lib/decimal.ts";

test("format angka IDR menjaga presisi dan jumlah angka desimal", () => {
  assert.equal(formatDecimal("150000.00"), "150.000,00");
  assert.equal(formatDecimal("-9007199254740993.5000"), "-9.007.199.254.740.993,5000");
  assert.equal(formatDecimal("0.01"), "0,01");
  assert.equal(formatDecimal("1234567"), "1.234.567");
});

test("parseIdrAmount menerima format Indonesia secara ketat dan menolak bentuk ambigu", () => {
  assert.equal(parseIdrAmount("150.000,50"), "150000.50");
  assert.equal(parseIdrAmount("150.000"), "150000.00");
  assert.equal(parseIdrAmount("1.500"), "1500.00");
  assert.equal(parseIdrAmount("150000,5"), "150000.50");
  assert.equal(parseIdrAmount("150000"), "150000.00");
  assert.equal(parseIdrAmount("0"), "0.00");
  assert.equal(parseIdrAmount("0,5"), "0.50");
  assert.equal(parseIdrAmount("0,01"), "0.01");
  assert.equal(parseIdrAmount(" 1.234.567,89 "), "1234567.89");
  assert.equal(parseIdrAmount("999.999.999.999.999.999,99"), "999999999999999999.99");
  assert.equal(formatDecimal(parseIdrAmount("150.000,00")), "150.000,00");

  // Bentuk ambigu, desimal titik, eksponen, negatif, >2 desimal, atau overflow numeric(20,2)
  assert.equal(parseIdrAmount(""), null);
  assert.equal(parseIdrAmount("   "), null);
  assert.equal(parseIdrAmount("150.00"), null);
  assert.equal(parseIdrAmount("10.5"), null);
  assert.equal(parseIdrAmount("0.00"), null);
  assert.equal(parseIdrAmount("150000.50"), null);
  assert.equal(parseIdrAmount("1.5000"), null);
  assert.equal(parseIdrAmount("150.000,123"), null);
  assert.equal(parseIdrAmount("1e5"), null);
  assert.equal(parseIdrAmount("-100"), null);
  assert.equal(parseIdrAmount("01"), null);
  assert.equal(parseIdrAmount("00,50"), null);
  assert.equal(parseIdrAmount("150,") , null);
  assert.equal(parseIdrAmount(",50"), null);
  assert.equal(parseIdrAmount("150..000"), null);
  assert.equal(parseIdrAmount("1.23,45"), null);
  assert.equal(parseIdrAmount("1000000000000000000"), null);
});

test("proxy membaca alamat upstream saat runtime dan meneruskan sesi & idempotensi", async (t) => {
  const original = process.env.API_INTERNAL_URL;
  process.env.API_INTERNAL_URL = "http://api:4600";
  t.after(() => {
    if (original === undefined) delete process.env.API_INTERNAL_URL;
    else process.env.API_INTERNAL_URL = original;
  });

  const cookie = "sirkula_session=test; Path=/; HttpOnly; SameSite=Lax";
  const body = '{"version":2,"totalAmount":"150000.00"}';
  const backend = t.mock.method(globalThis, "fetch", async (url, options) => {
    assert.equal(String(url), "http://api:4600/api/documents/one/post?branchId=jkt");
    assert.equal(options.method, "POST");
    assert.equal(options.headers.get("cookie"), "sirkula_session=previous");
    assert.equal(options.headers.get("idempotency-key"), "retry-key");
    assert.equal(options.headers.get("origin"), "http://127.0.0.1:4500");
    assert.equal(options.headers.get("x-forwarded-for"), null);
    assert.equal(new TextDecoder().decode(options.body), body);
    return new Response('{"data":{"status":"posted"}}', {
      headers: { "Content-Type": "application/json", "Set-Cookie": cookie, "X-Request-Id": "test-id" },
    });
  });
  const response = await POST(new Request("http://web:4500/api/documents/one/post?branchId=jkt", {
    method: "POST",
    body,
    headers: {
      "Content-Type": "application/json",
      "Cookie": "sirkula_session=previous",
      "Idempotency-Key": "retry-key",
      "Origin": "http://127.0.0.1:4500",
    },
  }));
  assert.equal(backend.mock.callCount(), 1);
  assert.equal(response.status, 200);
  assert.deepEqual(response.headers.getSetCookie(), [cookie]);
  assert.equal(response.headers.get("x-request-id"), "test-id");
  assert.equal((await response.json()).data.status, "posted");
});

test("proxy menjaga status akses dan header ekspor serta memberi galat bila upstream mati", async (t) => {
  const backend = t.mock.method(globalThis, "fetch", async () => new Response("Kode,Nama\nJKT,Jakarta\n", {
    headers: { "Content-Type": "text/csv", "Content-Disposition": 'attachment; filename="cabang.csv"', "X-Export-Count": "1" },
  }));
  const request = new Request("http://web:4500/api/branches/jkt/export");
  const csv = await GET(request);
  assert.equal(csv.headers.get("content-disposition"), 'attachment; filename="cabang.csv"');
  assert.equal(csv.headers.get("x-export-count"), "1");
  assert.match(await csv.text(), /^Kode,Nama/);

  backend.mock.mockImplementation(async () => Response.json({ error: { code: "FORBIDDEN" } }, { status: 403 }));
  const denied = await GET(request);
  assert.equal(denied.status, 403);
  assert.equal((await denied.json()).error.code, "FORBIDDEN");

  backend.mock.mockImplementation(async () => { throw new Error("upstream down"); });
  const unavailable = await GET(request);
  assert.equal(unavailable.status, 502);
  assert.equal((await unavailable.json()).error.code, "INTERNAL_ERROR");
});
