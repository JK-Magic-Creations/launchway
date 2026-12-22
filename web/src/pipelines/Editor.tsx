import { type ReactNode, useEffect, useRef, useState } from "react";
import { useQuery } from "../app/router.ts";
import { useMayChange } from "../app/viewer.ts";
import { Button } from "../kit/Button.tsx";
import { Card } from "../kit/Card.tsx";
import { Dialog } from "../kit/Dialog.tsx";
import { warnBeforeLeaving } from "../kit/Link.tsx";
import { Split, Stack } from "../kit/layout.tsx";
import { Notice } from "../kit/Notice.tsx";
import { SelectField } from "../kit/SelectField.tsx";
import { TextField } from "../kit/TextField.tsx";
import { Chips } from "./Chips.tsx";
import {
  type Definition,
  type Located,
  parseDefinition,
  type Span,
  type Step,
  type StepKind,
  type StepRef,
  stepAt,
} from "./definition.ts";
import { addStep, moveBy, moveStep, type Place, removeStep, setOption } from "./edit.ts";
import { FileEditor } from "./FileEditor.tsx";
import { Picture } from "./Picture.tsx";
import { lineDiff, review } from "./review.ts";
import { StepPanel } from "./StepPanel.tsx";
import { schemas } from "./schema.ts";
import { useDefinitionText } from "./useDefinitionText.ts";
import "./editor.surface.css";

type View = "runway" | "file" | "both";
const views: readonly { readonly id: View; readonly label: string }[] = [
  { id: "runway", label: "Runway" },
  { id: "file", label: "File" },
  { id: "both", label: "Both" },
];

function ChangeView({
  before,
  after,
  saved,
  text,
}: {
  readonly before: Definition;
  readonly after: Definition;
  readonly saved: string;
  readonly text: string;
}) {
  const r = review(before, after);
  const lines = lineDiff(saved, text)
    .map((l, n) => ({ ...l, id: `diff-${n}` }))
    .filter((l) => l.kind !== "same");
  return (
    <section aria-label="The change">
      <Stack>
        {r.flags.length === 0 ? null : (
          <ul className="flags" aria-label="Look at these first">
            {r.flags.map((f) => (
              <li key={f.id}>{f.words}</li>
            ))}
          </ul>
        )}
        <ul className="change-list">
          {r.changes.map((c) => (
            <li key={c}>{c}</li>
          ))}
        </ul>
        <section aria-label="The change in the file">
          <pre className="file-view">
            {lines.map((l) => (
              <span key={l.id} className={l.kind === "add" ? "line add" : "line del"}>
                {l.kind === "add" ? "+ " : "- "}
                {l.text}
                {"\n"}
              </span>
            ))}
          </pre>
        </section>
      </Stack>
    </section>
  );
}

function Commit({
  name,
  onCommit,
  onClose,
}: {
  readonly name: string;
  readonly onCommit: () => void;
  readonly onClose: () => void;
}) {
  const [branch, setBranch] = useState("pipeline-change");
  const [message, setMessage] = useState(`${name}: change the pipeline`);
  return (
    <Dialog title="Commit the change" onClose={onClose}>
      <SelectField
        label="Branch"
        value={branch}
        onChange={setBranch}
        choices={[
          { value: "pipeline-change", label: "A new branch, with a pull request (main is protected)" },
          { value: "main", label: "main" },
        ]}
        hint="main is protected: a change to it goes through a pull request."
      />
      <TextField label="Message" value={message} onChange={setMessage} maxLength={120} />
      <div className="actions">
        <Button kind="primary" onClick={onCommit} disabled={message.trim() === ""}>
          Commit
        </Button>
        <Button onClick={onClose}>Cancel</Button>
      </div>
    </Dialog>
  );
}

function SaveBar({
  before,
  after,
  seeing,
  onSee,
  onDiscard,
  onCommit,
  blocked,
}: {
  readonly blocked: boolean;
  readonly before: Definition;
  readonly after: Definition;
  readonly seeing: boolean;
  readonly onSee: () => void;
  readonly onDiscard: () => void;
  readonly onCommit: () => void;
}) {
  const changes = review(before, after).changes;
  const summary = changes.slice(0, 2).join(", ") + (changes.length > 2 ? `, and ${changes.length - 2} more` : "");
  return (
    <section className="savebar" aria-label="Unsaved changes">
      <strong>
        {changes.length === 0 ? "Changed" : `${changes.length} ${changes.length === 1 ? "change" : "changes"}`}
      </strong>
      <span className="savebar-summary">{summary}</span>
      <span className="savebar-end">
        <Button onClick={onSee} expanded={seeing}>
          See the change
        </Button>
        <Button kind="quiet" onClick={onDiscard}>
          Discard
        </Button>
        <Button kind="primary" onClick={onCommit} disabled={blocked}>
          Commit…
        </Button>
      </span>
    </section>
  );
}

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

