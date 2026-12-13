import { describe, expect, it } from "vitest";
import { bounds, type FilterSpec, fromLocal, localMoment, parseSearch, searchAddress, valueError } from "./search.ts";

type F = "kind" | "actor" | "target";
const filters: readonly FilterSpec<F>[] = [
  { name: "kind", label: "Kind", hint: "", takes: "kind" },
  { name: "actor", label: "Actor", hint: "", takes: "id" },
  { name: "target", label: "Target", hint: "", takes: "id" },
];
const id = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a60";
const read = (q: string) => parseSearch(new URLSearchParams(q), filters);

describe("a search kept in the address", () => {
  it("takes one filter: the first the address names, in the order of the filters", () => {
    expect(read(`target=${id}&kind=api.call`).filter).toEqual({ name: "kind", value: "api.call" });
    expect(read(`target=${id}&actor=${id}`).filter).toEqual({ name: "actor", value: id });
  });

  it("drops a value the server would refuse, and reads an id in lower case", () => {
    expect(read("kind=API.call&actor=nope").filter).toBeNull();
    expect(read(`actor=${id.toUpperCase()}`).filter).toEqual({ name: "actor", value: id });
    expect(read("actor=").filter).toBeNull();
  });

  it("reads a window by name, or between two moments, and drops one that is not", () => {
    expect(read("window=7d")).toMatchObject({ window: "7d", from: null, until: null });
    expect(read("window=forever").window).toBe("all");
    expect(read("from=2027-03-04T10:00:00Z&until=nonsense")).toMatchObject({
      window: "between",
      from: "2027-03-04T10:00:00.000Z",
      until: null,
    });
    expect(read("window=between").window).toBe("between");
    expect(read("window=7d&from=2027-03-04T10:00:00Z").from).toBeNull();
  });

  it("writes the same search as the same address, and reads it back", () => {
    const cases = [
      { filter: null, window: "all", from: null, until: null },
      { filter: { name: "actor", value: id }, window: "24h", from: null, until: null },
      { filter: { name: "kind", value: "api.call" }, window: "between", from: "2027-03-04T10:00:00.000Z", until: null },
      { filter: null, window: "between", from: null, until: "2027-03-05T00:00:00.000Z" },
      { filter: null, window: "between", from: null, until: null },
    ] as const;
    for (const c of cases) {
      const address = searchAddress("/t", c);
      expect(read(address.slice(address.indexOf("?") + 1 || address.length))).toEqual(c);
    }
    expect(searchAddress("/t", cases[0])).toBe("/t");
    expect(searchAddress("/t", cases[1])).toBe(`/t?actor=${id}&window=24h`);
  });
});

describe("the bounds a search sends", () => {
  const now = Date.parse("2027-03-04T10:00:00Z");
  it("reach back from now for a span, with no end, and send nothing for the whole window", () => {
    expect(bounds(read("window=1h"), now)).toEqual({ from: "2027-03-04T09:00:00.000Z" });
    expect(bounds(read("window=30d"), now)).toEqual({ from: "2027-02-02T10:00:00.000Z" });
    expect(bounds(read(""), now)).toEqual({});
  });

  it("send the moments of a window between two, each only when it has one", () => {
    expect(bounds(read("until=2027-03-04T09:00:00Z"), now)).toEqual({ until: "2027-03-04T09:00:00.000Z" });
    expect(bounds(read("from=2027-03-01T00:00:00Z&until=2027-03-04T09:00:00Z"), now)).toEqual({
      from: "2027-03-01T00:00:00.000Z",
      until: "2027-03-04T09:00:00.000Z",
    });
  });
});

describe("what a filter takes", () => {
  it("is an id as the server writes one, or a kind's name", () => {
    expect(valueError("id", id)).toBeNull();
    expect(valueError("id", id.toUpperCase())).toBeNull();
    expect(valueError("id", "12")).not.toBeNull();
    expect(valueError("kind", "api.call")).toBeNull();
    expect(valueError("kind", "api")).not.toBeNull();
  });
});

describe("a moment in a box of the reader's time zone", () => {
  it("goes there and back to the minute, and is empty for none", () => {
    const at = "2027-03-04T10:15:00.000Z";
    expect(fromLocal(localMoment(at))).toBe(at);
    expect(localMoment(null)).toBe("");
    expect(localMoment("nonsense")).toBe("");
    expect(fromLocal("")).toBeNull();
  });
});
