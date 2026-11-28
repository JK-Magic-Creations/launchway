import { useMemo } from "react";
import type { Me } from "../../api";
import type { DashboardItem, WidgetScope } from "../../api/dashboard";
import { useInstallation } from "../../guided/facts";
import type { LaunchLineView } from "../../api/launch";
import type { AttentionItem } from "../../organizeApi";
import { customization, useHomeAnswer } from "./data";
import { extraNeeds, narrowNeeds } from "../../dash/legacy";

/** What the header sentence of Home counts: the same list the Needs you card counts, read once through the shared answer, so setting an entry aside changes both. A null scope (not known yet) asks nothing. */
export function useNeeds(scope: WidgetScope | null, item: Pick<DashboardItem, "settings"> | undefined, me: Me, now: number, loaded: LaunchLineView[] | null) {
  const enabled = scope !== null;
  scope ??= "all";
  const { data, error, reload } = useHomeAnswer(scope, enabled);
  const inst = useInstallation();
  const extra = useMemo(() => extraNeeds(inst, loaded, scope, me, now), [scope, me, inst, loaded, now]);
  const { list, setAside } = data ? narrowNeeds(data, scope, customization(item ?? {}).project, me) : { list: [] as AttentionItem[], setAside: [] as AttentionItem[] };
  return { data, error, reload, extra, list, setAside, total: list.length + extra.length, view: customization(item ?? {}).view };
}

/** "2 things need you · 3 changes on their way": a part that is zero is left out; with neither, a calm sentence. */
export function homeSentence(needs: number, onTheirWay: number): string {
  const parts: string[] = [];
  if (needs > 0) parts.push(`${needs} ${needs === 1 ? "thing needs" : "things need"} you`);
  if (onTheirWay > 0) parts.push(onTheirWay === 1 ? "1 change on its way" : `${onTheirWay} changes on their way`);
  return parts.length ? parts.join(" · ") : "Nothing needs you, and nothing is on its way.";
}

const IN_PROGRESS = new Set(["queued", "pending", "leased", "running", "waiting"]);
/** The changes that are on their way: a Flight that has not finished. */
export const onTheirWay = (lines: { status: string }[] | null): number => (lines ?? []).filter((l) => IN_PROGRESS.has(l.status)).length;

export type Needs = ReturnType<typeof useNeeds>;