/** where finds the same step again after a move: the first step with its name. */
function again(text: string, name: string): StepRef | null {
  const parsed = parseDefinition(text);
  return parsed.ok
    ? (parsed.spans.map((s) => s.ref).find((r) => stepAt(parsed.definition, r)?.name === name) ?? null)
    : null;
}

type Ok = Extract<ReturnType<typeof parseDefinition>, { ok: true }>;

/** What changes the file, wherever the change is made: the runway, a chip, the panel or the keyboard. Each makes the new text and hands
 * it over; the one history, the draft in the file and the picture all follow. */
type Change = (next: string, key?: string, keep?: string) => void;

function Inspector({
  step,
  selected,
  text,
  change,
  view,
  onClose,
  onShowInFile,
}: {
  readonly step: Step;
  readonly selected: StepRef;
  readonly text: string;
  readonly change: Change;
  readonly view: View;
  readonly onClose: () => void;
  readonly onShowInFile: () => void;
}) {
  const [more, setMore] = useState(false);
  const blocks = parseDefinition(text);
  const count = blocks.ok ? blocks.definition.blocks.length : 0;
  const set = (k: string, v: string | number | boolean | undefined) =>
    change(setOption(text, selected, k, v), `${selected.block}.${selected.sub}.${k}`);
  const panel = (
    <StepPanel
      step={step}
      canUp={selected.block > 0 || selected.sub !== undefined}
      canDown={selected.block < count - 1 || selected.sub !== undefined}
      canTogether={selected.sub === undefined && selected.block > 0}
      onChange={set}
      onMove={(d) => change(moveBy(text, selected, d, count), "", step.name)}
      onTogether={() => change(moveStep(text, selected, { into: selected.block - 1 }), "", step.name)}
      onRemove={() => change(removeStep(text, selected))}
      onShowInFile={onShowInFile}
      onClose={onClose}
    />
  );
  if (view === "runway") {
    return panel;
  }
  return (
    <>
      <Chips step={step} onChange={set} onMore={() => setMore(!more)} />
      {more ? panel : null}
    </>
  );
}

function RunwayArea({
  parsed,
  text,
  change,
  selected,
  onSelect,
  wasNames,
  view,
  onClose,
  onShowInFile,
}: {
  readonly onShowInFile: () => void;
  readonly parsed: Ok;
  readonly text: string;
  readonly change: Change;
  readonly selected: StepRef | null;
  readonly onSelect: (r: StepRef) => void;
  readonly wasNames: ReadonlySet<string>;
  readonly view: View;
  readonly onClose: () => void;
}) {
  const def = parsed.definition;
  const step = selected === null ? undefined : stepAt(def, selected);
  const may = useMayChange();
  const editing = may
    ? {
        onMove: (from: StepRef, to: Place) => change(moveStep(text, from, to)),
        onAdd: (kind: StepKind, to: Place) => {
          const s = schemas[kind];
          change(addStep(text, { name: s.defaultName, kind, options: s.defaults }, to), "", s.defaultName);
        },
      }
    : undefined;
  const picture = (
    <Picture
      definition={def}
      selected={selected}
      isNew={(s) => !wasNames.has(s.name)}
      onSelect={onSelect}
      {...(editing === undefined ? {} : { editing })}
    />
  );
  const inspecting = may && view === "runway" && step !== undefined && selected !== null;
  const side = inspecting ? (
    <Inspector
      step={step}
      selected={selected}
      text={text}
      change={change}
      view={view}
      onClose={onClose}
      onShowInFile={onShowInFile}
    />
  ) : view === "runway" ? (
    <Card title="Step options" weight="quiet">
      <p className="muted">Select a step on the runway to change its options here.</p>
    </Card>
  ) : null;
  return (
    <Split ratio="2:1" single={side === null}>
      {picture}
      {side}
    </Split>
  );
}

function spanFor(parsed: Ok | null, ref: StepRef | null): Span | null {
  if (parsed === null || ref === null) {
    return null;
  }
  return parsed.spans.find((s) => s.ref.block === ref.block && s.ref.sub === ref.sub)?.span ?? null;
}

function ErrorList({ errors }: { readonly errors: readonly Located[] }) {
  const keyed = errors.map((e, n) => ({ ...e, id: `error-${n}` }));
  return (
    <ul className="file-errors" aria-label="Problems in the file">
      {keyed.map((e) => (
        <li key={e.id}>{e.line > 0 ? `Line ${e.line}: ${e.message}` : e.message}</li>
      ))}
    </ul>
  );
}

