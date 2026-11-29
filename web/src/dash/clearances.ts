import { call, type Approval } from "../api";
import type { Context } from "./contract";
import { toQuery } from "./context";
import { shared } from "./once";

/** The Clearances for a context. The period and the branch mean nothing to them, so the same viewing and entity share one read
 * whoever asks: the Clearances widget, the sentence under Home's title and the sidebar badge. */
export const clearances = (ctx: Pick<Context, "viewing" | "project" | "repository" | "application" | "environment" | "pipeline" | "period" | "branch">, background: boolean): Promise<Approval[]> => {
  const q = toQuery({ ...ctx, period: undefined as never, branch: undefined });
  const url = `/api/v1/approvals?${q}`;
  return shared(url, () => call<Approval[]>("GET", url, undefined, { background }), background);
};
