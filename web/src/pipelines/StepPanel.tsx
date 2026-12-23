import { useState } from "react";
import { Button } from "../kit/Button.tsx";
import { Icon } from "../kit/Icon.tsx";
import { TextAreaField } from "../kit/TextAreaField.tsx";
import { TextField } from "../kit/TextField.tsx";
import type { Key, Station, StepText } from "./outline.ts";
import { RunsOn } from "./RunsOn.tsx";
import { DraftField } from "./StepFields.tsx";
import "./editor.surface.css";

/** What the panel and the chips do to the chosen step. Each gives nothing when the file was changed, else why it was not. */
export type StepEdits = {
  readonly set: (key: Key, value: string | readonly string[]) => void;
  readonly station: (next: Station) => void;
  readonly rename: (next: string) => string | null;
  readonly waitFor: (names: string) => string | null;
  readonly move: (delta: -1 | 1) => void;
  /** Runs together with the step before it, or, when it already runs with others, on its own after them. */
  readonly together: () => void;
  readonly remove: () => void;
  readonly showInFile: () => void;
  readonly close: () => void;
};

function Fixed({ label }: { readonly label: string }) {
  return <p className="panel-note">{label} is written in a form this page does not change. Change it in the file.</p>;
}

function Moves({ step, list, edits }: { readonly step: StepText; readonly list: boolean; readonly edits: StepEdits }) {
  return (
    <fieldset className="panel-moves">
      <legend className="visually-hidden">Move this step</legend>
      {list ? (
        <>
          <Button onClick={() => edits.move(-1)}>Move up</Button>
          <Button onClick={() => edits.move(1)}>Move down</Button>
          <Button onClick={edits.together}>
            {step.together ? "Run on its own" : "Run together with the step before"}
          </Button>
        </>
      ) : null}
      <Button kind="remove" onClick={edits.remove}>
        Remove
      </Button>
    </fieldset>
  );
}

function More({ step, edits }: { readonly step: StepText; readonly edits: StepEdits }) {
  return (
    <>
      {step.fixed.has("description") ? (
        <Fixed label="The description" />
      ) : (
        <TextField
          label="Description"
          value={step.description}
          onChange={(v) => edits.set("description", v)}
          maxLength={200}
          hint="One line saying what the step is for."
        />
      )}
      {step.fixed.has("when") ? (
        <Fixed label="The condition" />
      ) : (
        <TextField
          label="Only when"
          value={step.when}
          onChange={(v) => edits.set("when", v)}
          maxLength={200}
          hint="For example: flight.branch == 'main'"
        />
      )}
      {step.fixed.has("station") ? (
        <Fixed label="Where it runs" />
      ) : (
        <RunsOn station={step.station} onChange={edits.station} />
      )}
      {step.fixed.has("timeout") ? (
        <Fixed label="The time limit" />
      ) : (
        <DraftField
          label="Stop after"
          value={step.timeout}
          onCommit={(v) => {
            edits.set("timeout", v.trim());
            return null;
          }}
          hint="For example: 10m or 2h. One hour when empty."
        />
      )}
      {step.fixed.has("needs") ? (
        <Fixed label="What it waits for" />
      ) : (
        <DraftField
          label="Waits for"
          value={(step.needs ?? []).join(", ")}
          onCommit={edits.waitFor}
          hint="Names of steps, with commas. Empty keeps the file's order."
        />
      )}
    </>
  );
}

function imageHint(applied: string, images: readonly string[]): string {
  if (applied !== "") {
    return `Empty, so it runs in ${applied}.`;
  }
  return images.length === 0 ? "A registry address with a tag." : `Used in this file: ${images.join(", ")}`;
}

/** Where the step runs: the container it names, or the image it runs in. */
function StepPlace({
  step,
  images,
  fallbackPlace,
  edits,
}: {
  readonly step: StepText;
  readonly images: readonly string[];
  readonly fallbackPlace: string;
  readonly edits: StepEdits;
}) {
  if (step.container !== "") {
    return (
      <p className="panel-note">
        It runs in the container {step.container}, which the file describes under containers.
      </p>
    );
  }
  if (step.fixed.has("image")) {
    return <Fixed label="The image" />;
  }
  return (
    <TextField
      label="In which image?"
      value={step.image}
      onChange={(v) => edits.set("image", v)}
      maxLength={300}
      hint={imageHint(step.image === "" ? fallbackPlace : "", images)}
      {...(fallbackPlace === "" ? {} : { placeholder: fallbackPlace })}
    />
  );
}

/** StepPanel opens beside the runway for the step chosen: its name, what it runs and the image it runs in, and More options for the
 * rest. Moving the step with the buttons does what dragging does, for the keyboard. */
export function StepPanel({
  step,
  list,
  images,
  fallbackPlace,
  problems,
  edits,
}: {
  readonly step: StepText;
  /** The file writes its steps as a list, so they have an order to change. */
  readonly list: boolean;
  /** The images the file already uses. */
  readonly images: readonly string[];
  /** What a step that names no image runs in, in words, or "". */
  readonly fallbackPlace: string;
  /** What the server says is wrong with this step. */
  readonly problems: readonly string[];
  readonly edits: StepEdits;
}) {
  const [more, setMore] = useState(false);
  return (
    <aside className="step-panel" aria-label={`Options of ${step.name}`}>
      <div className="panel-head">
        <h3>{step.name}</h3>
        <Button kind="quiet" label="Close the options" onClick={edits.close}>
          <Icon name="cross" />
        </Button>
      </div>
      {problems.map((p) => (
        <p key={p} className="panel-problem">
          {p}
        </p>
      ))}
      {step.oneLine ? (
        <Fixed label="This step" />
      ) : (
        <>
          <DraftField label="Name" value={step.name} onCommit={edits.rename} />
          {step.fixed.has("run") ? (
            <Fixed label="The command" />
          ) : (
            <TextAreaField
              label="What should it run?"
              value={step.run}
              onChange={(v) => edits.set("run", v)}
              rows={3}
              hint="Shell commands, for example: make test"
            />
          )}
          <StepPlace step={step} images={images} fallbackPlace={fallbackPlace} edits={edits} />
          {more ? <More step={step} edits={edits} /> : null}
          <p className="panel-links">
            <Button kind="quiet" onClick={() => setMore(!more)} expanded={more}>
              {more ? "Fewer options" : "More options"}
            </Button>
            <Button kind="quiet" onClick={edits.showInFile}>
              Show in the file
            </Button>
          </p>
        </>
      )}
      <Moves step={step} list={list} edits={edits} />
    </aside>
  );
}
