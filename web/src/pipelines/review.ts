// What a change to a pipeline comes to, worked out by comparing two models, and the same change as a line diff of the files.
import type { Definition, OptionValue, Step } from "./definition.ts";
import { fieldOf } from "./schema.ts";

type Flag = { readonly id: string; readonly words: string };

type Review = { readonly changes: readonly string[]; readonly flags: readonly Flag[] };

function stepsOf(d: Definition): readonly Step[] {
  return d.blocks.flatMap((b) => b.steps);
}

function show(step: Step, key: string, v: OptionValue | undefined): string {
  const unit = fieldOf(step.kind, key)?.unit;
  return v === undefined ? "none" : unit === "%" ? `${v}%` : String(v);
}

function optionChanges(before: Step, after: Step): string[] {
  const keys = new Set([...Object.keys(before.options), ...Object.keys(after.options)]);
  const out: string[] = [];
  for (const key of keys) {
    const a = before.options[key];
    const b = after.options[key];
    if (a !== b) {
      const label = (fieldOf(after.kind, key)?.label ?? key).toLowerCase();
      out.push(`${after.name}: ${label} ${show(before, key, a)} → ${show(after, key, b)}`);
    }
  }
  return out;
}

function productionWithoutApproval(d: Definition): boolean {
  const steps = stepsOf(d);
  return steps.some(
    (s, i) =>
      s.kind === "deploy" &&
      s.options.environment === "production" &&
      !steps.slice(0, i).some((p) => p.kind === "approval"),
  );
}

function usesSecret(s: Step): boolean {
  return Object.keys(s.options).some((k) => k.startsWith("secret"));
}

function isGate(s: Step): boolean {
  return s.fromProject || s.kind === "scan" || s.kind === "approval";
}

function secretFlag(name: string): Flag {
  return { id: `secret:${name}`, words: `${name} uses a secret it did not use before` };
}

/** What changed in a step that was there before and still is, and the flags that change raises. */
function keptStep(old: Step, now: Step): { readonly changes: string[]; readonly flags: Flag[] } {
  const changes = optionChanges(old, now);
  const flags: Flag[] = [];
  if (old.when !== now.when) {
    changes.push(`${now.name}: only when ${old.when ?? "always"} → ${now.when ?? "always"}`);
  }
  if (!usesSecret(old) && usesSecret(now)) {
    flags.push(secretFlag(now.name));
  }
  if (
    typeof old.options.coverage === "number" &&
    (now.options.coverage === undefined || Number(now.options.coverage) < old.options.coverage)
  ) {
    flags.push({ id: `coverage:${now.name}`, words: `the coverage gate of ${now.name} was lowered or removed` });
  }
  return { changes, flags };
}

function removed(
  was: ReadonlyMap<string, Step>,
  now: ReadonlyMap<string, Step>,
): { readonly changes: string[]; readonly flags: Flag[] } {
  const gone = [...was].filter(([name]) => !now.has(name));
  return {
    changes: gone.map(([name]) => `${name} removed`),
    flags: gone
      .filter(([, s]) => isGate(s))
      .map(([name]) => ({ id: `gate:${name}`, words: `a gate was removed: ${name}` })),
  };
}

function namesInOrder(d: Definition, keep: ReadonlyMap<string, Step>): string {
  return stepsOf(d)
    .map((s) => s.name)
    .filter((n) => keep.has(n))
    .join("\u0000");
}

/** review says what changed from one definition to another, in plain words, and raises the flags a reviewer should look at first:
 * a secret newly used, a deployment to production with no approval before it, a gate taken out or loosened. */
export function review(before: Definition, after: Definition): Review {
  const was = new Map(stepsOf(before).map((s) => [s.name, s]));
  const now = new Map(stepsOf(after).map((s) => [s.name, s]));
  const changes: string[] = [];
  const flags: Flag[] = [];
  for (const [name, s] of now) {
    const old = was.get(name);
    if (old === undefined) {
      changes.push(`${name} added`);
      flags.push(...(usesSecret(s) ? [secretFlag(name)] : []));
    } else {
      const kept = keptStep(old, s);
      changes.push(...kept.changes);
      flags.push(...kept.flags);
    }
  }
  const gone = removed(was, now);
  changes.push(...gone.changes);
  flags.push(...gone.flags);
  const both = new Map([...was].filter(([n]) => now.has(n)));
  if (namesInOrder(before, both) !== namesInOrder(after, both)) {
    changes.push("steps reordered");
  }
  if (productionWithoutApproval(after) && !productionWithoutApproval(before)) {
    flags.push({ id: "production", words: "deploys to production without an approval before it" });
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
