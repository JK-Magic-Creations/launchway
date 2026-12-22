// A patch of one file, as rows: what a unified patch says, with the number each line has before and after.

export type Row = {
  readonly kind: "hunk" | "add" | "del" | "same";
  readonly before?: number;
  readonly after?: number;
  readonly text: string;
};

/** A line of the side-by-side view: what stood before and what stands after, either of them missing. */
type Pair =
  { readonly hunk: Row } | { readonly hunk?: never; readonly before: Row | undefined; readonly after: Row | undefined };

const hunk = /^@@ -(\d{1,9})(?:,\d{1,9})? \+(\d{1,9})(?:,\d{1,9})? @@/;

/** rowsOf reads a unified patch of one file. What stands before the first hunk is the patch's own header, and left out. */
export function rowsOf(patch: string): readonly Row[] {
  const rows: Row[] = [];
  let before = 0;
  let after = 0;
  let inside = false;
  for (const line of patch.split("\n")) {
    const at = hunk.exec(line);
    if (at !== null) {
      before = Number(at[1]);
      after = Number(at[2]);
      inside = true;
      rows.push({ kind: "hunk", text: line });
    } else if (inside && line.startsWith("+")) {
      rows.push({ kind: "add", after, text: line.slice(1) });
      after += 1;
    } else if (inside && line.startsWith("-")) {
      rows.push({ kind: "del", before, text: line.slice(1) });
      before += 1;
    } else if (inside && line.startsWith(" ")) {
      rows.push({ kind: "same", before, after, text: line.slice(1) });
      before += 1;
      after += 1;
    }
  }
  return rows;
}

/** pairsOf sets each run of removed lines beside the run of added lines that follows it. */
export function pairsOf(rows: readonly Row[]): readonly Pair[] {
  const pairs: Pair[] = [];
  let removed: Row[] = [];
  let added: Row[] = [];
  const flush = () => {
    for (let i = 0; i < Math.max(removed.length, added.length); i++) {
      pairs.push({ before: removed[i], after: added[i] });
    }
    removed = [];
    added = [];
  };
  for (const row of rows) {
    if (row.kind === "del") {
      // A removal after an addition starts the next run.
      if (added.length > 0) {
        flush();
      }
      removed.push(row);
    } else if (row.kind === "add") {
      added.push(row);
    } else {
      flush();
      pairs.push(row.kind === "hunk" ? { hunk: row } : { before: row, after: row });
    }
  }
  flush();
  return pairs;
}
