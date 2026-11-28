import type { ComponentType } from "react";
import type { Me } from "../api";
import type { Installation } from "../guided/facts";
import type { LaunchLineView } from "../api/launch";
import type { State } from "../kit/Status";
import type { Topic } from "../homeLive";
import type { Toast } from "./toast";

// The widget contract: a widget is one file that declares what it is and how its rows look; the shell (Shell.tsx) draws
// everything else. Types only, apart from defineWidget, which is the identity that gives a definition its type.

export type Level = "home" | "project" | "application" | "environment" | "repository" | "pipeline";
/** Whose things a widget shows: Mine, My Projects, Everything I can see. */
export type Viewing = "mine" | "team" | "all";
export type Size = "s" | "m" | "l";
export type Period = 7 | 30 | 90;

/** What a widget is asked about: where the dashboard is, whose things, and for how long. */
export interface Context {
  level: Level;
  viewing: Viewing;
  period: Period;
  /** The Repository (machine key `project`) and branch the item was narrowed to in its settings. */
  repository?: string;
  branch?: string;
  viewer: Me;
  /** Ticks every 30 s, for "ago". */
  now: number;
  /** TEMPORARY (until slice 3 moves them to the server): what only the browser knows, for Needs you's setup rows and the progress of a Flight. */
  local?: { installation: Installation; lines: LaunchLineView[] | null };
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
  dialog?: ComponentType<DialogProps>;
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
  /** At most ONE visible button. */
  primary?: Action;
  /** Everything else, in the row's "more" menu. */
  more?: Action[];
}

export interface BodyProps<D> { data: D; ctx: Context; size: Size }

export type Show<D> =
  | { kind: "list"; rows(d: D, ctx: Context): RowView[]; /** Rows set aside by the person; the shell offers "Show set aside (N)". */ aside?(d: D, ctx: Context): RowView[] }
  | { kind: "body"; body: ComponentType<BodyProps<D>> };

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
    viewing?: boolean;
    period?: boolean;
    filters?: ("repository" | "branch")[];
    /** The person may show the list as its count; says what the number counts ("things need you"). */
    asNumber?(n: number): string;
  };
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
  empty: string;
}

/** A widget as the registry holds it, whatever its data. */
// eslint-disable-next-line @typescript-eslint/no-explicit-any
export type AnyWidget = WidgetDef<any>;

export const defineWidget = <D,>(w: WidgetDef<D>): WidgetDef<D> => w;
