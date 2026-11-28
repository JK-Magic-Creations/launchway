import type { Size } from "./contract";

/** The columns a size asks for on a grid of four. */
export const SPAN: Record<Size, number> = { s: 1, m: 2, l: 4 };

/** How many columns each item takes on a grid of `cols`, reading order kept. An item that does not fit in what is left of
 * a row widens the item before it to fill the gap and starts the next row, so no row has a hole except after the last item.
 * The stored size never changes; this only says how it is drawn. */
export function pack(sizes: Size[], cols: number): number[] {
  const out = sizes.map((s) => Math.min(SPAN[s], cols));
  let used = 0;
  out.forEach((w, i) => {
    if (used + w > cols) { out[i - 1] += cols - used; used = 0; }
    used = (used + w) % cols;
  });
  return out;
}
