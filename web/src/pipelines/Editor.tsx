import { type ReactNode, useEffect, useRef, useState } from "react";
import { useQuery } from "../app/router.ts";
import { useMayChange } from "../app/viewer.ts";
import { Button } from "../kit/Button.tsx";
import { Card } from "../kit/Card.tsx";
import { warnBeforeLeaving } from "../kit/Link.tsx";
import { Split, Stack } from "../kit/layout.tsx";
import { Chips } from "./Chips.tsx";
import { type Definition, type Located, type StepRef, stepAt } from "./definition.ts";
import { FileActions } from "./FileActions.tsx";
import { FileEditor } from "./FileEditor.tsx";
import {
  addStep,
  defaultPlaceOf,
  moveBefore,
  moveBy,
  moveTogether,
  type Outline,
  outlineOf,
  removeStep,
  renameStep,
  type StepText,
  setField,
  setStation,
  stepName,
} from "./outline.ts";
import { Picture, type Place } from "./Picture.tsx";
import { readRunway, tooLong } from "./runway.ts";
import { type FileAt, SaveBar, type SaveTarget } from "./SaveBar.tsx";
import { type StepEdits, StepPanel } from "./StepPanel.tsx";
import { useChecked, type Validate } from "./useChecked.ts";
import { useHistory } from "./useHistory.ts";
import "./editor.surface.css";

type View = "runway" | "file" | "both";
const views: readonly { readonly id: View; readonly label: string }[] = [
  { id: "runway", label: "Runway" },
  { id: "file", label: "File" },
  { id: "both", label: "Both" },
];

function ViewToggle({ view, onView }: { readonly view: View; readonly onView: (v: View) => void }) {
  return (
    <fieldset className="filter-tabs">
      <legend className="visually-hidden">How to show the definition</legend>
      {views.map((v) => (
        <button
          key={v.id}
          type="button"
          aria-pressed={view === v.id}
          className={view === v.id ? "on" : undefined}
          onClick={() => onView(v.id)}
        >
          {v.label}
        </button>
      ))}
    </fieldset>
  );
}

/** The name of the step a place in the runway holds. */
const nameAt = (d: Definition, ref: StepRef): string => stepAt(d, ref)?.name ?? "";

function refOf(d: Definition, name: string | null): StepRef | null {
  for (const [block, b] of d.blocks.entries()) {
    const sub = b.steps.findIndex((s) => s.name === name);
    if (sub !== -1) {
      return b.together ? { block, sub } : { block };
    }
  }
  return null;
}

/** A name no step of the file has yet. */
function freshName(outline: Outline): string {
  const taken = new Set(outline.steps.map((s) => s.name));
  let n = 1;
  let name = "new-step";
  while (taken.has(name)) {
    n += 1;
    name = `new-step-${n}`;
  }
  return name;
}

const cannot =
  "That change cannot be made from here: the file would no longer read, as when a step would wait for one below it. Make it in the file.";

type Made = (next: string | null, keep?: string | null, key?: string) => string | null;

/** editsOf is what the panel and the chips do to the chosen step, each as a change to the file's lines. */
function editsOf(
  text: string,
  step: StepText,
  outline: Outline,
  made: Made,
  close: () => void,
  showInFile: () => void,
  removed: () => void,
): StepEdits {
  const { name } = step;
  const before = outline.steps[outline.steps.indexOf(step) - 1]?.name;
  return {
    set: (key, value) => void made(setField(text, name, key, value), name, `${name}.${key}`),
    station: (next) => void made(setStation(text, name, next), name, `${name}.station`),
    rename: (next) => {
      if (!stepName.test(next)) {
        return "Use lower-case letters, digits, hyphens and underscores.";
      }
      return outline.steps.some((s) => s.name === next)
        ? "Another step has that name."
        : made(renameStep(text, name, next), next);
    },
    waitFor: (said) => {
      const names = said
        .split(",")
        .map((n) => n.trim())
        .filter((n) => n !== "");
      const unknown = names.find((n) => n === name || !outline.steps.some((s) => s.name === n));
      return unknown === undefined
        ? made(setField(text, name, "needs", names), name)
        : `${unknown} is not another step of this file.`;
    },
    move: (delta) => void made(moveBy(text, name, delta), name),
    together: () => {
      if (step.together) {
        // Out of its parallel block: past the block's last step.
        const later = outline.steps.slice(outline.steps.indexOf(step) + 1).find((s) => !s.together);
        void made(moveBefore(text, name, later?.name ?? null), name);
      } else {
        void made(before === undefined ? null : moveTogether(text, name, before), name);
      }
    },
    remove: () => {
      if (made(removeStep(text, name), null) === null) {
        removed();
      }
    },
    showInFile,
    close,
  };
}

