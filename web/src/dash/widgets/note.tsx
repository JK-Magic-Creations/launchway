import { lazy } from "react";
import { defineWidget } from "../contract";

export default defineWidget<null>({
  id: "note",
  title: "Note",
  question: "What does the team want to say here?",
  sizes: ["s", "m", "l"],
  levels: ["home", "project", "application", "environment", "repository", "pipeline"],
  multiple: true,
  settings: { title: { title: "Title", format: "line", max: 80 }, text: { title: "Text", format: "textarea", max: 4000 } },
  load: async () => null,
  show: { kind: "body", body: lazy(() => import("../bodies/Note")) },
  count: () => null,
  empty: "This note is empty.",
});
