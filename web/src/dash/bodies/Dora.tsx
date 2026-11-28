import type { InsightDelivery } from "../../insightsApi";
import { DoraPanel } from "../../components/DoraPanel";
import type { BodyProps } from "../contract";

/** The four delivery measures of the widget, against the period before. */
export default function Dora({ data }: BodyProps<{ cur: InsightDelivery | null; prev: InsightDelivery | null; days: number }>) {
  return <DoraPanel d={data.cur} prev={data.prev} days={data.days} />;
}
