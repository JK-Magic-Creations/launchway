import { describe, expect, it } from "vitest";
import type { RepoRow } from "./repoListApi";
import { applyFilters, distinct, hostLabel, rowState, rowStatus, type Filters } from "./repoListLogic";

const row = (o: Partial<RepoRow>): RepoRow => ({ host: "Launchway", history: [], running: 0, needs: 0, open_pulls: 0, updated_at: 0, mine: false, starred: false, ...o });
const rows = [
  row({ name: "payments-api", project: "pay", project_name: "Payments", language: "Go", updated_at: 30, open_pulls: 3, last: { id: "r1", number: 212, status: "succeeded", created_at: 30 }, mine: true }),
  row({ name: "ledger-worker", project: "pay", project_name: "Payments", language: "Go", updated_at: 20, open_pulls: 1, last: { id: "r2", number: 57, status: "failed", created_at: 20 } }),
  row({ name: "card-sdk", host: "git.example.com", language: "TypeScript", updated_at: 10, starred: true, last: { id: "r3", number: 90, status: "running", created_at: 10 } }),
  row({ path: "demo/scratch", updated_at: 5 }),
];
const f = (o: Partial<Filters> = {}): Filters => ({ tab: "all", q: "", project: "", host: "", language: "", sort: "activity", visited: [], ...o });
const names = (l: RepoRow[]) => l.map((r) => r.name ?? r.path);

describe("rowStatus", () => {
  it("says what a person should do", () => {
    expect(rowStatus(rows[0]).word).toBe("Healthy");
    expect(rowStatus(rows[1])).toEqual({ state: "bad", word: "Needs a look" });
    expect(rowStatus(rows[2]).state).toBe("run");
    expect(rowStatus(rows[3]).word).toBe("Not connected");
    expect(rowStatus(row({ name: "x", error: "no" })).word).toBe("Cannot be reached");
    expect(rowStatus(row({ name: "x", needs: 1, last: { id: "a", number: 1, status: "succeeded", created_at: 1 } })).word).toBe("Waiting");
  });
});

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

describe("the shared status words and the host's short name", () => {
  const base = { host: "x", history: [], running: 0, needs: 0, open_pulls: 0, updated_at: 0, mine: false, starred: false };
  it("maps a row to the shared states", () => {
    expect(rowState({ ...base })).toBe("idle");
    expect(rowState({ ...base, last: { id: "1", number: 1, status: "succeeded", created_at: 1 } })).toBe("ok");
    expect(rowState({ ...base, last: { id: "1", number: 1, status: "failed", created_at: 1 } })).toBe("bad");
    expect(rowState({ ...base, needs: 1, last: { id: "1", number: 1, status: "succeeded", created_at: 1 } })).toBe("wait");
    expect(rowState({ ...base, running: 1 })).toBe("run");
    expect(rowState({ ...base, last: { id: "1", number: 1, status: "queued", created_at: 1 } })).toBe("hold");
    expect(rowState({ ...base, error: "x" })).toBe("warn");
  });
  it("shortens the host: built-in, known and other", () => {
    expect(hostLabel("Launchway")).toBe("Hosted here");
    expect(hostLabel("github.com")).toBe("GitHub");
    expect(hostLabel("www.git.example.com")).toBe("git.example.com");
    expect(hostLabel("")).toBe("");
  });
});
