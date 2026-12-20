// The layout snapshot of a page (WD-80): a page's structure as text, so that a change of layout shows in a review as a few readable
// lines and no picture is committed. For each landmark and each primitive of the kit (web/src/kit/layout.tsx, Card, StatTile) a
// snapshot holds its box (rounded to the 4 px grid), the columns of the twelve it takes, its weight, its heading level, and the
// token its type and colors resolve to with their contrast ratio. A baseline is a committed JSON file of snapshots; a check
// compares what a page draws now with it.
import type { Page } from "playwright-core";

/** One thing a page draws: where it is, and how it is set. */
type Entry = {
  readonly id: string;
  readonly kind: string;
  /** x, y, width and height, each rounded to the 4 px grid. */
  readonly box: readonly [number, number, number, number];
  /** The columns of the twelve it fills ("9-12"), or "" when it is not in the content area's columns. */
  readonly cols: string;
  readonly weight: string;
  readonly level: number;
  readonly size: string;
  readonly ink: string;
  readonly contrast: number;
};

export type Snapshot = {
  readonly viewport: readonly [number, number];
  readonly entries: readonly Entry[];
};

/** The snapshots of one page, by "theme-width". */
export type Baseline = Readonly<Record<string, Snapshot>>;

/** snapshotOf reads the layout of the page as it is drawn, in the browser. Every number is of the whole document. */
export async function snapshotOf(page: Page): Promise<Snapshot> {
  return await page.evaluate(() => {
    const grid = 4;
    const round = (n: number) => Math.round(n / grid) * grid;
    const tokens = (names: readonly string[], property: string) => {
      const probe = document.createElement("span");
      document.body.append(probe);
      const found = new Map<string, string>();
      for (const name of names) {
        probe.style.setProperty(property, `var(--${name})`);
        found.set(getComputedStyle(probe).getPropertyValue(property), name);
      }
      probe.remove();
      return found;
    };
    const sizes = tokens(["fs-small", "fs-body", "fs-lead", "fs-title"], "font-size");
    const inks = tokens(["ink", "ink-2", "ink-3", "signal-ink", "ok-ink", "bad-ink", "warn-ink", "on-signal"], "color");
    const grounds = tokens(
      ["bg", "sheet", "sheet-2", "signal", "signal-wash", "ok-wash", "bad-wash", "warn-wash"],
      "color",
    );
    const channels = (color: string) => (color.match(/[\d.]+/g) ?? []).map(Number);
    const luminance = (rgb: readonly number[]) => {
      const lin = (v: number) => {
        const s = v / 255;
        return s <= 0.03928 ? s / 12.92 : ((s + 0.055) / 1.055) ** 2.4;
      };
      return 0.2126 * lin(rgb[0] ?? 0) + 0.7152 * lin(rgb[1] ?? 0) + 0.0722 * lin(rgb[2] ?? 0);
    };
    const groundOf = (el: Element) => {
      for (let e: Element | null = el; e !== null; e = e.parentElement) {
        const c = getComputedStyle(e).backgroundColor;
        if ((channels(c)[3] ?? 1) > 0) {
          return c;
        }
      }
      return getComputedStyle(document.body).backgroundColor;
    };
    const contrast = (ink: string, ground: string) => {
      const a = luminance(channels(ink)) + 0.05;
      const b = luminance(channels(ground)) + 0.05;
      return Math.round((Math.max(a, b) / Math.min(a, b)) * 10) / 10;
    };
    const main = document.querySelector("main");
    const area = main === null ? null : main.getBoundingClientRect();
    const pad = main === null ? 0 : Number.parseFloat(getComputedStyle(main).paddingLeft);
    const left = (area?.left ?? 0) + pad;
    const width = (area?.width ?? window.innerWidth) - 2 * pad;
    const columns = (x: number, w: number) => {
      const unit = width / 12;
      const from = Math.floor((x - left) / unit + 0.1) + 1;
      const to = Math.ceil((x - left + w) / unit - 0.1);
      return from < 1 || to > 12 ? "" : `${from}-${to}`;
    };
    // The blocks that hold a title are named by it; the containers that only arrange (a stack, a grid, a split, a cell) by their kind
    // and their order, and the page by its title.
    const arranging = new Set(["stack", "grid", "split", "cell", "toolbar", "main", "nav"]);
    const labelOf = (el: Element, kind: string) => {
      if (arranging.has(kind) && el.tagName !== "MAIN" && el.tagName !== "NAV") {
        return "";
      }
      const named =
        el.getAttribute("aria-label") ?? el.querySelector(".card-title, .tile-label, h1")?.textContent ?? kind;
      return named.trim().slice(0, 48);
    };
    const place = (el: Element, kind: string) => {
      const r = el.getBoundingClientRect();
      const free = kind === "main" || kind === "nav";
      return {
        box: [round(r.left + scrollX), round(r.top + scrollY), round(r.width), round(r.height)] as const,
        cols: free ? "" : columns(r.left, r.width),
      };
    };
    const look = (el: Element, kind: string) => {
      if (arranging.has(kind) && el.tagName !== "MAIN" && el.tagName !== "NAV") {
        return { weight: "", level: 0, size: "", ink: "", contrast: 0 };
      }
      const text = el.querySelector(".card-title, .tile-value, h1") ?? el;
      const textStyle = getComputedStyle(text);
      const ground = groundOf(el);
      const heading = el.querySelector("h1, h2, h3");
      return {
        weight: el.getAttribute("data-weight") ?? "",
        level: heading === null ? 0 : Number(heading.tagName.slice(1)),
        size: sizes.get(textStyle.fontSize) ?? textStyle.fontSize,
        ink: `${inks.get(textStyle.color) ?? textStyle.color} on ${grounds.get(ground) ?? ground}`,
        contrast: contrast(textStyle.color, ground),
      };
    };
    const names = new Map<string, number>();
    const idOf = (kind: string, el: Element) => {
      const label = labelOf(el, kind);
      const base = label === "" ? kind : `${kind}:${label}`;
      const n = (names.get(base) ?? 0) + 1;
      names.set(base, n);
      return n === 1 ? base : `${base} #${n}`;
    };
    const entries = [...document.querySelectorAll("main, nav[aria-label], [data-kit]")]
      .filter((el) => el.getAttribute("data-kit") !== "row")
      .map((el) => {
        const kind = el.getAttribute("data-kit") ?? el.tagName.toLowerCase();
        return { id: idOf(kind, el), kind, ...place(el, kind), ...look(el, kind) };
      });
    return { viewport: [window.innerWidth, window.innerHeight] as const, entries };
  });
}

