import { describe, expect, it } from "vitest";
import type { RepoRow } from "./repoListApi";
import { applyFilters, distinct, failing, hostLabel, standing, type Filters } from "./repoListLogic";

const row = (o: Partial<RepoRow>): RepoRow => ({ pipelines: 1, host: "Launchway", history: [], running: 0, needs: 0, open_pulls: 0, updated_at: 0, mine: false, starred: false, ...o });
const rows = [
  row({ name: "payments-api", project: "pay", project_name: "Payments", language: "Go", updated_at: 30, open_pulls: 3, last: { id: "r1", number: 212, status: "succeeded", created_at: 30 }, mine: true }),
  row({ name: "ledger-worker", project: "pay", project_name: "Payments", language: "Go", updated_at: 20, open_pulls: 1, last: { id: "r2", number: 57, status: "failed", created_at: 20 } }),
  row({ name: "card-sdk", host: "git.example.com", language: "TypeScript", updated_at: 10, starred: true, last: { id: "r3", number: 90, status: "running", created_at: 10 } }),
  row({ path: "demo/scratch", updated_at: 5 }),
];
const f = (o: Partial<Filters> = {}): Filters => ({ tab: "all", q: "", project: "", host: "", language: "", sort: "activity", visited: [], ...o });
const names = (l: RepoRow[]) => l.map((r) => r.name ?? r.path);


describe("applyFilters", () => {
  it("orders by last activity, name, failing first and open pull requests", () => {
    expect(names(applyFilters(rows, f()))).toEqual(["payments-api", "ledger-worker", "card-sdk", "demo/scratch"]);
    expect(names(applyFilters(rows, f({ sort: "name" })))).toEqual(["card-sdk", "demo/scratch", "ledger-worker", "payments-api"]);
    expect(names(applyFilters(rows, f({ sort: "failing" })))[0]).toBe("ledger-worker");
    expect(names(applyFilters(rows, f({ sort: "pulls" })))[0]).toBe("payments-api");
  });
  it("keeps the tabs apart", () => {
    expect(names(applyFilters(rows, f({ tab: "mine" })))).toEqual(["payments-api"]);
    expect(names(applyFilters(rows, f({ tab: "starred" })))).toEqual(["card-sdk"]);
    expect(names(applyFilters(rows, f({ tab: "unassigned" })))).toEqual(["card-sdk", "demo/scratch"]);
    expect(names(applyFilters(rows, f({ tab: "failing" })))).toEqual(["ledger-worker"]);
    expect(names(applyFilters(rows, f({ tab: "visited", visited: ["card-sdk", "payments-api"] })))).toEqual(["card-sdk", "payments-api"]);
  });
  it("filters by project, host, language and text", () => {
    expect(names(applyFilters(rows, f({ project: "pay" })))).toEqual(["payments-api", "ledger-worker"]);
    expect(names(applyFilters(rows, f({ project: "none" })))).toEqual(["card-sdk", "demo/scratch"]);
    expect(names(applyFilters(rows, f({ host: "git.example.com" })))).toEqual(["card-sdk"]);
    expect(names(applyFilters(rows, f({ language: "Go" })))).toEqual(["payments-api", "ledger-worker"]);
    expect(names(applyFilters(rows, f({ q: "SCRATCH" })))).toEqual(["demo/scratch"]);
  });
  it("lists the values a filter offers once, in order", () => {
    expect(distinct(rows, (r) => r.language)).toEqual(["Go", "TypeScript"]);
  });
});

describe("a repository's standing", () => {
  const h = (...history: string[]) => row({ name: "x", history, last: history.length ? { id: "r", number: 1, status: history[0], created_at: 1 } : undefined });
  const S = "succeeded", F = "failed";
  it("names how it has been doing from the results of its last Flights, newest first", () => {
    expect(standing(h(F, F, F, S))).toEqual({ state: "bad", word: "Failing for 3 Flights" });
    expect(standing(h(F, S, S))).toEqual({ state: "bad", word: "Failing for 1 Flight" });
    expect(standing(h(S, S, S, S, S))).toEqual({ state: "ok", word: "Steady" });
    expect(standing(h(S, S, F, F, F))).toEqual({ state: "ok", word: "Recovered" });
    expect(standing(h(S, F, S, F, S))).toEqual({ state: "warn", word: "Flaky: 2 of the last 5 failed" });
    expect(standing(h(S, F, S, S, S, F, F))).toEqual({ state: "ok", word: "Recovered" });
  });
  it("says so when there is nothing to judge", () => {
    expect(standing(h())).toEqual({ state: "idle", word: "No Flights yet" });
    expect(standing({ ...h(), pipelines: 0 })).toEqual({ state: "idle", word: "No pipeline yet" });
    expect(standing({ ...h(), running: 1 })).toEqual({ state: "run", word: "First Flight running" });
    expect(standing(row({ path: "demo/x" }))).toEqual({ state: "idle", word: "Not connected" });
  });
  it("puts a host that does not answer first, then failures, then a Clearance that waits", () => {
    expect(standing({ ...h(S, S), error: "no route" })).toEqual({ state: "bad", word: "Cannot be reached" });
    expect(standing({ ...h(F, F), needs: 2 })).toEqual({ state: "bad", word: "Failing for 2 Flights" });
    expect(standing({ ...h(S, S), needs: 2 })).toEqual({ state: "wait", word: "Waiting for a Clearance" });
    expect(standing({ ...h(), needs: 1 })).toEqual({ state: "wait", word: "Waiting for a Clearance" });
  });
  it("makes the Failing view agree with the word: failing or not reachable", () => {
    expect(failing(h(F))).toBe(true);
    expect(failing({ ...h(S), error: "x" })).toBe(true);
    expect(failing(h(S, F))).toBe(false);
    expect(failing(h(S, S, F, F, F))).toBe(false);
  });
});

describe("the host's short name", () => {
  it("shortens the host: built-in, local, known and other", () => {
    expect(hostLabel("Launchway")).toBe("Hosted here");
    expect(hostLabel("local")).toBe("Local folder");
    expect(hostLabel("github.com")).toBe("GitHub");
    expect(hostLabel("www.git.example.com")).toBe("git.example.com");
    expect(hostLabel("")).toBe("");
  });
});
