import { useEffect, useState } from "react";
import type { Context } from "./contract";

/** The columns of the grid at this width: four, two on a tablet, one on a phone. */
const columns = (): number => (typeof matchMedia !== "function" ? 4 : matchMedia("(max-width: 640px)").matches ? 1 : matchMedia("(max-width: 1100px)").matches ? 2 : 4);

export function useColumns(): number {
  const [n, set] = useState(columns);
  useEffect(() => {
    const on = () => set(columns());
    window.addEventListener("resize", on);
    return () => window.removeEventListener("resize", on);
  }, []);
  return n;
}

/** What a context says to the server: the one set of query parameters every endpoint a widget reads takes (the machine keys
 * are `unit` for a Project and `project` for a Repository). The server decides what Mine, My Projects and Everything mean;
 * nothing here filters. Empty values are left out. */
export function toQuery(ctx: Pick<Context, "viewing" | "project" | "repository" | "application" | "environment" | "pipeline" | "period" | "branch">, extra: Record<string, string | number | undefined> = {}): URLSearchParams {
  const q = new URLSearchParams();
  const put = (k: string, v: string | number | undefined) => { if (v !== undefined && v !== "") q.set(k, String(v)); };
  put("view", ctx.viewing);
  put("unit", ctx.project);
  put("project", ctx.repository);
  put("application", ctx.application);
  put("environment", ctx.environment);
  put("pipeline", ctx.pipeline);
  put("branch", ctx.branch);
  put("days", ctx.period);
  for (const [k, v] of Object.entries(extra)) put(k, v);
  return q;
}
