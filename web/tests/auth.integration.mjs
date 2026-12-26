import assert from "node:assert/strict";
import { randomUUID } from "node:crypto";
import { test } from "node:test";

// Use an isolated F0 database seeded with the test administrator.
const base = process.env.F0_WEB_URL || "http://127.0.0.1:4500";
const email = process.env.F0_ADMIN_EMAIL;
const password = process.env.F0_ADMIN_PASSWORD;

async function request(path, { cookie, body, method = "GET", headers = {} } = {}, expected = 200) {
  const response = await fetch(base + path, {
    method,
    body: body === undefined ? undefined : JSON.stringify(body),
    headers: {
      ...(cookie ? { Cookie: cookie } : {}),
      ...(body === undefined ? {} : { "Content-Type": "application/json" }),
      ...headers,
    },
    redirect: "manual",
  });
  assert.equal(response.status, expected, `${method} ${path}: ${await response.clone().text()}`);
  return response;
}

async function login(email, password) {
  const response = await request("/api/auth/login", { method: "POST", body: { email, password } });
  const header = response.headers.getSetCookie().find((cookie) => cookie.startsWith("sirkula_session="));
  assert.ok(header);
  assert.match(header, /httponly/i);
  assert.match(header, /samesite=lax/i);
  return header.split(";")[0];
}

const auth = (cookie) => ({ cookie });
const write = (cookie, body, method = "POST", headers) => ({ cookie, method, body, headers });
const data = async (response) => (await response.json()).data;

async function adminSession() {
  assert.ok(email && password, "Isi F0_ADMIN_EMAIL dan F0_ADMIN_PASSWORD dari seed database uji.");
  return login(email, password);
}

test("ADM-02 menyimpan peran dan perubahan hak ke API Go", async () => {
  const admin = await adminSession();
  const suffix = randomUUID().slice(0, 8);
  const role = await data(await request("/api/roles", write(admin, {
    code: `uji_${suffix}`, name: "Peran uji F0", reason: "Uji integrasi", permissions: [{ resource: "branches", action: "view" }],
  }), 201));
  const changed = await data(await request(`/api/roles/${role.id}`, write(admin, {
    name: "Peran uji diperbarui", reason: "Uji perubahan izin",
    permissions: [{ resource: "branches", action: "view" }, { resource: "branches", action: "export" }],
  }, "PUT")));
  assert.equal(changed.name, "Peran uji diperbarui");
});

test("F0 melalui Next dan API Go dengan PostgreSQL terisolasi", async () => {
  assert.match(await (await request("/login")).text(), /Masuk/);
  assert.equal((await (await request("/api/health")).json()).database, "ok");
  await request("/api/auth/me", {}, 401);

  const admin = await adminSession();
  const suffix = randomUUID().slice(0, 8);
  const branch = "branch-jkt";
  const otherBranch = "branch-sby";
  const staffEmail = `uji-${suffix}@sirkula.test`;
  const staffPassword = "SyntheticF0Password!123";
  const staff = await data(await request("/api/users", write(admin, {
    name: "Pengguna uji Jakarta", email: staffEmail, password: staffPassword,
    roleIds: ["role-akuntan"], branchIds: [branch], reason: "Uji akses cabang AC-11",
  }), 201));
  const local = await login(staffEmail, staffPassword);
  const session = await (await request("/api/auth/me", auth(local))).json();
  assert.deepEqual(session.user.branchIds, [branch]);

  const denied = [`/api/branches/${otherBranch}`, `/api/branches/${otherBranch}/export`, `/api/branches/${otherBranch}/pdf`];
  for (const path of denied) await request(path, auth(local), 403);
  const csv = await request(`/api/branches/${branch}/export`, auth(local));
  assert.match(csv.headers.get("content-type"), /text\/csv/i);
  const print = await request(`/api/branches/${branch}/pdf`, auth(local));
  assert.match(print.headers.get("content-type"), /text\/html/i);

  const draft = { docType: "DOC_TEST", docDate: "2026-12-20", postingDate: "2026-12-20", totalAmount: "150000.00", notes: "Dokumen sintetis F0" };
  const remote = await data(await request("/api/documents", write(admin, { ...draft, branchId: otherBranch }), 201));
  await request(`/api/documents/${remote.id}`, auth(local), 403);
  await request("/api/documents?branchId=branch-sby", auth(local), 403);
  const localDocument = await data(await request("/api/documents", write(local, { ...draft, branchId: branch }), 201));
  const path = `/api/documents/${localDocument.id}`;
  await request(`/documents/${localDocument.id}`);
  const submitted = await data(await request(path + "/submit", write(local, { version: localDocument.version })));
  await request(path + "/approve", write(local, { version: submitted.version }), 403);
  const approved = await data(await request(path + "/approve", write(admin, { version: submitted.version })));
  const post = write(local, { version: approved.version }, "POST", { "Idempotency-Key": randomUUID() });
  const posted = await data(await request(path + "/post", post));
  assert.ok(posted.number);
  assert.equal((await data(await request(path + "/post", post))).number, posted.number);
  const cancelled = await data(await request(path + "/cancel", write(local, {
    version: posted.version, reason: "Uji pembalikan",
  }, "POST", { "Idempotency-Key": randomUUID() })));
  assert.equal(cancelled.status, "cancelled");
  const revised = await data(await request(path + "/amend", write(local, {}), 201));
  assert.equal(revised.amendedFromId, localDocument.id);
  assert.equal((await (await request("/api/system/invariants", auth(admin))).json()).ok, true);

  await request(`/api/users/${staff.id}/revoke-sessions`, write(admin, { reason: "Uji pencabutan sesi" }));
  await request("/api/auth/me", auth(local), 401);
});

