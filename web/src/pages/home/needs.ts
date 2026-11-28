import { useMemo } from "react";
import type { Me } from "../../api";
import type { DashboardItem, WidgetScope } from "../../api/dashboard";
import { useInstallation, type Installation } from "../../guided/facts";
import { needsYou } from "../../guided/needs";
import type { LaunchLineView } from "../../api/launch";
import type { AttentionItem, HomeAnswer } from "../../organizeApi";
import { byScope, customization, narrow, useHomeAnswer } from "./data";

/** What the Needs you card lists for a scope and the filters of its item: the server's answer narrowed (TEMPORARY, in the browser until the server does it), and the entries set aside. */
export function narrowNeeds(data: HomeAnswer, scope: WidgetScope, item: Pick<DashboardItem, "settings"> | undefined, me: Me) {
  const cz = customization(item ?? {});
  return { list: narrow(cz, byScope(scope, me, data.needs, (n) => n.project), (n) => n.project), setAside: byScope(scope, me, data.dismissed, (n) => n.project) };
}

/** What only the browser can read: an unhealthy application, a runner that does not answer. Under Mine only an administrator sees them. */
export function extraNeeds(inst: Pick<Installation, "projects" | "approvals" | "runners" | "applications">, lines: LaunchLineView[] | null, scope: WidgetScope, me: Me, now: number) {
  if (scope === "mine" && !me.admin) return [];
  return needsYou({ projects: inst.projects, approvals: inst.approvals, runners: inst.runners, applications: inst.applications, me }, lines ?? [], now).filter((n) => !/^(run|approval):/.test(n.key));
}

/** What the header sentence of Home counts: the same list the Needs you card counts, read once through the shared answer, so setting an entry aside changes both. A null scope (not known yet) asks nothing. */
export function useNeeds(scope: WidgetScope | null, item: Pick<DashboardItem, "settings"> | undefined, me: Me, now: number, loaded: LaunchLineView[] | null) {
  const enabled = scope !== null;
  scope ??= "all";
  const { data, error, reload } = useHomeAnswer(scope, enabled);
  const inst = useInstallation();
  const extra = useMemo(() => extraNeeds(inst, loaded, scope, me, now), [scope, me, inst, loaded, now]);
  const { list, setAside } = data ? narrowNeeds(data, scope, item, me) : { list: [] as AttentionItem[], setAside: [] as AttentionItem[] };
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
