import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { MeContext } from "../auth";
import type { RunDetail } from "../api";
import { me, run } from "../test/fixtures";
import { SecurityTab } from "./RunSecurity";

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

const counts = { total: 0, critical: 0, high: 0, medium: 0, low: 0, unknown: 0 };
const findings = (extra: object = {}) => ({ counts, statuses: { new: 0, existing: 0, fixed: 0 }, steps: [], sboms: [], declared: [], tools: [], findings: [], matched: 0, ...extra });
const serve = (body: unknown) => vi.stubGlobal("fetch", vi.fn(async (url: string) => {
  const b = String(url).includes("/inspection") ? { present: false, blocked: false, summary: "", default_branch: false, counts: {}, checks: [], findings: [], matched: 0 } : body;
  return new Response(JSON.stringify(b), { status: 200, headers: { "Content-Type": "application/json" } });
}));
const show = (over: object) => render(<MeContext.Provider value={me()}><SecurityTab run={{ ...run(), step_list: [], ...over } as unknown as RunDetail} version="1" /></MeContext.Provider>);

// Zero findings from scans that could not run is not a clean zero, and results that are not counted are named.
describe("the Security tab and scans that did no work", () => {
  it("does not show a green zero when steps could not run", async () => {
    serve(findings());
    const { container } = show({ could_not_run: 2, could_not_run_steps: ["inspect-vuln-deps", "audit-pip"] });
    expect(await screen.findByText(/2 steps could not run \(inspect-vuln-deps, audit-pip\)/)).toBeTruthy();
    expect(screen.getByText("findings in what ran")).toBeTruthy();
    expect(container.querySelector(".tsum-rate-ok")).toBeNull();
  });
  it("shows the green zero when every step did its work", async () => {
    serve(findings());
    const { container } = show({});
    await screen.findByText("findings");
    expect(container.querySelector(".tsum-rate-ok")).not.toBeNull();
  });
  it("names an audit whose results are not counted", async () => {
    serve(findings({ not_counted: ["audit-npm"] }));
    show({});
    expect(await screen.findByText(/audit-npm is not counted here/)).toBeTruthy();
  });
});
