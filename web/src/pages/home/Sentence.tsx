import type { Me } from "../../api";
import type { DashboardItem, WidgetScope } from "../../api/dashboard";
import { useLaunchLines } from "../../guided/useLaunchLines";
import { homeSentence, onTheirWay, useNeeds } from "./needs";

/** The line under the title of Home: how many things need the person (the count of the Needs you card) and how many changes are on their way. */
export function HomeSentence({ me, now, item, scope }: { me: Me; now: number; item: DashboardItem | undefined; scope: WidgetScope }) {
  const needs = useNeeds(scope, item, me, now);
  const lines = useLaunchLines(30);
  // Until both answers are in, the calm general line: never a count that is about to change.
  if (!needs.data || !lines) return <>Here is what needs you, and what is on its way.</>;
  return <>{homeSentence(needs.total, onTheirWay(lines))}</>;
}
