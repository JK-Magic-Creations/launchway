import { describe, expect, it } from "vitest";
import type { Size } from "./contract";
import { pack } from "./pack";

const sizes = (s: string): Size[] => s.split("") as Size[];
/** The rows the spans make: each is a list of spans. */
function rows(spans: number[], cols: number): number[][] {
  const out: number[][] = [[]];
  let used = 0;
  for (const w of spans) { if (used + w > cols) { out.push([]); used = 0; } out[out.length - 1].push(w); used += w; }
  return out;
}

describe("pack", () => {
  it("takes the columns a size asks for (a gap before the next row goes to the item before it), never more than the grid has", () => {
    expect(pack(sizes("sml"), 4)).toEqual([1, 3, 4]);
    expect(pack(sizes("sml"), 2)).toEqual([2, 2, 2]);
    expect(pack(sizes("sml"), 1)).toEqual([1, 1, 1]);
  });
  it("leaves nothing in an empty list", () => expect(pack([], 4)).toEqual([]));
  it("keeps the order: the spans are in the order of the items", () => {
    expect(pack(sizes("lms"), 4)).toHaveLength(3);
    expect(pack(sizes("lms"), 4)[0]).toBe(4);
  });
  it("widens the item before a gap, so a small card alone on a row is not followed by empty columns", () => {
    expect(pack(sizes("sl"), 4)).toEqual([4, 4]);
    expect(pack(sizes("msl"), 4)).toEqual([2, 2, 4]);
    expect(pack(sizes("ssml"), 4)).toEqual([1, 1, 2, 4]);
    expect(pack(sizes("sssm"), 4)).toEqual([1, 1, 2, 2]);
  });
  it("has no hole in any row but the last, for every order of up to six items at 4, 2 and 1 columns", () => {
    const all = (n: number): string[] => (n === 0 ? [""] : all(n - 1).flatMap((p) => ["s", "m", "l"].map((c) => p + c)));
    for (let n = 1; n <= 6; n++) for (const s of all(n)) for (const cols of [4, 2, 1]) {
      const spans = pack(sizes(s), cols);
      const r = rows(spans, cols);
      r.slice(0, -1).forEach((row) => expect(row.reduce((a, b) => a + b, 0), `${s} at ${cols}: ${JSON.stringify(r)}`).toBe(cols));
    }
  });
  it("does not change the order or the stored sizes: it only says how wide each is drawn", () => {
    const given = sizes("smsl");
    pack(given, 4);
    expect(given).toEqual(sizes("smsl"));
  });
});
