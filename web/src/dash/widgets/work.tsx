import { lazy } from "react";
import { defineWidget } from "../contract";

export default defineWidget<null>({
  id: "work",
  title: "My work items",
  question: "What work is mine?",
  sizes: ["m", "l"],
  levels: ["home"],
  // The body reads its own data (open items, the inbox, what agents did) and says when it could not.
  load: async () => null,
  show: { kind: "body", body: lazy(() => import("../bodies/Work")) },
  count: () => null,
  viewAll: () => "/work",
  empty: "Nothing waits on you in Work.",
});
