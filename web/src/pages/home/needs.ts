import { useMemo } from "react";
import type { Me } from "../../api";
import type { DashboardItem, WidgetScope } from "../../api/dashboard";
import { useInstallation } from "../../guided/facts";
import type { LaunchLineView } from "../../api/launch";
import type { AttentionItem } from "../../organizeApi";
import { customization, extraNeeds, narrowNeeds, useHomeAnswer } from "../../dash/legacy";
import { terms } from "../../terms";

/** What the header sentence of Home counts: the same list the Needs you card counts, read once through the shared answer, so setting an entry aside changes both. A null scope (not known yet) asks nothing. */
export function useNeeds(scope: WidgetScope | null, item: Pick<DashboardItem, "settings"> | undefined, me: Me, now: number, loaded: LaunchLineView[] | null) {
  const enabled = scope !== null;
  scope ??= "all";
  const { data, error, reload } = useHomeAnswer(scope, enabled);
  const inst = useInstallation();
  const extra = useMemo(() => extraNeeds(inst, loaded, scope, me, now), [scope, me, inst, loaded, now]);
  const { list, setAside, waiting } = data ? narrowNeeds(data, scope, customization(item ?? {}).project, me) : { list: [] as AttentionItem[], setAside: [] as AttentionItem[], waiting: 0 };
  return { data, error, reload, extra, list, setAside, waiting, total: list.length + extra.length, view: customization(item ?? {}).view };
}

/** "2 things need you · 1 Clearance waits on you": a part that is zero is left out; with neither, a calm sentence. The things are
 * what the Needs you card counts; the Clearances are the ones the server says wait on the person (the Clearances card lists them). */
export function homeSentence(needs: number, waiting: number): string {
  const parts: string[] = [];
  if (needs > 0) parts.push(`${needs} ${needs === 1 ? "thing needs" : "things need"} you`);
  if (waiting > 0) parts.push(`${waiting} ${terms().say(waiting === 1 ? "{Clearance}" : "{Clearances}")} ${waiting === 1 ? "waits" : "wait"} on you`);
  return parts.length ? parts.join(" · ") : "Nothing needs you.";
}

export type Needs = ReturnType<typeof useNeeds>;