/** canvasEdits is what dragging and the plus on the runway do. */
function canvasEdits(text: string, outline: Outline, definition: Definition, made: Made) {
  const first = (block: number): string | null =>
    block < definition.blocks.length ? nameAt(definition, { block }) : null;
  return {
    onMove: (from: StepRef, to: Place) => {
      const name = nameAt(definition, from);
      const next =
        "before" in to ? moveBefore(text, name, first(to.before)) : moveTogether(text, name, first(to.into) ?? "");
      void made(next, name);
    },
    onAdd: (to: Place) => {
      const at = "before" in to ? to.before : to.into;
      const name = freshName(outline);
      const like =
        defaultPlaceOf(text) === "" ? outline.steps.find((s) => s.image !== "" || s.container !== "") : undefined;
      const needs = definition.blocks[at - 1]?.steps.map((s) => s.name) ?? [];
      void made(
        addStep(
          text,
          { name, image: like?.image ?? "", container: like?.container ?? "", run: "make", needs },
          first(at),
        ),
        name,
      );
    },
  };
}

/** The last reading of the file that could be drawn, and why the text as it stands cannot be, when it cannot. */
function useDrawn(text: string, fallback: string) {
  const long = tooLong(new TextEncoder().encode(text).length);
  const read = long === null ? readRunway(text, fallback) : ({ ok: false, message: long } as const);
  const last = useRef<Definition | null>(null);
  if (read.ok) {
    last.current = read.definition;
  }
  return { definition: last.current, refused: read.ok ? null : read.message, long: long !== null };
}

/** How the definition is shown. It is kept in the address, so that the editor drawn again after a save shows it the same way. */
function useView(asked: string | null): readonly [View, (v: View) => void] {
  const [view, setView] = useState<View>(views.find((v) => v.id === asked)?.id ?? "runway");
  const show = (v: View) => {
    setView(v);
    const query = new URLSearchParams(window.location.search);
    query.set("view", v);
    window.history.replaceState(null, "", `${window.location.pathname}?${query.toString()}`);
  };
  return [view, show];
}

function useLeaveWarning(dirty: boolean) {
  useEffect(() => {
    // Changes that are not saved are not lost by a stray click or a closed tab.
    warnBeforeLeaving(dirty ? "You have changes that are not saved. Leave this page and lose them?" : null);
    const before = (e: BeforeUnloadEvent) => {
      if (dirty) {
        e.preventDefault();
      }
    };
    window.addEventListener("beforeunload", before);
    return () => {
      window.removeEventListener("beforeunload", before);
      warnBeforeLeaving(null);
    };
  }, [dirty]);
}

/** useHistoryKeys hears Ctrl Z, Shift Ctrl Z and Ctrl Y (Command on a Mac) wherever the focus is inside the editor. */
function useHistoryKeys(undo: () => void, redo: () => void) {
  const frame = useRef<HTMLElement>(null);
  useEffect(() => {
    const el = frame.current;
    const keys = (e: KeyboardEvent) => {
      const mod = e.ctrlKey || e.metaKey;
      const k = e.key.toLowerCase();
      if (mod && (k === "z" || k === "y")) {
        e.preventDefault();
        if (k === "y" || e.shiftKey) {
          redo();
        } else {
          undo();
        }
      }
    };
    el?.addEventListener("keydown", keys);
    return () => el?.removeEventListener("keydown", keys);
  }, [undo, redo]);
  return frame;
}

