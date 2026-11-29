import type { ComponentType, LazyExoticComponent } from "react";
import type { Me } from "../api";
import type { Viewing } from "../api/dashboard";
import type { State } from "../kit/Status";
import type { Topic } from "../homeLive";
import type { Toast } from "./toast";

// The widget contract: a widget is one file that declares what it is and how its rows look; the shell (Shell.tsx) draws
// everything else. Types only, apart from defineWidget, which is the identity that gives a definition its type.

export type Level = "home" | "project" | "application" | "environment" | "repository" | "pipeline";
export type { Viewing };
export type Size = "s" | "m" | "l";
export type Period = 7 | 30 | 90;

/** What a widget is asked about: where the dashboard is (the level and the thing at it), whose things (the viewing) and for
 * how long. A widget reads only this; it never filters by viewing or level itself. */
export interface Context {
  level: Level;
  /** The Project (folder), Repository, application, environment and pipeline file the dashboard is about, below Home. A
   * Repository may also be an item's own filter (its settings), which narrows and never widens. */
  project?: string;
  repository?: string;
  application?: string;
  environment?: string;
  pipeline?: string;
  /** An item's branch filter. */
  branch?: string;
  /** Below Home always "all". */
  viewing: Viewing;
  period: Period;
  viewer: Me;
  /** Ticks every 30 s, for "ago". */
  now: number;
}

export type Said = string | Toast;
export interface DialogProps { ctx: Context; arg: unknown; close(): void; done(said: Said): void }

/** One thing a person can do to a row. */
export interface Action {
  label: string;
  /** The name a screen reader hears; default "<label>: <row title>". */
  name?: string;
  href?: string;
  /** Does it and returns the sentence announced and shown as a message. */
  run?(ctx: Context): Promise<Said>;
  /** A flow with its own confirmation (lazy when it is heavy), given `arg`. */
  dialog?: ComponentType<DialogProps> | LazyExoticComponent<ComponentType<DialogProps>>;
  arg?: unknown;
  /** The row is gone (or moved) once it is done: focus goes to its neighbour. */
  removes?: boolean;
  /** Asks first. */
  confirm?: { title: string; body: string; go: string; danger?: boolean };
  /** True, or the reason the action is off. */
  allowed?(ctx: Context): true | string;
}

export interface RowView {
  key: string;
  status?: State;
  title: string;
  href?: string;
  detail?: string;
  time?: { at: number; word: "ago" | "for" };
  /** 0..100, a thin bar under the row. */
  progress?: number;
  /** A second muted line (the quorum of a Clearance, the evidence a Flight holds). */
  note?: string;
  /** At most ONE visible button. */
  primary?: Action;
  /** Everything else, in the row's "more" menu. */
  more?: Action[];
}

export interface BodyProps<D> {
  data: D; ctx: Context; size: Size; settings: Record<string, unknown>;
  /** Reads the widget's data again (a body that waits for something asks for it itself). */
  reload(): void;
}

/** A figure with what it says: the number, what it counts, a tone, chips, and a bar. */
export interface Figure {
  n: number | string;
  unit?: string;
  tone?: "ok" | "bad" | "warn";
  detail?: string;
  chips?: { text: string; tone?: "ok" | "bad" | "warn" }[];
  bar?: { value: number; of: number; label: string };
}

export type Show<D> =
  | { kind: "list"; rows(d: D, ctx: Context): RowView[]; /** Rows set aside by the person; the shell offers "Show set aside (N)". */ aside?(d: D, ctx: Context): RowView[] }
  | { kind: "number"; value(d: D, ctx: Context): Figure }
  | { kind: "body"; body: ComponentType<BodyProps<D>> | LazyExoticComponent<ComponentType<BodyProps<D>>> };

/** A setting of the widget's own that a person edits in Customize (a note's text, a pinned address). */
export interface Setting { title: string; format: "line" | "textarea" | "address"; max: number }

/** Who may have the widget at all. The server will apply the same rule (slice 4); until then the page applies it. */
export type Who = "anyone" | "administrator" | "runners";

export interface WidgetDef<D = unknown> {
  /** Unique, and the name of the file. */
  id: string;
  /** With vocabulary tokens: "{Runs} in the air". */
  title: string;
  /** The one question the widget answers. */
  question: string;
  /** The first is the default. */
  sizes: Size[];
  levels: Level[];
  controls?: {
    /** Follows the page's Mine / My Projects / Everything. */
    viewing?: boolean;
    period?: boolean;
    filters?: ("repository" | "branch")[];
    /** The person may show the list as its count; says what the number counts ("things need you"). */
    asNumber?(n: number): string;
  };
  /** May be on a layout more than once (a note, a pinned view); each has its own settings. */
  multiple?: boolean;
  /** Its own settings, by key. A `title` setting titles the card. */
  settings?: Record<string, Setting>;
  /** Who may have it; default anyone. */
  who?: Who;
  /** Gone from the page (not from Customize) while the list is empty, as Finish setting up is once setup is done. */
  hideWhenEmpty?: boolean;
  /** Reload on these notices of the live channel. */
  live?: Topic[];
  /** Fallback poll in ms while the live channel is down (default 30 000). */
  every?: number;
  /** The only place a widget reads data. */
  load(ctx: Context, opts: { background: boolean; settings: Record<string, unknown> }): Promise<D>;
  show: Show<D>;
  /** The header count; default the number of rows of a list. */
  count?(d: D, ctx: Context): number | null;
  viewAll?(ctx: Context): string | null;
  /** A short line under the title when what is shown is not what the page's viewing says (the delivery measures are the team's). */
  note?(ctx: Context): string | null;
  empty: string;
}

/** A widget as the registry holds it, whatever its data. */
// eslint-disable-next-line @typescript-eslint/no-explicit-any
export type AnyWidget = WidgetDef<any>;

export const defineWidget = <D,>(w: WidgetDef<D>): WidgetDef<D> => w;
