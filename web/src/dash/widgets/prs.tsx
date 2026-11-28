import { ApiError, call } from "../../api";
import type { InboxItem } from "../../guided/pullNeeds";
import { defineWidget } from "../contract";
import { shared } from "../api";

export default defineWidget<InboxItem[]>({
  id: "prs",
  title: "Open pull requests",
  question: "Which pull requests need attention?",
  sizes: ["m", "l"],
  levels: ["home"],
  every: 30000,
  // With pull requests switched off the server answers 404: nothing waits. Any other failure is a failure, not an empty list.
  load: (_ctx, o) => shared("pulls:inbox", () => call<{ items: InboxItem[] }>("GET", "/api/v1/pulls/inbox", undefined, { background: o.background }), o.background)
    .then((r) => r.items ?? [], (e) => { if (e instanceof ApiError && e.status === 404) return []; throw e; }),
  show: {
    kind: "list",
    rows: (items) => items.map((p) => ({
      key: `${p.repository}#${p.number}:${p.kind}`, status: p.kind === "queue_failed" ? "bad" : "wait", title: `#${p.number} ${p.title}`, href: `/repositories/${p.repository}/pulls/${p.number}`,
      detail: `${p.repository} · ${p.kind.replace(/_/g, " ")} · ${p.why}`,
      primary: { label: p.kind === "review_requested" ? "Review" : "Open", name: `${p.kind === "review_requested" ? "Review" : "Open"} #${p.number} in ${p.repository}`, href: `/repositories/${p.repository}/pulls/${p.number}` },
    })),
  },
  viewAll: () => "/inbox",
  empty: "No pull request waits on you.",
});