type Problem = Located & { readonly path: string };

/** The problems to show for the text as it stands: the server's, and, when it names none, why the runway cannot be drawn. */
function problemsOf(checked: ReturnType<typeof useChecked>, refused: string | null): readonly Problem[] {
  const server =
    checked.state === "done"
      ? checked.answer.problems.map((p) => ({
          line: p.line ?? 0,
          path: p.path ?? "",
          message: [p.message, p.suggestion].filter((w) => w !== undefined && w !== "").join(" "),
        }))
      : [];
  if (server.length > 0 || refused === null) {
    return server;
  }
  const line = Number(/^line (\d+)/.exec(refused)?.[1] ?? 0);
  return [{ line, path: "", message: `The runway cannot show this file: ${refused}.` }];
}

function Problems({ problems, failed }: { readonly problems: readonly Problem[]; readonly failed: boolean }) {
  return (
    <>
      {failed ? (
        <p className="muted" role="status">
          The server could not be asked to check the file just now.
        </p>
      ) : null}
      {problems.length === 0 ? null : (
        <ul className="file-errors" aria-label="Problems in the file">
          {problems.map((e) => (
            <li key={`${e.line}:${e.path}:${e.message}`}>{e.line > 0 ? `Line ${e.line}: ${e.message}` : e.message}</li>
          ))}
        </ul>
      )}
    </>
  );
}

/** What the runway and the file share: the text, the step chosen, and how a change is made. */
type Shared = {
  readonly fallbackPlace: string;
  readonly text: string;
  readonly outline: Outline | null;
  readonly step: StepText | undefined;
  readonly edits: StepEdits | null;
  readonly panel: ReactNode;
};

function Runway({
  definition,
  before,
  outline,
  text,
  selected,
  editable,
  refused,
  number,
  clones,
  made,
  onSelect,
}: {
  readonly definition: Definition;
  readonly before: Outline | null;
  readonly outline: Outline | null;
  readonly text: string;
  readonly selected: string | null;
  readonly editable: boolean;
  readonly refused: boolean;
  readonly number: number | undefined;
  readonly clones: boolean;
  readonly made: Made;
  readonly onSelect: (name: string) => void;
}) {
  const wasNames = new Set(before?.steps.map((s) => s.name));
  const editing = editable && outline !== null && !refused ? canvasEdits(text, outline, definition, made) : undefined;
  return (
    <Stack>
      <Picture
        definition={definition}
        selected={refOf(definition, selected)}
        isNew={(s) => before !== null && !wasNames.has(s.name)}
        onSelect={(r) => onSelect(nameAt(definition, r))}
        {...(number === undefined ? {} : { number })}
        {...(editing === undefined ? {} : { editing })}
      />
      {clones ? <p className="muted">Your code is fetched before the first step.</p> : null}
      {refused ? (
        <p className="muted" role="note">
          This runway is the last one that could be drawn. The file as it stands is in File.
        </p>
      ) : null}
    </Stack>
  );
}

function FileSide({
  shared: { fallbackPlace, text, outline, step, edits, panel },
  saved,
  problems,
  reveal,
  readOnly,
  onType,
  onStep,
}: {
  readonly shared: Shared;
  readonly saved: string;
  readonly problems: readonly Problem[];
  readonly reveal: number;
  readonly readOnly: boolean;
  readonly onType: (text: string) => void;
  readonly onStep: (name: string) => void;
}) {
  const [more, setMore] = useState(false);
  return (
    <Stack>
      {step === undefined || edits === null ? null : (
        <>
          <Chips
            step={step}
            fallbackPlace={fallbackPlace}
            onChange={edits.set}
            more={more}
            onMore={() => setMore(!more)}
          />
          {more ? panel : null}
        </>
      )}
      <details className="help">
        <summary>Keyboard</summary>
        <p>Tab indents. Escape, then Tab, leaves the box. Ctrl Z undoes the last change, wherever it was made.</p>
      </details>
      <FileEditor
        value={text}
        saved={saved}
        errors={problems}
        highlight={step?.span ?? null}
        reveal={reveal}
        onChange={onType}
        onCaret={(line) => {
          const on = outline?.steps.find((s) => line >= s.span.start && line <= s.span.end);
          if (on !== undefined) {
            onStep(on.name);
          }
        }}
        readOnly={readOnly}
      />
    </Stack>
  );
}

