import { type DragEvent, Fragment, type ReactNode } from "react";
import { Button } from "../kit/Button.tsx";
import { Icon } from "../kit/Icon.tsx";
import { Light, type LightState, Runway } from "../kit/Runway.tsx";
import { Listed, Name } from "../repositories/Name.tsx";
import type { Block, Definition, Step, StepRef } from "./definition.ts";
import type { StepResult } from "./model.ts";
import "./editor.surface.css";

const stateWords: Readonly<Record<StepResult["state"], string>> = {
  ok: "Passed",
  failed: "Failed",
  skipped: "Skipped",
  running: "Running",
  waiting: "Waiting",
};

/** Where a moved or added step goes: before the row at an index (the number of rows means the end), or together with that row. */
export type Place = { readonly before: number } | { readonly into: number };

type Editing = {
  readonly onMove: (from: StepRef, to: Place) => void;
  readonly onAdd: (to: Place) => void;
};

/** A hold is a step that stops the runway until something allows it: an approval, or a gate the project put there. */
function isHold(step: Step): boolean {
  return step.kind === "approval" || (step.fromProject && step.kind === "scan");
}

/** refFrom reads the step that was dragged; anything else dropped here, from another page or program, is not one. */
function refFrom(e: DragEvent): StepRef | null {
  try {
    const v: unknown = JSON.parse(e.dataTransfer.getData("text/plain"));
    return typeof v === "object" && v !== null && "block" in v && typeof v.block === "number" ? (v as StepRef) : null;
  } catch {
    return null;
  }
}

function same(a: StepRef | null, b: StepRef): boolean {
  return a !== null && a.block === b.block && a.sub === b.sub;
}

/** uniqueIds names each of a list of names once, even when a name is there twice. */
function uniqueIds(names: readonly string[]): readonly string[] {
  const seen = new Map<string, number>();
  return names.map((name) => {
    const n = (seen.get(name) ?? 0) + 1;
    seen.set(name, n);
    return `${name}#${n}`;
  });
}

/** rowState is how one row of the runway stands in a run: failed if any step failed, running or waiting if one is, passed when all
 * are, and skipped when they were not reached. */
function rowState(results: readonly StepResult[] | undefined, block: number): StepResult["state"] | "" {
  const mine = results?.filter((r) => r.block === block) ?? [];
  const has = (s: StepResult["state"]) => mine.some((r) => r.state === s);
  const order = ["failed", "running", "waiting", "skipped"] as const;
  return mine.length === 0 ? "" : (order.find(has) ?? "ok");
}

/** lightOf is the light of a step: in a run how it stands, in a file that it is a step or a hold. */
function lightOf(step: Step | undefined, state: StepResult["state"] | "" | undefined): LightState {
  const hold = step !== undefined && isHold(step);
  if (state === undefined || state === "" || state === "waiting") {
    return hold ? "hold" : state === "waiting" ? "waiting" : "idle";
  }
  return state;
}

function Gap({
  at,
  lit,
  editing,
}: {
  readonly at: number;
  readonly lit: boolean;
  readonly editing: Editing | undefined;
}) {
  const line = <span className={lit ? "rw-line lit" : "rw-line"} aria-hidden="true" />;
  if (editing === undefined) {
    return <div className="rw-gap">{line}</div>;
  }
  const drop = (e: DragEvent) => {
    e.preventDefault();
    const from = refFrom(e);
    if (from !== null) {
      editing.onMove(from, { before: at });
    }
  };
  return (
    <div className="rw-gap">
      {line}
      <button
        type="button"
        className="rw-plus"
        aria-label="Add a step here"
        onClick={() => editing.onAdd({ before: at })}
        onDragOver={(e) => e.preventDefault()}
        onDrop={drop}
      >
        <Icon name="plus" />
      </button>
    </div>
  );
}

/** labelOf is what goes under a step's name: in a run, how it stands; in a file, the line it says it is for (the file author's text, in a
 * Name of its own so that it cannot reorder what is round it), its condition, where it comes from. */
function labelOf(step: Step, fresh: boolean, result: StepResult | undefined): ReactNode {
  if (result !== undefined) {
    const words =
      result.state === "skipped" || result.state === "waiting"
        ? result.note
        : [stateWords[result.state], result.note].filter((w) => w !== "").join(", ");
    return words === "" ? null : words;
  }
  const said = step.description === undefined ? null : <Name>{step.description}</Name>;
  const pieces = [said, step.when, step.fromProject ? "From the project" : null, fresh ? "New" : null];
  return pieces.every((p) => p === null) ? null : <Listed>{pieces}</Listed>;
}

