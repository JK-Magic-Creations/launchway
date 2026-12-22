import { useMemo, useState } from "react";
import { Button } from "../kit/Button.tsx";
import { pairsOf, type Row, rowsOf } from "./diff.ts";

export type DiffMode = "unified" | "split";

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

function Side({ row, side }: { readonly row: Row | undefined; readonly side: "before" | "after" }) {
  const kind = row === undefined ? "diff-none" : `diff-${row.kind}`;
  return (
    <>
      <td className="diff-no">{row?.[side]}</td>
      <td className={kind}>{row === undefined ? null : <Text row={row} />}</td>
    </>
  );
}

function Unified({ rows }: { readonly rows: readonly Row[] }) {
  // A row is named by its place: a patch never changes while it is shown.
  return rows.map((row, at) => {
    const key = `${at}`;
    return row.kind === "hunk" ? (
      <Hunk key={key} row={row} columns={3} />
    ) : (
      <tr key={key} className={`diff-${row.kind}`}>
        <td className="diff-no">{row.before}</td>
        <td className="diff-no">{row.after}</td>
        <td>
          <Text row={row} />
        </td>
      </tr>
    );
  });
}

function Split({ rows }: { readonly rows: readonly Row[] }) {
  return pairsOf(rows).map((pair, at) => {
    const key = `${at}`;
    return pair.hunk !== undefined ? (
      <Hunk key={key} row={pair.hunk} columns={4} />
    ) : (
      <tr key={key}>
        <Side row={pair.before} side="before" />
        <Side row={pair.after} side="after" />
      </tr>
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
}: {
  readonly path: string;
  readonly patch: string;
  readonly mode: DiffMode;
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
        <tbody>{mode === "split" ? <Split rows={drawn} /> : <Unified rows={drawn} />}</tbody>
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
