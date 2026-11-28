import { api } from "../api";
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
