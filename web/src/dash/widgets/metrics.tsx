import Dora from "../bodies/Dora";
import { defineWidget } from "../contract";
import { insightsApi, type InsightDelivery } from "../../insightsApi";



export default defineWidget<{ cur: InsightDelivery | null; prev: InsightDelivery | null; days: number }>({
  id: "metrics",
  title: "Delivery metrics",
  question: "How fast and how safely do we deliver?",
  sizes: ["l", "m"],
  levels: ["home", "project", "application", "environment"],
  // The delivery measures are the team's, not a person's: under Mine the server counts My Projects, and the header says so.
  controls: { viewing: true, period: true, filters: ["repository"] },
  note: (ctx) => (ctx.viewing === "mine" ? "Your Projects" : null),
  live: ["launch"],
  every: 60000, // a Launch changes the numbers; without the live channel, once a minute
  load: async (ctx, o) => {
    const ask = { view: ctx.viewing, project: ctx.repository, unit: ctx.project, application: ctx.application, environment: ctx.environment, days: ctx.period };
    const [a, b] = await Promise.all([insightsApi.get(ask, o.background), insightsApi.get({ ...ask, before: ctx.period }, o.background)]);
    return { cur: a.insights.delivery ?? null, prev: b.insights.delivery ?? null, days: ctx.period };
  },
  show: { kind: "body", body: Dora },
  viewAll: () => "/activity/insights",
  empty: "Not enough Launches yet to measure.",
});
