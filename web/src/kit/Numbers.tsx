import type { ReactNode } from "react";

/** One number of a Numbers strip: its name, the number, one line under it, and a small chart beside them when it has one. */
type Item = {
  readonly id: string;
  readonly label: string;
  readonly value: string;
  readonly sub?: ReactNode;
  readonly chart?: ReactNode;
};

/** Numbers is a few numbers that belong together, side by side on one sheet: what a period came to. */
export function Numbers({ label, items }: { readonly label: string; readonly items: readonly Item[] }) {
  return (
    <section className="numbers" aria-label={label} data-kit="numbers" data-weight="supporting">
      {items.map((i) => (
        <div key={i.id} className={i.chart === undefined ? "number" : "number charted"}>
          <div>
            <span className="number-label">{i.label}</span>
            <span className="number-value">{i.value}</span>
            {i.sub === undefined ? null : <span className="number-sub">{i.sub}</span>}
          </div>
          {i.chart}
        </div>
      ))}
    </section>
  );
}