/** Editor is the definition of one pipeline, as a runway, as the file, or as both at once. The file's text is the one thing edited: the
 * runway, a chip, the panel and the file itself each make a change to it, in place so its comments and layout stay as written, and every
 * other view reads it again. Typing is read again a moment after you stop, and a file that cannot be read keeps the last runway it
 * could. One history serves them all: Ctrl Z undoes the last change wherever it was made. */
type Doc = ReturnType<typeof useDefinitionText>;

function FileSide({
  doc,
  saved,
  highlight,
  reveal,
  onCaret,
  inspector,
}: {
  readonly doc: Doc;
  readonly saved: string;
  readonly highlight: Span | null;
  readonly reveal: number;
  readonly onCaret: (line: number) => void;
  readonly inspector: ReactNode;
}) {
  const may = useMayChange();
  return (
    <Stack>
      {inspector}
      <FileEditor
        value={doc.draft}
        saved={saved}
        errors={doc.errors}
        highlight={highlight}
        reveal={reveal}
        onChange={doc.type}
        onCaret={onCaret}
        readOnly={!may}
      />
      <p className="hint">
        Tab indents. Escape, then Tab, leaves the box. Ctrl Z undoes the last change, wherever it was made.
      </p>
    </Stack>
  );
}

/** Foot is what stands under the editor while there is something to commit: the unsaved-changes bar, the change itself, and the dialog
 * that commits it. */
function Foot({
  name,
  doc,
  saved,
  dirty,
  before,
  after,
  onSaved,
  onDiscard,
}: {
  readonly name: string;
  readonly doc: Doc;
  readonly saved: string;
  readonly dirty: boolean;
  readonly before: Definition | null;
  readonly after: Definition | null;
  readonly onSaved: (text: string) => void;
  readonly onDiscard: () => void;
}) {
  const [seeing, setSeeing] = useState(false);
  const [committing, setCommitting] = useState(false);
  const readable = dirty && before !== null && after !== null;
  return (
    <>
      {readable ? (
        <SaveBar
          before={before}
          after={after}
          seeing={seeing}
          blocked={doc.errors.length > 0}
          onSee={() => setSeeing(!seeing)}
          onDiscard={() => {
            doc.reset(saved);
            onDiscard();
          }}
          onCommit={() => setCommitting(true)}
        />
      ) : null}
      {readable && seeing ? <ChangeView before={before} after={after} saved={saved} text={doc.text} /> : null}
      {committing ? (
        <Commit
          name={name}
          onClose={() => setCommitting(false)}
          onCommit={() => {
            onSaved(doc.text);
            setCommitting(false);
            setSeeing(false);
          }}
        />
      ) : null}
    </>
  );
}

/** Workspace is the runway, the file or both side by side, each reading the one text and each able to change it. */
function Workspace({
  view,
  doc,
  saved,
  parsed,
  selected,
  reveal,
  wasNames,
  change,
  onSelect,
  onCaret,
  onClose,
  onView,
}: {
  readonly view: View;
  readonly doc: Doc;
  readonly saved: string;
  readonly parsed: ReturnType<typeof parseDefinition>;
  readonly selected: StepRef | null;
  readonly reveal: number;
  readonly wasNames: ReadonlySet<string>;
  readonly change: Change;
  readonly onSelect: (r: StepRef) => void;
  readonly onCaret: (line: number) => void;
  readonly onClose: () => void;
  readonly onView: (v: View) => void;
}) {
  const step = parsed.ok && selected !== null ? stepAt(parsed.definition, selected) : undefined;
  const showRunway = view !== "file" && parsed.ok;
  const inspector =
    view !== "runway" && step !== undefined && selected !== null ? (
      <Inspector
        step={step}
        selected={selected}
        text={doc.text}
        change={change}
        view={view}
        onClose={onClose}
        onShowInFile={() => onView("both")}
      />
    ) : null;
  const runwayArea =
    parsed.ok && showRunway ? (
      <RunwayArea
        parsed={parsed}
        text={doc.text}
        change={change}
        selected={selected}
        onSelect={onSelect}
        wasNames={wasNames}
        view={view}
        onClose={onClose}
        onShowInFile={() => onView("both")}
      />
    ) : null;
  const fileArea =
    view !== "runway" || !parsed.ok ? (
      <FileSide
        doc={doc}
        saved={saved}
        highlight={spanFor(parsed.ok ? parsed : null, selected)}
        reveal={reveal}
        onCaret={onCaret}
        inspector={inspector}
      />
    ) : null;
  return (
    <Split ratio="1:1" single={runwayArea === null || fileArea === null}>
      {runwayArea}
      {fileArea}
    </Split>
  );
}

