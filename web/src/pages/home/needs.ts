import { useMemo } from "react";
import type { Me } from "../../api";
import type { DashboardItem, WidgetScope } from "../../api/dashboard";
import { useInstallation } from "../../guided/facts";
import { needsYou } from "../../guided/needs";
import type { LaunchLineView } from "../../api/launch";
import type { AttentionItem } from "../../organizeApi";
import { byScope, customization, narrow, useHomeAnswer } from "./data";

/** What the Needs you card lists, and the count it shows: the server's answer for the card's scope and filters, plus what only the browser
 * can read (an unhealthy application, a runner that does not answer). Home reads it once and hands the result to the card and to the header sentence, so an entry set aside changes both. A null scope (not known yet) asks nothing. */
export function useNeeds(scope: WidgetScope | null, item: Pick<DashboardItem, "settings"> | undefined, me: Me, now: number, loaded: LaunchLineView[] | null) {
  const enabled = scope !== null;
  scope ??= "all";
  const { data, error, reload } = useHomeAnswer(scope, enabled);
  const inst = useInstallation();
  const extra = useMemo(() => {
    const lines = loaded ?? [];
    if (scope === "mine" && !me.admin) return [];
    return needsYou({ projects: inst.projects, approvals: inst.approvals, runners: inst.runners, applications: inst.applications, me }, lines, now).filter((n) => !/^(run|approval):/.test(n.key));
  }, [scope, me, inst.projects, inst.approvals, inst.runners, inst.applications, loaded, now]);
  const cz = customization(item ?? {});
  const list: AttentionItem[] = data ? narrow(cz, byScope(scope, me, data.needs, (n) => n.project), (n) => n.project) : [];
  const setAside: AttentionItem[] = data ? byScope(scope, me, data.dismissed, (n) => n.project) : [];
  return { data, error, reload, extra, list, setAside, total: list.length + extra.length, view: cz.view };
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
