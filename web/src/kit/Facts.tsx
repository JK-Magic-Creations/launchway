import type { ReactNode } from "react";

/** Facts is a list of what is known about one thing: a name and its value, side by side, one pair to a line. */
export function Facts({ items }: { readonly items: readonly { readonly name: string; readonly value: ReactNode }[] }) {
  return (
    <dl className="fact-list">
      {items.map((i) => (
        <div key={i.name}>
          <dt>{i.name}</dt>
          <dd>{i.value}</dd>
        </div>
      ))}
    </dl>
  );
}
