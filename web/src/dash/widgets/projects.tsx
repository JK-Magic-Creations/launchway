import { count, needLook } from "../../format";
import type { State } from "../../kit/Status";
import { terms } from "../../terms";
import { defineWidget, type RowView } from "../contract";
import { read } from "../api";

/** A Project as `/units` gives it: its Repositories and what they say, counted by the server for the viewing. */
interface UnitRow { name: string; display_name: string; flights: number; needs: number; failing: number; running: number }
interface Data { units: UnitRow[]; unfiled: unknown[] }

const health = (u: UnitRow): { state: State; word: string } =>
  u.flights === 0 ? { state: "idle", word: "no Repositories yet" }
    : u.needs > 0 || u.failing > 0 ? { state: "bad", word: u.needs > 0 ? needLook(u.needs) : `${u.failing} failing` }
    : u.running > 0 ? { state: "run", word: `${u.running} running` }
    : { state: "ok", word: "healthy" };

export default defineWidget<Data>({
  id: "projects",
  title: "My {Units}",
  question: "How are my Projects doing?",
  sizes: ["m", "l"],
  levels: ["home"],
  // Mine lists the person's own Projects, as My Projects does: a Project is the person's, not a row of theirs.
  controls: { viewing: true },
  live: ["run", "launch"],
  every: 10000,
  load: async (ctx, o) => {
    const d = await read<{ squadrons: UnitRow[]; unfiled: unknown[] }>("/api/v1/units", ctx, o.background);
    return { units: [...d.squadrons].sort((a, b) => b.needs - a.needs || b.failing - a.failing || a.display_name.localeCompare(b.display_name)), unfiled: d.unfiled };
  },
  show: {
    kind: "list",
    rows: (d) => [
      ...d.units.map((u): RowView => {
        const h = health(u);
        return { key: u.name, status: h.state, title: u.display_name || u.name, href: `/units/${encodeURIComponent(u.name)}`, detail: `${count(u.flights, terms().say("{project}"), terms().say("{projects}"))} · ${h.word}` };
      }),
      ...(d.unfiled.length > 0 ? [{ key: "unfiled", status: "idle" as State, title: terms().say("Not in a {unit}"), href: "/repositories", detail: count(d.unfiled.length, terms().say("{project}"), terms().say("{projects}")) }] : []),
    ],
  },
  viewAll: () => "/units",
  empty: "No Project to show here.",
});
