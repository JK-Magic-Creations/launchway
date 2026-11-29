import { api } from "../../api";
import { checklist, nextStep, type Next } from "../../guided/derive";
import { defineWidget } from "../contract";
import { shared } from "../api";

export default defineWidget<Next>({
  id: "setup",
  title: "Finish setting up",
  question: "What is the next setup step?",
  sizes: ["s", "m"],
  levels: ["home"],
  who: "administrator",
  hideWhenEmpty: true,
  live: ["run"],
  every: 30000,
  load: async (ctx, o) => {
    if (!ctx.viewer.admin) return nextStep([]);
    const bg = o.background;
    const [projects, runs, runners, environments] = await Promise.all([
      shared("projects", () => api.projects(bg), bg), shared("runs:50", () => api.runs({ limit: 50 }, bg), bg),
      ctx.viewer.runners ? shared("runners", () => api.runners(bg), bg) : Promise.resolve([]), shared("environments", () => api.environments(bg), bg),
    ]);
    return nextStep(checklist(ctx.viewer, { projects, runs, runners, environments }));
  },
  count: () => null,
  show: {
    kind: "list",
    rows: (n) => (n.item ? [{
      key: n.item.id, status: "wait", title: `Next: ${n.item.title}`, detail: `${n.done} of ${n.total} done · ${n.item.why}`,
      progress: Math.round((100 * n.done) / Math.max(n.total, 1)), primary: { label: n.item.button, href: n.item.href },
    }] : []),
  },
  empty: "You are all set up.",
});
