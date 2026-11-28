import type { ReactNode } from "react";
import type { Size } from "./contract";
import { useColumns } from "./context";
import { pack } from "./pack";

/** The grid of the dashboard: the items in reading order, each told how many columns it takes so that every row is full. */
export function Grid<T>({ items, sizeOf, children }: { items: T[]; sizeOf(item: T): Size; children(item: T, span: number): ReactNode }) {
  const spans = pack(items.map(sizeOf), useColumns());
  return <div className="hgrid">{items.map((it, i) => children(it, spans[i]))}</div>;
}