function Marker({
  step,
  ref_,
  block,
  selected,
  fresh,
  result,
  onSelect,
  editing,
}: {
  readonly step: Step;
  readonly ref_: StepRef;
  readonly block: number;
  readonly selected: StepRef | null;
  readonly fresh: boolean;
  readonly result: StepResult | undefined;
  readonly onSelect: ((ref: StepRef) => void) | undefined;
  readonly editing: Editing | undefined;
}) {
  const hold = isHold(step);
  const classes = [
    "rw-marker",
    hold ? "hold" : "",
    result?.state ?? "",
    same(selected, ref_) ? "sel" : "",
    fresh ? "new" : "",
  ]
    .filter((c) => c !== "")
    .join(" ");
  const label = labelOf(step, fresh, result);
  const body: ReactNode = (
    <>
      {ref_.sub === undefined ? null : <Light state={lightOf(step, result?.state)} />}
      <span className="rw-name">
        {hold ? "Hold: " : null}
        <Name>{step.name}</Name>
      </span>
      {label === null ? null : <span className="rw-label">{label}</span>}
    </>
  );
  if (onSelect === undefined) {
    return <div className={classes}>{body}</div>;
  }
  return (
    <button
      type="button"
      className={classes}
      aria-pressed={same(selected, ref_)}
      draggable={editing !== undefined}
      onClick={() => onSelect(ref_)}
      onDragStart={(e) => e.dataTransfer.setData("text/plain", JSON.stringify(ref_))}
      onDragOver={(e) => {
        if (editing !== undefined) {
          e.preventDefault();
        }
      }}
      onDrop={(e) => {
        e.preventDefault();
        const from = refFrom(e);
        if (from !== null) {
          editing?.onMove(from, { into: block });
        }
      }}
    >
      {body}
    </button>
  );
}

type Shared = {
  readonly selected: StepRef | null;
  readonly isNew: (s: Step) => boolean;
  readonly results: readonly StepResult[] | undefined;
  readonly onSelect: ((ref: StepRef) => void) | undefined;
  readonly editing: Editing | undefined;
};

function Row({
  block,
  index,
  state,
  shared,
}: {
  readonly block: Block;
  readonly index: number;
  readonly state: StepResult["state"] | "";
  readonly shared: Shared;
}) {
  const ids = uniqueIds(block.steps.map((s) => s.name));
  const markers = block.steps.map((s, i) => (
    <Marker
      key={ids[i]}
      step={s}
      ref_={block.together ? { block: index, sub: i } : { block: index }}
      block={index}
      selected={shared.selected}
      fresh={shared.isNew(s)}
      result={shared.results?.find((r) => r.block === index && r.name === s.name)}
      onSelect={shared.onSelect}
      editing={shared.editing}
    />
  ));
  return (
    <div className={`rw-row ${state === "" ? "" : `is-${state}`}`.trim()}>
      <span className={state === "ok" ? "rw-line lit" : "rw-line"} aria-hidden="true" />
      <Light state={lightOf(block.together ? undefined : block.steps[0], state)} large={true} />
      {block.together ? (
        <fieldset className="rw-together">
          <legend className="rw-label">Together</legend>
          <div className="rw-across">{markers}</div>
        </fieldset>
      ) : (
        markers
      )}
    </div>
  );
}

/** The most rows the runway has when it is drawn across the page: more than these run down it. */
const mostAcross = 7;

/** Picture is the pipeline as a runway, drawn from its parsed definition: threshold stripes at the start, a dashed centerline, each step
 * beside its light, steps that run together side by side, a hold (an approval or a gate from the project) as a bar across the pavement,
 * and lift-off at the end. Nothing about where a thing goes is written down by hand. In a run the pavement is lit up to the last step that
 * passed. A file is drawn down the page; `across` draws a run of a few rows across it. With editing, markers can be dragged to another
 * place or onto another marker to run together with it, and a "+" between steps adds one. */
export function Picture({
  definition,
  selected = null,
  isNew = () => false,
  results,
  onSelect,
  editing,
  focal = true,
  across = false,
  start,
  number,
}: {
  /** The number painted on the threshold: the latest run's. */
  readonly number?: number;
  readonly focal?: boolean;
  readonly across?: boolean;
  /** What the first line says in place of what starts the pipeline: a run says what it ran at. */
  readonly start?: ReactNode;
  readonly definition: Definition;
  readonly selected?: StepRef | null;
  readonly isNew?: (s: Step) => boolean;
  readonly results?: readonly StepResult[];
  readonly onSelect?: (ref: StepRef) => void;
  readonly editing?: Editing;
}) {
  const shared: Shared = { selected, isNew, results, onSelect, editing };
  const { blocks } = definition;
  const states = blocks.map((_, i) => rowState(results, i));
  const ids = uniqueIds(blocks.map((b) => b.steps.map((s) => s.name).join("|")));
  const all = states.lastIndexOf("ok") === blocks.length - 1;
  return (
    <Runway
      size={across && blocks.length <= mostAcross ? "medium" : "large"}
      label={`Runway of ${definition.name}`}
      focal={focal}
      all={all && results !== undefined}
    >
      <span className={results === undefined ? "rw-threshold" : "rw-threshold lit"} aria-hidden="true" />
      <p className="rw-start">
        {number === undefined ? null : (
          <span className="rw-number">
            <span className="visually-hidden">Latest run </span>
            {number}
          </span>
        )}
        {start ??
          (definition.starts.length === 0
            ? "Starts when asked"
            : `Starts on ${definition.starts.join(", ").replaceAll("_", " ")}`)}
      </p>
      {blocks.map((b, i) => (
        <Fragment key={ids[i]}>
          <Gap at={i} lit={i === 0 ? states[0] !== "" : states[i - 1] === "ok"} editing={editing} />
          <Row block={b} index={i} state={states[i] ?? ""} shared={shared} />
        </Fragment>
      ))}
      <Gap at={blocks.length} lit={all} editing={editing} />
      {editing === undefined ? null : (
        <div className="rw-add">
          <span className="rw-line" aria-hidden="true" />
          <Button onClick={() => editing.onAdd({ before: blocks.length })}>Add a step</Button>
        </div>
      )}
      <p className="rw-end">Lift-off</p>
    </Runway>
  );
}