/** The runway, the file, or both. A file that cannot be drawn is shown as text, whichever view is asked for. */
function Views({
  view,
  picture,
  file,
  panel,
  refused,
  editable,
}: {
  readonly view: View;
  readonly picture: ReactNode;
  readonly file: ReactNode;
  readonly panel: ReactNode;
  readonly refused: boolean;
  readonly editable: boolean;
}) {
  const runwayShown = view !== "file" && picture !== null;
  const fileShown = view !== "runway" || picture === null || refused;
  if (!fileShown) {
    return (
      <Split ratio="2:1">
        {picture}
        {panel ?? (
          <Card title="Step options" weight="quiet">
            <p className="muted">
              {editable ? "Select a step on the runway to change its options here." : "You can read this pipeline."}
            </p>
          </Card>
        )}
      </Split>
    );
  }
  return (
    <Split ratio="1:1" single={!runwayShown}>
      {runwayShown ? picture : null}
      {file}
    </Split>
  );
}

function TopBar({
  view,
  onView,
  history,
  path,
  said,
}: {
  readonly view: View;
  readonly onView: (v: View) => void;
  readonly history: ReturnType<typeof useHistory>;
  readonly path: string;
  readonly said: string | null;
}) {
  return (
    <>
      <div className="editor-top">
        <ViewToggle view={view} onView={onView} />
        <span className="editor-undo">
          <Button kind="quiet" onClick={history.undo} disabled={!history.canUndo}>
            Undo
          </Button>
          <Button kind="quiet" onClick={history.redo} disabled={!history.canRedo}>
            Redo
          </Button>
        </span>
        <FileActions path={path} text={history.text} />
      </div>
      {said === null ? null : (
        <p className="file-errors" role="status">
          {said}
        </p>
      )}
    </>
  );
}

export type EditorProps = {
  /** The pipeline's name, and where its file is. */
  readonly name: string;
  readonly at: FileAt;
  readonly initial: string;
  readonly fallback: string;
  readonly validate: Validate;
  /** The number painted on the runway: the latest run's. */
  readonly number?: number | undefined;
  /** Hears the text as it stands. */
  readonly onText?: ((text: string) => void) | undefined;
  /** Commits the file. Without it nothing on the page saves. */
  readonly save?: SaveTarget | undefined;
  /** Why this file cannot be saved from the page, where a person would expect to. */
  readonly noSave?: string | undefined;
  /** Hears whether there are changes that are not saved. */
  readonly onUnsaved?: ((unsaved: boolean) => void) | undefined;
};

/** Editor is the definition of one pipeline, as a runway, as the file, or as both at once. The file's text is the one thing edited: the
 * runway, a chip, the panel and the file itself each change its lines in place, so comments and order stay as written, and every other
 * view reads it again. A file the runway cannot show keeps the last runway it could, and is edited as text, with the line and why.
 * The server checks each text. One history serves them all: Ctrl Z undoes the last change wherever it was made. */