// What counts as a change. A box is rounded to the grid, and the machine's fonts move text by a few pixels: a position or size
// differs when it moves by more than the slack, a column plan when it is not the same, the rest when it is not equal.
const slack = { x: 8, y: 24, size: 24 };

function words(e: Entry): string {
  return e.id.includes(":") ? `${e.kind} '${e.id.slice(e.kind.length + 1)}'` : e.id;
}

function moved(where: string, was: Entry, now: Entry, narrow: boolean): string[] {
  const out: string[] = [];
  const [x, y, w, h] = was.box;
  const [nx, ny, nw, nh] = now.box;
  if (!narrow && was.cols !== now.cols) {
    out.push(`${where}: ${words(now)} moved from column ${was.cols || "none"} to ${now.cols || "none"}`);
  } else if (Math.abs(x - nx) > slack.x || Math.abs(w - nw) > slack.x) {
    out.push(`${where}: ${words(now)} moved or resized sideways, from x ${x} width ${w} to x ${nx} width ${nw}`);
  }
  if (Math.abs(y - ny) > slack.y + y / 25 || Math.abs(h - nh) > slack.size + h / 25) {
    out.push(`${where}: ${words(now)} moved or resized vertically, from y ${y} height ${h} to y ${ny} height ${nh}`);
  }
  return out;
}

function restyled(where: string, was: Entry, now: Entry): string[] {
  const out: string[] = [];
  const fields = ["weight", "level", "size", "ink"] as const;
  for (const f of fields) {
    if (was[f] !== now[f]) {
      out.push(`${where}: ${words(now)} changed its ${f} from ${was[f]} to ${now[f]}`);
    }
  }
  if (Math.abs(was.contrast - now.contrast) > 0.1) {
    out.push(`${where}: ${words(now)} changed its contrast from ${was.contrast} to ${now.contrast}`);
  }
  return out;
}

/** compare names every difference between what a page drew and its baseline, one readable line each. */
export function compare(where: string, was: Snapshot, now: Snapshot): string[] {
  const narrow = now.viewport[0] < 768;
  const before = new Map(was.entries.map((e) => [e.id, e]));
  const after = new Map(now.entries.map((e) => [e.id, e]));
  const out: string[] = [];
  for (const [id, e] of after) {
    const old = before.get(id);
    out.push(
      ...(old === undefined
        ? [`${where}: ${words(e)} is new`]
        : [...moved(where, old, e, narrow), ...restyled(where, old, e)]),
    );
  }
  for (const [id, e] of before) {
    if (!after.has(id)) {
      out.push(`${where}: ${words(e)} is gone`);
    }
  }
  return out;
}
