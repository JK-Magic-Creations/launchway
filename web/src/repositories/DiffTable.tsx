import { Fragment, type ReactNode, useMemo, useState } from "react";
import { Button } from "../kit/Button.tsx";
import { pairsOf, type Row, rowsOf } from "./diff.ts";

export type DiffMode = "unified" | "split";

/** What can be said on a line of the change: what stands under it, and the box to start a thread there. */
export type LineNotes = {
  readonly under: (side: "old" | "new", line: number) => ReactNode;
  readonly add: ((side: "old" | "new", line: number, text: string) => void) | undefined;
};

/** Where a row's line is named: a removed line is of the old side, any other of the new one. */
function spotOf(row: Row): { readonly side: "old" | "new"; readonly line: number } | null {
  const side = row.kind === "del" ? "old" : "new";
  const line = side === "old" ? row.before : row.after;
  return line === undefined || row.kind === "hunk" ? null : { side, line };
}

function Ask({ row, notes }: { readonly row: Row; readonly notes: LineNotes | undefined }) {
  const spot = spotOf(row);
  const add = notes?.add;
  return spot === null || add === undefined ? null : (
    <button
      type="button"
      className="diff-ask"
      aria-label={`Comment on line ${spot.line} of the ${spot.side === "old" ? "old" : "new"} file`}
      onClick={() => add(spot.side, spot.line, row.text)}
    >
      +
    </button>
  );
}

/** The row under a line that holds what was said there. */
function Under({
  rows,
  notes,
  columns,
}: {
  readonly rows: readonly (Row | undefined)[];
  readonly notes: LineNotes | undefined;
  readonly columns: number;
}) {
  if (notes === undefined) {
    return null;
  }
  const said = rows
    .filter((r, i) => r !== undefined && rows.indexOf(r) === i)
    .map((r) => {
      const spot = spotOf(r as Row);
      return spot === null ? null : <Fragment key={spot.side}>{notes.under(spot.side, spot.line)}</Fragment>;
    })
    .filter((n) => n !== null);
  const filled = rows.some((r) => {
    const spot = r === undefined ? null : spotOf(r);
    return spot !== null && notes.under(spot.side, spot.line) !== null;
  });
  return filled ? (
    <tr className="diff-note">
      <td colSpan={columns}>{said}</td>
    </tr>
  ) : null;
}

/** How many rows of one file's change are drawn at first, and how many more each press adds. */
const piece = 500;

// The sign and the space after it, kept as written, so that the text of every line starts at the same place.
const signs = { add: "+ ", del: "− ", same: "  ", hunk: "" } as const;
const words = { add: "Added: ", del: "Removed: ", same: "", hunk: "" } as const;

function Text({ row }: { readonly row: Row }) {
  return (
    <>
      <span className="diff-sign" aria-hidden="true">
        {signs[row.kind]}
      </span>
      <span className="visually-hidden">{words[row.kind]}</span>
      {row.text}
    </>
  );
}

function Hunk({ row, columns }: { readonly row: Row; readonly columns: number }) {
  return (
    <tr className="diff-hunk">
      <td colSpan={columns}>{row.text}</td>
    </tr>
  );
}

function Side({
  row,
  side,
  notes,
}: {
  readonly row: Row | undefined;
  readonly side: "before" | "after";
  readonly notes: LineNotes | undefined;
}) {
  const kind = row === undefined ? "diff-none" : `diff-${row.kind}`;
  return (
    <>
      <td className="diff-no">
        {row?.[side]}
        {row === undefined || (side === "before" && row.kind === "same") ? null : <Ask row={row} notes={notes} />}
      </td>
      <td className={kind}>{row === undefined ? null : <Text row={row} />}</td>
    </>
  );
}

function Unified({ rows, notes }: { readonly rows: readonly Row[]; readonly notes: LineNotes | undefined }) {
  // A row is named by its place: a patch never changes while it is shown.
  return rows.map((row, at) => {
    const key = `${at}`;
    return row.kind === "hunk" ? (
      <Hunk key={key} row={row} columns={3} />
    ) : (
      <Fragment key={key}>
        <tr className={`diff-${row.kind}`}>
          <td className="diff-no">{row.before}</td>
          <td className="diff-no">
            {row.after}
            <Ask row={row} notes={notes} />
          </td>
          <td>
            <Text row={row} />
          </td>
        </tr>
        <Under rows={[row]} notes={notes} columns={3} />
      </Fragment>
    );
  });
}

function Split({ rows, notes }: { readonly rows: readonly Row[]; readonly notes: LineNotes | undefined }) {
  return pairsOf(rows).map((pair, at) => {
    const key = `${at}`;
    return pair.hunk !== undefined ? (
      <Hunk key={key} row={pair.hunk} columns={4} />
    ) : (
      <Fragment key={key}>
        <tr>
          <Side row={pair.before} side="before" notes={notes} />
          <Side row={pair.after} side="after" notes={notes} />
        </tr>
        <Under rows={[pair.before, pair.after]} notes={notes} columns={4} />
      </Fragment>
    );
  });
}

const headings = {
  unified: ["Line before", "Line after", "Text"],
  split: ["Line before", "Before", "Line after", "After"],
} as const;

/** DiffTable draws the change to one file from its patch, unified or side by side, a piece at a time. */
export function DiffTable({
  path,
  patch,
  mode,
  notes,
}: {
  readonly path: string;
  readonly patch: string;
  readonly mode: DiffMode;
  readonly notes?: LineNotes | undefined;
}) {
  const rows = useMemo(() => rowsOf(patch), [patch]);
  const [shown, setShown] = useState(piece);
  if (rows.length === 0) {
    return <p className="muted">No line of this file changed: only its name or its mode did.</p>;
  }
  const drawn = rows.slice(0, shown);
  return (
    <>
      <table className={`diff diff-${mode}-view`}>
        <caption className="visually-hidden">Changes to {path}</caption>
        <thead className="visually-hidden">
          <tr>
            {headings[mode].map((h) => (
              <th key={h} scope="col">
                {h}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {mode === "split" ? <Split rows={drawn} notes={notes} /> : <Unified rows={drawn} notes={notes} />}
        </tbody>
      </table>
      {shown < rows.length ? (
        <div className="actions">
          <p className="muted">
            The first {shown.toLocaleString("en-US")} of {rows.length.toLocaleString("en-US")} lines of this change are
            shown.
          </p>
          <Button onClick={() => setShown(shown + piece)}>Show more of {path}</Button>
        </div>
      ) : null}
    </>
  );
}
