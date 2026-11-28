import { navigate } from "../router";

export type RepoTabId = "overview" | "code" | "commits" | "branches" | "tags" | "search" | "pulls" | "pipelines" | "flights" | "releases" | "dependencies" | "security" | "tests" | "insights" | "graph" | "mirrors" | "history" | "settings";

// The tabs of a repository, in the order of the design. The smaller pages (tags, search, dependencies, graph, mirrors,
// imported history) belong to one of them and keep it lit.
const TABS: [string, string, string][] = [
  ["overview", "Overview", ""], ["code", "Code", "code"], ["commits", "Commits", "commits"], ["branches", "Branches", "branches"],
  ["pulls", "Pull requests", "pulls"], ["pipelines", "Pipelines", "pipelines"], ["flights", "Flights", "flights"], ["releases", "Releases", "releases"],
  ["security", "Security", "security"], ["tests", "Tests", "tests"], ["insights", "Insights", "insights"], ["settings", "Settings", "settings"],
];
export const PARENT_TAB: Partial<Record<RepoTabId, string>> = { tags: "branches", search: "code", dependencies: "insights", graph: "insights", mirrors: "settings", history: "settings" };

export const TAB_LABEL: Record<string, string> = Object.fromEntries(TABS.map(([id, label]) => [id, label]));
export interface TabCounts { pulls?: number; security?: number }

/** The one tab bar of a repository: every page of it shows the same tabs, so no page is a dead end. */
export function RepoTabs({ path, on, counts }: { path: string; on?: RepoTabId; counts?: TabCounts }) {
  const lit = on ? (PARENT_TAB[on] ?? on) : "";
  return (
    <nav className="tabs" aria-label="Repository">
      {TABS.map(([id, label, sub]) => {
        const href = `/repositories/${path}${sub ? "/" + sub : ""}`;
        return (
          <a key={id} href={href} className={"tab" + (lit === id ? " tab-on" : "")} aria-current={lit === id ? "page" : undefined}
            onClick={(e) => { if (!e.metaKey && !e.ctrlKey && !e.shiftKey && e.button === 0) { e.preventDefault(); navigate(href); } }}>{label}{counts && (id === "pulls" || id === "security") && counts[id] ? <span className="tab-n"> {counts[id]}</span> : null}</a>
        );
      })}
    </nav>
  );
}
