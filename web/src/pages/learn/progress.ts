import type { Reads } from "../home/reads.ts";
import type { Section } from "../home/useSection.ts";
import type { Lesson } from "./lessons.ts";

export type Progress = "done" | "todo" | "unknown";

function judge<T>(s: Section<T>, isDone: (v: T) => boolean): Progress {
  if (s.state === "done") {
    return isDone(s.value) ? "done" : "todo";
  }
  return s.state === "loading" ? "todo" : "unknown";
}

const rules: Readonly<Record<Lesson["id"], (r: Reads) => Progress>> = {
  repository: (r) => judge(r.repositories, (v) => v.items.length > 0),
  ssh: (r) => judge(r.sshKeys, (n) => n >= 1),
  // A pushed repository was changed after it was made; the server says nothing more of a push.
  push: (r) =>
    r.repositories.state === "done"
      ? judge(r.repositories, (v) => v.items.some((x) => x.updated_at > x.created_at))
      : "unknown",
  pipeline: (r) => judge(r.runs, (v) => v.pipelines > 0),
  run: (r) => judge(r.runs, (v) => v.runs.length > 0),
  "deploy-key": (r) => judge(r.deployKeys, (n) => n >= 1),
  member: (r) => judge(r.members, (v) => v.count >= 2),
  station: (r) => judge(r.stations, (v) => v.stations.some((s) => s.revoked_at === undefined)),
};

/** progressOf judges a lesson from what the server holds, where an operation says: repositories, SSH keys, pipelines and runs, deploy
 * keys, members and Stations. What no operation tells is "unknown" until one does. */
export function progressOf(id: Lesson["id"], r: Reads): Progress {
  return rules[id](r);
}
