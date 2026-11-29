import { lazy } from "react";
import { api, type DeploymentView } from "../api";
import "../apiRollback"; // adds the rollback fields to DeploymentView
import { canOperate } from "../auth";
import { organizeApi } from "../organizeApi";
import { terms } from "../terms";
import Rerun from "./bodies/Rerun";
import type { Action, Context } from "./contract";

// The actions more than one widget offers. Each is the call the Flight's own page makes, so the same checks apply.


export const mayOperate = (ctx: Context, project: string) => canOperate(ctx.viewer, project) || !!ctx.viewer.admin;

/** Cancel a Flight that is in the air. */
export const cancelFlight = (r: { id: string; project: string; number: number }): Action => {
  const name = `${r.project} #${r.number}`;
  return {
    label: "Cancel", name: `Cancel ${name}`,
    confirm: { title: `Cancel ${name}?`, go: "Cancel the Flight", danger: true, body: terms().say("The steps of this {run} that are running are told to stop, and the steps after them are skipped. It cannot be undone, but you can run it again from its page.") },
    run: async () => { await api.cancel(r.id); return { text: terms().say(`Cancel asked for ${name}. Steps that already finished stay finished.`), href: `/runs/${r.id}` }; },
  };
};

/** Re-run failed steps of a Flight: the server's plan says what would run and what is reused, then a new Flight starts. */
export const rerunFailed = (r: { id: string; project: string; number: number }): Action => ({
  label: "Re-run failed steps", name: `Re-run failed steps of ${r.project} #${r.number}`, dialog: Rerun, arg: r,
});

export const seeWhy = (href: string): Action => ({ label: "See why", href });
export const snooze = (key: string): Action => ({ removes: true, label: "Snooze a day", run: async () => { await organizeApi.dismiss(key, 24); return "Snoozed for a day."; } });
export const setAside = (key: string): Action => ({ removes: true, label: "Set aside", run: async () => { await organizeApi.dismiss(key, 0); return "Set aside."; } });
export const bringBack = (key: string): Action => ({ removes: true, label: "Bring back", run: async () => { await organizeApi.restore(key); return "Brought back."; } });

const RollbackBody = lazy(() => import("./bodies/Rollback"));

/** Roll back on a Launch: only what the server offers (what to restore, whether it will work, whether it needs a reason or an
 * emergency review), each with its own confirmation. Where it offers nothing, nothing is listed. */
export const rollbackActions = (d: DeploymentView): Action[] => {
  const a = d.actions?.find((x) => x.name === "rollback");
  const first = a?.targets?.[0];
  if (!a || !first || !(a.available || a.queueable)) return [];
  const unit = { project: d.project, service: d.service, environment: d.environment };
  const name = `${d.project} → ${d.environment}`;
  const act = (label: string, said: string, pick: boolean, queue: boolean): Action => ({ label, name: said, dialog: RollbackBody, arg: { action: a, unit, pick, queue } });
  return a.available
    ? [act(`${terms().say("{Rollback:do}")}: ${first.version}`, `${terms().say("{Rollback:do}")} ${name} to ${first.version}`, false, false),
      ...((a.targets?.length ?? 0) > 1 ? [act(`${terms().say("{Rollback:do}")}: another version…`, `${terms().say("{Rollback:do}")} ${name} to another version`, true, false)] : [])]
    : [act(terms().say("Queue the {rollback}"), `${terms().say("Queue the {rollback}")} of ${name}`, false, true)];
};
