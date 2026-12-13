import type { ReactNode } from "react";

/** A column of a table: its heading, and what a row shows in it. */
export type Column<Row> = { readonly heading: string; readonly cell: (row: Row) => ReactNode };

/** Table shows rows under column headings, with a caption that names the table for screen readers. On a narrow screen the
 * text of a cell wraps, so neither the table nor the page scrolls sideways. */
export function Table<Row>({
  caption,
  columns,
  rows,
  rowKey,
}: {
  readonly caption: string;
  readonly columns: readonly Column<Row>[];
  readonly rows: readonly Row[];
  readonly rowKey: (row: Row) => string;
}) {
  return (
    <div className="table-box">
      <table>
        <caption className="visually-hidden">{caption}</caption>
        <thead>
          <tr>
            {columns.map((c) => (
              <th key={c.heading} scope="col">
                {c.heading}
              </th>
            ))}
          </tr>
        </thead>
        <tbody>
          {rows.map((row) => (
            <tr key={rowKey(row)}>
              {columns.map((c) => (
                <td key={c.heading}>{c.cell(row)}</td>
              ))}
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}
