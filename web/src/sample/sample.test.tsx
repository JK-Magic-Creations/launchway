import { afterEach, describe, expect, it, vi } from "vitest";

afterEach(() => {
  vi.unstubAllEnvs();
  vi.unstubAllGlobals();
  vi.resetModules();
  document.body.innerHTML = "";
});

describe("the sample server of a development build", () => {
  it("answers what Home reads and a signed-in person, and lets everything else through", async () => {
    vi.stubEnv("VITE_SAMPLE_DATA", "1");
    const real = vi.fn(() => Promise.resolve(new Response(null, { status: 404 })));
    vi.stubGlobal("fetch", real);
    const root = document.createElement("div");
    root.id = "root";
    document.body.append(root);
    await import("../main.tsx");
    const get = (path: string) => fetch(path, { method: "GET" });
    const me = await get("/v1/access/member/me");
    expect(me.status).toBe(200);
    expect(((await me.json()) as { role: string }).role).toBe("owner");
    expect((await get("/v1/access/me")).status).toBe(401);
    const repos = (await (await get("/v1/organizations/acme/git/repositories")).json()) as { items: unknown[] };
    expect(repos.items.length).toBeGreaterThan(5);
    expect((await get("/v1/organizations/acme/pipelines/checkout-build/flights")).status).toBe(200);
    expect((await get("/v1/organizations/acme/members")).status).toBe(200);
    expect((await get("/v1/organizations/acme/station-pools")).status).toBe(200);
    expect((await get("/v1/access/member/ssh-keys")).status).toBe(200);
    expect((await fetch("/v1/access/member/me", { method: "POST" })).status).toBe(404);
    expect((await get("/v1/ping")).status).toBe(404);
    expect((await fetch(new URL("/v1/access/member/me", window.location.origin))).status).toBe(200);
    expect((await fetch(new Request(new URL("/v1/access/member/me", window.location.origin)))).status).toBe(200);
    expect(real).toHaveBeenCalledTimes(2);
  });

  it("is not installed without the flag", async () => {
    const real = vi.fn(() => Promise.resolve(new Response(null, { status: 404 })));
    vi.stubGlobal("fetch", real);
    const root = document.createElement("div");
    root.id = "root";
    document.body.append(root);
    await import("../main.tsx");
    await fetch("/v1/access/member/me");
    expect(real).toHaveBeenCalled();
  });
});
