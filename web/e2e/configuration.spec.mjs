// End-to-end: application configuration and the OpenFeature routes, against a real server with demo data (run through
// scripts/a11y-server.sh, which sets LAUNCHWAY_A11Y_URL). The demo has launched nothing, so an application's page cannot show its
// Configuration tab here (the component tests in src/pages/apps cover the tab); what this checks is the server's side, which a
// browser and an SDK both depend on: a setting is defined and validated, a value is set and explained, a key is made and shown once,
// and OFREP and the flagd definitions answer for that key and for no other.
import assert from "node:assert/strict";
import { describe, it } from "node:test";
import { server } from "../scripts/a11y-lib.mjs";

const { url } = server();
const call = (path, init = {}) => fetch(url + path, { ...init, headers: { "X-Launchway-CSRF": "1", "Content-Type": "application/json", ...(init.headers ?? {}) } });
const json = async (path, init) => { const r = await call(path, init); const text = await r.text(); let body = null; try { body = JSON.parse(text); } catch { /* not JSON */ } return { status: r.status, body, text, headers: r.headers }; };
const cfg = "/api/v1/projects/shop-api/applications/api/config";
const put = (path, body) => json(cfg + path, { method: "PUT", body: JSON.stringify(body) });

describe("application configuration over the API", () => {
  it("validates a value against the setting's rules and keeps secrets as references", async () => {
    assert.equal((await put("/settings/pool", { type: "number", mode: "static", rules: { min: 1, max: 100 }, safe: 10, reason: "e2e" })).status, 200);
    assert.equal((await put("/settings/rate", { type: "number", mode: "live", reason: "e2e" })).status, 200);
    assert.equal((await put("/settings/db.password", { type: "secret", reason: "e2e" })).status, 200);
    const high = await put("/values/pool", { environment: "dev", value: 500, reason: "too many" });
    assert.equal(high.status, 400);
    assert.match(high.text, /above the maximum/);
    assert.equal((await put("/values/pool", { environment: "dev", value: 20, reason: "start" })).status, 200);
    assert.equal((await put("/values/rate", { environment: "dev", value: 5, reason: "start" })).status, 200);
    assert.equal((await put("/values/db.password", { environment: "dev", value: "hunter2", reason: "x" })).status, 400);
    assert.equal((await put("/values/db.password", { environment: "dev", value: "vault://shop/db#password", reason: "x" })).status, 200);
  });
  it("says why a value is what it is, and compares two environments", async () => {
    const why = await json(`${cfg}/explain/pool?environment=dev`);
    assert.equal(why.body.value, 20);
    assert.ok(why.body.why.rule.length > 10);
    await put("/values/pool", { environment: "staging", value: 30, reason: "e2e" });
    const cmp = await json(`${cfg}/compare?from=dev&to=staging`);
    assert.equal(cmp.status, 200);
    assert.ok(cmp.body.changes.some((c) => c.name === "pool" && c.kind === "changed"));
  });
  it("takes a value back to its safe value, and records that it did", async () => {
    const back = await json(`${cfg}/retreat/pool`, { method: "POST", body: JSON.stringify({ environment: "dev", reason: "e2e retreat" }) });
    assert.equal(back.status, 200);
    assert.equal(back.body.waiting, undefined);
    const hist = await json(`${cfg}/history?setting=pool&environment=dev`);
    assert.ok(hist.body.changes.some((c) => c.retreat === true));
  });
  it("renders the static settings as a file with a step template", async () => {
    const r = await json(`${cfg}/render?environment=dev&format=env`);
    assert.match(r.body.body, /POOL=10/);
    assert.doesNotMatch(r.body.body, /RATE/); // a live setting is not delivered as a static one
    assert.match(r.body.step, /launchway config app render/);
  });
});

describe("OpenFeature: OFREP and flagd", () => {
  it("serves a live setting to the key made for its application, and to nothing else", async () => {
    const made = await json(`${cfg}/keys`, { method: "POST", body: JSON.stringify({ environment: "dev", name: "e2e" }) });
    assert.equal(made.status, 201);
    const key = made.body.key;
    assert.match(key, /^lwc_/);
    const auth = { Authorization: "Bearer " + key };
    const one = await json("/ofrep/v1/evaluate/flags/config.rate", { method: "POST", headers: auth, body: JSON.stringify({ context: { targetingKey: "pod-1" } }) });
    assert.equal(one.status, 200);
    assert.equal(one.body.value, 5);
    assert.ok(one.body.reason);
    const missing = await json("/ofrep/v1/evaluate/flags/config.pool", { method: "POST", headers: auth, body: "{}" });
    assert.equal(missing.status, 404);
    assert.equal(missing.body.errorCode, "FLAG_NOT_FOUND");
    const bulk = await json("/ofrep/v1/evaluate/flags", { method: "POST", headers: auth, body: "{}" });
    assert.equal(bulk.status, 200);
    const again = await call("/ofrep/v1/evaluate/flags", { method: "POST", headers: { ...auth, "If-None-Match": bulk.headers.get("etag") }, body: "{}" });
    assert.equal(again.status, 304);
    const flagd = await json("/flagd/v1/flags", { headers: auth });
    assert.equal(flagd.status, 200);
    assert.ok(flagd.body.flags["config.rate"]);
    assert.equal(flagd.body.flags["config.rate"].variants[flagd.body.flags["config.rate"].defaultVariant], 5);
    for (const bad of ["", "lwc_", "lwc_000000000000_nope", key + "x"]) {
      const r = await call("/ofrep/v1/evaluate/flags", { method: "POST", headers: bad ? { Authorization: "Bearer " + bad } : {}, body: "{}" });
      assert.equal(r.status, 401, `key ${JSON.stringify(bad)}`);
    }
    // The list of keys never shows the secret; revoking stops the key at once.
    const list = await json(`${cfg}/keys?environment=dev`);
    assert.ok(!list.text.includes(key));
    assert.equal((await json(`${cfg}/keys/${list.body.keys[0].id}`, { method: "DELETE" })).status, 200);
    assert.equal((await call("/ofrep/v1/evaluate/flags", { method: "POST", headers: auth, body: "{}" })).status, 401);
  });
  it("tells a browser which methods it may use before a request", async () => {
    const r = await call("/ofrep/v1/evaluate/flags", { method: "OPTIONS", headers: { Origin: "https://app.example.com" } });
    assert.equal(r.status, 204);
    assert.match(r.headers.get("access-control-allow-headers") ?? "", /Authorization/);
  });
});
