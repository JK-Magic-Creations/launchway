import type { ReactNode } from "react";
import { Breadcrumb } from "./Breadcrumb.tsx";
import type { Span } from "./Card.tsx";
import { Link } from "./Link.tsx";
import { PageHeader } from "./PageHeader.tsx";

/** The three levels of visual weight a screen has (WD-13): the one thing the eye lands on, what supports it, and what stays quiet.
 * They are set by size, weight and the contrast tokens, never by extra colors. */
export type Weight = "focal" | "supporting" | "quiet";

/** The gap of a Stack, from the spacing scale: tight is 8 px, normal 16 px, loose 24 px. */
type Rhythm = "tight" | "normal" | "loose";

/** Stack puts its children one above the next, with the vertical rhythm of the spacing scale. A page never sets a margin to
 * space its blocks (WD-14, WD-21): it puts them in a Stack. */
export function Stack({ gap = "normal", children }: { readonly gap?: Rhythm; readonly children: ReactNode }) {
  return (
    <div className={`stack ${gap}`} data-kit="stack">
      {children}
    </div>
  );
}

/** Grid is the page's twelve columns (WD-1). Its children take 3, 4, 6, 8, 9 or 12 of them (the `span` of a Card, a StatTile or
 * a Cell); on a narrow screen they stack. */
export function Grid({ children }: { readonly children: ReactNode }) {
  return (
    <div className="grid" data-kit="grid">
      {children}
    </div>
  );
}

/** Cell is a block of a Grid that is not a Card or a tile: it takes `span` of the twelve columns. */
export function Cell({ span, children }: { readonly span: Span; readonly children: ReactNode }) {
  return (
    <div className={`cell span-${span}`} data-kit="cell" data-span={span}>
      {children}
    </div>
  );
}

/** The ratios of a Split: the rule of thirds is 2:1, the second is the side. */
type Ratio = "2:1" | "1:1" | "1:2";

/** Split puts two areas side by side in a ratio, and stacks them on a narrow screen (the first one first). */
export function Split({
  ratio = "2:1",
  single = false,
  children,
}: {
  readonly ratio?: Ratio;
  /** Only the first area is shown, and it takes the whole width: the second is not there. The first stays mounted when the second comes and goes. */
  readonly single?: boolean;
  readonly children: readonly [ReactNode, ReactNode];
}) {
  return (
    <div
      className={`split r${ratio.replace(":", "-")}${single ? " single" : ""}`}
      data-kit="split"
      data-ratio={single ? "1" : ratio}
    >
      {children}
    </div>
  );
}

/** Focal marks the page's one focal element (WD-10) and gives it the focal weight. A Card or a StatTile is made focal with its
 * `focal` prop; Focal is for anything else: a table, a runway, a list. With `on` false it marks nothing and wraps the same way, so that
 * what it holds stays where it is (and keeps what was typed in it) when the page's focal element changes: a form is the focal element
 * only while there is no list above it.  */
export function Focal({ children, on = true }: { readonly children: ReactNode; readonly on?: boolean }) {
  return on ? (
    <div className="focal-block" data-kit="focal" data-focal="" data-weight="focal">
      {children}
    </div>
  ) : (
    <div>{children}</div>
  );
}

/** Where a page sits above it: each place is a link. The page's own title is the last. */
type Crumb = { readonly label: string; readonly to: string };

/** Page is the frame of every page: the breadcrumb where the page has a parent, the header (the title, one line that says what the
 * page is for, the actions), and the content in a Stack. The frame (Layout) holds the one main landmark, the skip link and the
 * focus; the page's own content is composed from Grid, Split, Stack and Focal. */
export function Page({
  title,
  lead,
  actions,
  help,
  badge,
  mark,
  crumbs,
  here,
  children,
}: {
  readonly title: string;
  readonly lead?: string;
  readonly actions?: ReactNode;
  readonly help?: string;
  readonly badge?: ReactNode;
  readonly mark?: ReactNode;
  readonly crumbs?: readonly Crumb[];
  /** The last place of the breadcrumb, when it is not the title. */
  readonly here?: string;
  readonly children?: ReactNode;
}) {
  return (
    <div className="page" data-kit="page">
      {crumbs === undefined ? null : <Breadcrumb trail={crumbs} here={here ?? title} />}
      <PageHeader
        title={title}
        {...(lead === undefined ? {} : { lead })}
        {...(actions === undefined ? {} : { actions })}
        {...(help === undefined ? {} : { help })}
        {...(badge === undefined ? {} : { badge })}
        {...(mark === undefined ? {} : { mark })}
      />
      {children === undefined ? null : <Stack>{children}</Stack>}
    </div>
  );
}

/** Toolbar holds the filters and the choices of a list in one row that wraps. */
export function Toolbar({ children }: { readonly children: ReactNode }) {
  return (
    <div className="toolbar" data-kit="toolbar">
      {children}
    </div>
  );
}

/** Row is one line of a list that is laid out in columns: the first is the wide one, and the others share what is left. With `to` the
 * whole line is one link. `columns` is how many it has; `strip` gives the last a fixed width for a row of marks. */
export function Row({
  columns,
  strip = false,
  to,
  children,
}: {
  readonly columns: 4 | 5;
  readonly strip?: boolean;
  readonly to?: string;
  readonly children: ReactNode;
}) {
  const className = `row c${columns}${strip ? " tail" : ""}`;
  return to === undefined ? (
    <div className={className} data-kit="row">
      {children}
    </div>
  ) : (
    <Link to={to} className={`${className} link`}>
      {children}
    </Link>
  );
}
