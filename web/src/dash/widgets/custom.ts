import { dashboardApi, type WidgetData, type WidgetDef as Entry } from "../../api/dashboard";
import type { AnyWidget, Level } from "../contract";
import Custom from "../bodies/Custom";

/** A custom widget (a definition kept as data) as the shell's widget: its title, sizes and link come from the definition, its
 * rows from what the server reads for this person. Not a file of its own per widget: they are all this one. Slice 6 moves it
 * fully onto the contract (levels, columns, the person's viewing, a preview). */
export function fromCustom(e: Entry): AnyWidget {
  const c = e.custom;
  return {
    id: e.id, title: e.title, question: e.description || "A custom widget.", sizes: e.sizes, levels: ["home"] as Level[],
    live: ["run", "clearance", "launch"], every: 30000,
    load: (_ctx, o) => dashboardApi.customData(e.id, o.background),
    show: { kind: "body", body: Custom },
    count: (d: WidgetData) => (d.view !== "number" ? d.count : null),
    viewAll: () => c?.settings?.link || null,
    empty: "Nothing here.",
  };
}