test("ADM-04/05/06/08/09/10 membaca pengaturan dan menjalankan operasi F0", async () => {
  const admin = await adminSession();
  const branch = "branch-jkt";
  const profile = await data(await request("/api/company", auth(admin)));
  assert.ok(profile.name);
  assert.ok(Object.hasOwn(profile, "taxRegime"));
  const numbers = await data(await request(`/api/numbering?branchId=${branch}`, auth(admin)));
  assert.ok(numbers.length > 0);
  assert.ok(numbers.every((item) => item.branchId === branch));

  const period = "/api/periods/period-2026-12";
  const locked = await data(await request(period + "/lock", write(admin, { reason: "Uji penutupan F0" })));
  try {
    assert.equal(locked.status, "locked");
    const doc = await data(await request("/api/documents", write(admin, {
      docType: "DOC_TEST", branchId: branch, docDate: "2026-12-22", postingDate: "2026-12-22",
      totalAmount: "15.00", notes: "Uji periode terkunci",
    }), 201));
    const result = await request(`/api/documents/${doc.id}/post`,
      write(admin, { version: doc.version }, "POST", { "Idempotency-Key": randomUUID() }), 422);
    assert.equal((await result.json()).error.code, "PERIOD_LOCKED");
    await request(period + "/reopen", write(admin, { reason: "" }), 400);
  } finally {
    const open = await data(await request(period + "/reopen", write(admin, { reason: "Uji pembukaan F0" })));
    assert.equal(open.status, "open");
  }

  const auditorEmail = `audit-${randomUUID().slice(0, 8)}@sirkula.test`;
  const auditorPassword = "SyntheticAuditorF0!123";
  await request("/api/users", write(admin, {
    name: "Auditor uji F0", email: auditorEmail, password: auditorPassword,
    roleIds: ["role-auditor"], branchIds: [branch, "branch-sby"], reason: "Uji ekspor audit",
  }), 201);
  const auditor = await login(auditorEmail, auditorPassword);
  const audit = await request("/api/audit/export?entity=accounting_period", auth(auditor));
  assert.match(audit.headers.get("content-type"), /^text\/csv/);
  assert.ok(parseInt(audit.headers.get("x-export-count"), 10) > 0);
  const config = await data(await request("/api/system/config", auth(admin)));
  assert.ok(config.some((entry) => !entry.verified));
  const job = await data(await request("/api/system/jobs/invariant-check", write(admin, {}), 202));
  const deadline = Date.now() + 15_000;
  let jobStatus;
  while (Date.now() < deadline) {
    const jobs = await data(await request("/api/system/jobs", auth(admin)));
    jobStatus = jobs.find((item) => item.id === job.id)?.status;
    if (jobStatus === "completed" || jobStatus === "failed") break;
    await new Promise((resolve) => setTimeout(resolve, 300));
  }
  assert.equal(jobStatus, "completed");
  const backup = await data(await request("/api/system/backups", write(admin, {}), 201));
  assert.equal(backup.encrypted, true);
  const backups = await data(await request("/api/system/backups", auth(admin)));
  assert.ok(backups.some((item) => item.id === backup.id));
});