function useLeaveWarning(dirty: boolean) {
  useEffect(() => {
    // Changes that are not committed are not lost by a stray click or a closed tab.
    warnBeforeLeaving(dirty ? "You have changes that are not committed. Leave this page and lose them?" : null);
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

/** Editor is the definition of one pipeline, as a runway, as the file, or as both at once. The file's text is the one thing edited: the
 * runway, a chip, the panel and the file itself each make a change to it, in place so its comments and layout stay as written, and every
 * other view reads it again. Typing is read again a moment after you stop, and a file that cannot be read keeps the last runway it
 * could. One history serves them all: Ctrl Z undoes the last change wherever it was made. */
function DefinitionEditor({
  name,
  saved: initial,
  onSave,
}: {
  readonly name: string;
  readonly saved: string;
  readonly onSave: (text: string) => void;
}) {
  const asked = useQuery().get("view");
  const [view, setView] = useState<View>(views.find((v) => v.id === asked)?.id ?? "runway");
  const [saved, setSaved] = useState(initial);
  const doc = useDefinitionText(initial);
  const [selected, setSelected] = useState<StepRef | null>(null);
  const [reveal, setReveal] = useState(0);
  const [notice, setNotice] = useState<string | null>(null);
  const frame = useHistoryKeys(doc.undo, doc.redo);
  const parsed = parseDefinition(doc.text);
  const base = parseDefinition(saved);
  const dirty = doc.text !== saved || doc.draft !== saved;
  useLeaveWarning(dirty);

  const change: Change = (next, key, keep) => {
    doc.change(next, key);
    setSelected(keep === undefined ? selected : again(next, keep));
  };
  const caret = (line: number) => {
    const at = parsed.ok ? parsed.spans.find((s) => line >= s.span.start && line <= s.span.end)?.ref : undefined;
    if (at !== undefined && (selected === null || at.block !== selected.block || at.sub !== selected.sub)) {
      setSelected(at);
    }
  };
  const wasNames = new Set(base.ok ? base.definition.blocks.flatMap((b) => b.steps.map((s) => s.name)) : []);
  return (
    <section className="editor" aria-label="Definition" ref={frame}>
      <div className="editor-top">
        <ViewToggle view={view} onView={setView} />
        <span className="editor-undo">
          <Button kind="quiet" onClick={doc.undo} disabled={!doc.canUndo}>
            Undo
          </Button>
          <Button kind="quiet" onClick={doc.redo} disabled={!doc.canRedo}>
            Redo
          </Button>
        </span>
      </div>
      {notice === null ? null : (
        <Notice tone="ok" onDismiss={() => setNotice(null)}>
          {notice}
        </Notice>
      )}
      {doc.errors.length === 0 ? null : <ErrorList errors={doc.errors} />}
      <Workspace
        view={view}
        doc={doc}
        saved={saved}
        parsed={parsed}
        selected={selected}
        reveal={reveal}
        wasNames={wasNames}
        change={change}
        onSelect={(r) => {
          setSelected(r);
          setReveal(reveal + 1);
        }}
        onCaret={caret}
        onClose={() => setSelected(null)}
        onView={setView}
      />
      <Foot
        name={name}
        doc={doc}
        saved={saved}
        dirty={dirty}
        before={base.ok ? base.definition : null}
        after={parsed.ok ? parsed.definition : null}
        onSaved={(text) => {
          onSave(text);
          setSaved(text);
          setNotice("Saved to the sample repository on this page only: the server cannot write a pipeline's file yet.");
        }}
        onDiscard={() => setSelected(null)}
      />
    </section>
  );
}

/** The most the server reads as a pipeline definition: a larger file is shown as it is, and cannot be changed here. */
const largest = 256 * 1024;

/** Editor opens a definition for editing, unless the file is larger than the server reads: then it is shown read-only, with why. */
export function Editor(props: {
  readonly name: string;
  readonly saved: string;
  readonly onSave: (text: string) => void;
}) {
  if (new TextEncoder().encode(props.saved).length > largest) {
    return (
      <section className="editor" aria-label="Definition">
        <p className="file-errors" role="status">
          This file is larger than 256 KiB, the most the server reads as a pipeline definition. It is shown as it is,
          and cannot be changed here.
        </p>
        <FileEditor
          value={props.saved}
          saved={props.saved}
          errors={[]}
          highlight={null}
          reveal={0}
          readOnly={true}
          onChange={() => undefined}
          onCaret={() => undefined}
        />
      </section>
    );
  }
  return <DefinitionEditor {...props} />;
}
