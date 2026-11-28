import Dora from "../bodies/Dora";
import { defineWidget } from "../contract";
import { insightsApi, type InsightDelivery } from "../../insightsApi";



export default defineWidget<{ cur: InsightDelivery | null; prev: InsightDelivery | null; days: number }>({
  id: "metrics",
  title: "Delivery metrics",
  question: "How fast and how safely do we deliver?",
  sizes: ["l", "m"],
  levels: ["home"],
  controls: { period: true, filters: ["repository"] },
  live: ["launch"],
  every: 60000, // a Launch changes the numbers; without the live channel, once a minute
  load: async (ctx, o) => {
    const project = typeof o.settings.filter_project === "string" ? o.settings.filter_project : "";
    const ask = { ...(project ? { flight: project } : {}), days: ctx.period };
    const [a, b] = await Promise.all([insightsApi.get(ask, o.background), insightsApi.get({ ...ask, before: ctx.period }, o.background)]);
    return { cur: a.insights.delivery ?? null, prev: b.insights.delivery ?? null, days: ctx.period };
  },
  count: () => null,
  show: { kind: "body", body: Dora },
  viewAll: () => "/activity/insights",
  empty: "Not enough Launches yet to measure.",
});
