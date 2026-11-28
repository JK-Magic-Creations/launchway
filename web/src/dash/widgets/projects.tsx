import { count, needLook } from "../../format";
import type { State } from "../../kit/Status";
import type { HomeAnswer, HomeCategory } from "../../organizeApi";
import { terms } from "../../terms";
import { defineWidget, type RowView } from "../contract";
import { home } from "../api";
import { inTeam } from "../legacy";

// TEMPORARY until slice 3: the Home answer groups Repositories by Project (folder); the person's own places are worked out here.
// The server's /units?view= will answer with Projects and their health directly.

/** A group with its counts worked out from the Repositories it still holds (the server's totals cover every Repository of the Project). */
const counted = (c: HomeCategory): HomeCategory => ({ ...c, needs: c.projects.reduce((n, p) => n + p.needs, 0), running: c.projects.reduce((n, p) => n + p.running, 0), failing: c.projects.filter((p) => p.last === "failed").length });

const health = (c: HomeCategory): { state: State; word: string } => {
  const last = c.projects.filter((p) => p.last);
  return c.needs > 0 || c.failing > 0 ? { state: "bad", word: c.needs > 0 ? needLook(c.needs) : `${c.failing} failing` }
    : c.running > 0 ? { state: "run", word: `${c.running} running` }
    : last.length > 0 && last.every((p) => p.last === "succeeded") ? { state: "ok", word: "healthy" } : { state: "idle", word: "no result yet" };
};

export default defineWidget<HomeCategory[]>({
  id: "projects",
  title: "My {Units}",
  question: "How are my Projects doing?",
  sizes: ["m", "l"],
  levels: ["home"],
  controls: { viewing: true },
  live: ["run", "launch"],
  every: 10000,
  load: async (ctx, o) => {
    const data: HomeAnswer = await home(ctx.viewing === "mine" ? "mine" : "all", o.background);
    // For My Projects a Project is the person's when one of its Repositories is in a place they belong to.
    return data.categories
      .map((c) => (ctx.viewing === "team" ? { ...c, projects: c.projects.filter((p) => inTeam(ctx.viewer, p.name)) } : c))
      .filter((c) => c.projects.length > 0)
      .map(counted)
      .sort((a, b) => Number(b.kind === "unit") - Number(a.kind === "unit") || b.needs - a.needs || b.failing - a.failing || a.label.localeCompare(b.label));
  },
  show: {
    kind: "list",
    rows: (list) => list.map((c): RowView => {
      const h = health(c);
      const unit = c.kind === "unit";
      return {
        key: c.id, status: h.state, title: unit ? c.label : terms().say("Not in a {unit}"), href: unit ? `/units/${encodeURIComponent(c.id.replace(/^unit:/, ""))}` : "/repositories",
        detail: `${count(c.projects.length, terms().say("{project}"), terms().say("{projects}"))} · ${h.word}`,
        time: c.projects.some((p) => p.last_at) ? { at: Math.max(...c.projects.map((p) => p.last_at ?? 0)), word: "ago" } : undefined,
      };
    }),
  },
  viewAll: () => "/units",
  empty: "No Project to show here.",
});