export function Editor({
  name,
  at,
  initial,
  fallback,
  validate,
  number,
  save,
  noSave,
  onText,
  onUnsaved,
}: EditorProps) {
  const asked = useQuery().get("view");
  const [view, setView] = useView(asked);
  const history = useHistory(initial);
  const { text } = history;
  const [saved, setSaved] = useState(initial);
  const [selected, setSelected] = useState<string | null>(null);
  // Counts the steps a person chose, so the panel starts fresh for another step and stays, with its focus, when this one moves or is renamed.
  const [choice, setChoice] = useState(0);
  const pick = (name: string) => {
    if (name !== selected) {
      setChoice((n) => n + 1);
    }
    setSelected(name);
  };
  const [reveal, setReveal] = useState(0);
  const [said, setSaid] = useState<string | null>(null);
  const may = useMayChange();
  const frame = useHistoryKeys(history.undo, history.redo);
  const dirty = text !== saved;
  useLeaveWarning(dirty);
  useEffect(() => onText?.(text), [onText, text]);
  useEffect(() => {
    onUnsaved?.(dirty);
    return () => onUnsaved?.(false);
  }, [onUnsaved, dirty]);

  const checked = useChecked(validate, text);
  const drawn = useDrawn(text, fallback);
  const outline = outlineOf(text);
  const before = outlineOf(saved);
  const problems = problemsOf(checked, drawn.refused);
  const step = outline?.steps.find((s) => s.name === selected);
  const fallbackPlace = defaultPlaceOf(text);
  const editable = may && !drawn.long;

  const made: Made = (next, keep, key) => {
    setSaid(next === null ? cannot : null);
    if (next === null) {
      return cannot;
    }
    history.commit(next, key);
    if (keep !== undefined) {
      setSelected(keep);
    }
    return null;
  };
  const chosen = editable && step !== undefined && outline !== null ? { step, outline } : null;
  const edits =
    chosen === null
      ? null
      : editsOf(
          text,
          chosen.step,
          chosen.outline,
          made,
          () => setSelected(null),
          () => setView("both"),
          () => {
            setSelected(null);
            // The button that was pressed is gone with its step: the cursor goes where the step can be brought back.
            requestAnimationFrame(() =>
              frame.current?.querySelector<HTMLButtonElement>(".editor-undo button")?.focus(),
            );
          },
        );
  const panel =
    chosen === null || edits === null ? null : (
      <StepPanel
        key={choice}
        step={chosen.step}
        list={chosen.outline.list}
        fallbackPlace={fallbackPlace}
        images={[...new Set(chosen.outline.steps.map((s) => s.image).filter((i) => i !== ""))]}
        problems={problems
          .filter((p) => p.line >= chosen.step.span.start && p.line <= chosen.step.span.end)
          .map((p) => p.message)}
        edits={edits}
      />
    );
  const refused = drawn.refused !== null;
  const picture =
    drawn.definition === null ? null : (
      <Runway
        definition={drawn.definition}
        before={before}
        outline={outline}
        text={text}
        selected={selected}
        editable={editable}
        refused={refused}
        number={number}
        clones={checked.state === "done" && checked.answer.graph?.steps.some((s) => s.kind === "checkout") === true}
        made={made}
        onSelect={(n) => {
          pick(n);
          setReveal(reveal + 1);
        }}
      />
    );

  return (
    <section className="editor" aria-label="Definition" ref={frame}>
      <TopBar view={view} onView={setView} history={history} path={at.path} said={said} />
      <Problems problems={problems} failed={checked.state === "failed"} />
      <Views
        view={view}
        picture={picture}
        panel={panel}
        refused={refused}
        editable={editable}
        file={
          <FileSide
            shared={{ fallbackPlace, text, outline, step, edits, panel }}
            saved={saved}
            problems={problems}
            reveal={reveal}
            readOnly={!editable}
            onType={(v) => {
              setSaid(null);
              history.commit(v, "typing");
            }}
            onStep={pick}
          />
        }
      />
      {noSave === undefined ? null : <p className="muted">{noSave}</p>}
      {dirty ? (
        <SaveBar
          name={name}
          at={at}
          saved={saved}
          text={text}
          before={before}
          after={outline}
          save={save}
          refused={checked.state === "done" && !checked.answer.valid}
          onSaved={setSaved}
          onDiscard={() => {
            history.reset(saved);
            setSelected(null);
          }}
        />
      ) : null}
    </section>
  );
}
