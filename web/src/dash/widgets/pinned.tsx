import { defineWidget } from "../contract";

/** The address a person may pin: a path on this server, never another site. */
const pathOf = (raw: unknown): string => (typeof raw === "string" && raw.startsWith("/") && !raw.startsWith("//") ? raw : "");

export default defineWidget<{ href: string }>({
  id: "pinned",
  title: "Pinned",
  question: "Which saved view do I come back to?",
  sizes: ["s", "m"],
  levels: ["home", "project", "application", "environment", "repository", "pipeline"],
  multiple: true,
  settings: { title: { title: "Title", format: "line", max: 80 }, href: { title: "Address on this server, such as /pipelines?result=bad", format: "address", max: 300 } },
  load: async (_ctx, o) => ({ href: pathOf(o.settings.href) }),
  count: () => null,
  show: {
    kind: "list",
    rows: ({ href }) => {
      if (!href) return [];
      const [path, query] = href.split("?");
      const words = [...new URLSearchParams(query ?? "").entries()].filter(([k]) => k !== "node").map(([k, v]) => `${k.replace(/_/g, " ")} ${v}`);
      return [{ key: href, title: path, detail: words.length > 0 ? `with ${words.join(", ")}` : undefined, primary: { label: "Open this view", href } }];
    },
  },
  empty: "This saved view has no address on this server. Choose Customize, then Edit.",
});
