// What a change to a pipeline comes to, worked out from the steps of the two files, and the same change as a line diff.
import type { Outline, StepText } from "./outline.ts";

type Review = { readonly changes: readonly string[]; readonly flags: readonly string[] };

const fields = [
  ["run", "what it runs"],
  ["image", "image"],
  ["description", "description"],
  ["when", "only when"],
  ["timeout", "stop after"],
] as const;

const short = (v: string): string => (v === "" ? "none" : v.length > 40 || v.includes("\n") ? "new text" : v);

function changed(old: StepText, now: StepText): string[] {
  const out = fields.flatMap(([key, words]) =>
    old[key] === now[key] ? [] : [`${now.name}: ${words} ${short(old[key])} → ${short(now[key])}`],
  );
  const waits = (s: StepText) => (s.needs ?? []).join(", ");
  if (waits(old) !== waits(now)) {
    out.push(`${now.name}: waits for ${short(waits(old))} → ${short(waits(now))}`);
  }
  if (old.together !== now.together) {
    out.push(`${now.name} now runs ${now.together ? "together with others" : "on its own"}`);
  }
  return out;
}

/** review says what changed, in plain words, and what a reviewer should look at first: a step or a condition taken out. */
export function review(before: Outline | null, after: Outline | null): Review {
  const was = new Map((before?.steps ?? []).map((s) => [s.name, s]));
  const now = new Map((after?.steps ?? []).map((s) => [s.name, s]));
  const changes: string[] = [];
  const flags: string[] = [];
  for (const [name, step] of now) {
    const old = was.get(name);
    if (old === undefined) {
      changes.push(`${name} added`);
    } else {
      changes.push(...changed(old, step));
      if (old.when !== "" && step.when === "") {
        flags.push(`${name} no longer has a condition: it runs every time`);
      }
    }
  }
  for (const name of was.keys()) {
    if (!now.has(name)) {
      changes.push(`${name} removed`);
      flags.push(`a step was removed: ${name}`);
    }
  }
  const order = (m: ReadonlyMap<string, StepText>) => [...m.keys()].filter((n) => was.has(n) && now.has(n)).join("\n");
  if (order(was) !== order(now)) {
    changes.push("steps reordered");
  }
  return { changes, flags };
}

type Line = { readonly kind: "same" | "add" | "del"; readonly text: string };

function table(x: readonly string[], y: readonly string[]): number[][] {
  const t: number[][] = Array.from({ length: x.length + 1 }, () => new Array<number>(y.length + 1).fill(0));
  const at = (i: number, j: number) => t[i]?.[j] ?? 0;
  for (let i = x.length - 1; i >= 0; i--) {
    for (let j = y.length - 1; j >= 0; j--) {
      (t[i] as number[])[j] = x[i] === y[j] ? at(i + 1, j + 1) + 1 : Math.max(at(i + 1, j), at(i, j + 1));
    }
  }
  return t;
}

/** lineDiff compares two texts line by line, with the longest run of lines they share kept as it is. */
export function lineDiff(a: string, b: string): readonly Line[] {
  const x = a.split("\n");
  const y = b.split("\n");
  const t = table(x, y);
  const at = (i: number, j: number) => t[i]?.[j] ?? 0;
  const out: Line[] = [];
  let i = 0;
  let j = 0;
  while (i < x.length || j < y.length) {
    if (i < x.length && j < y.length && x[i] === y[j]) {
      out.push({ kind: "same", text: x[i] ?? "" });
      i++;
      j++;
    } else if (j < y.length && (i === x.length || at(i, j + 1) >= at(i + 1, j))) {
      out.push({ kind: "add", text: y[j] ?? "" });
      j++;
    } else {
      out.push({ kind: "del", text: x[i] ?? "" });
      i++;
    }
  }
  return out;
}
