import { useState } from "react";
import { Split, Toolbar } from "../kit/layout.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { FilterTabs } from "../kit/FilterTabs.tsx";
import { Pill } from "../kit/Pill.tsx";
import { SearchField } from "../kit/SearchField.tsx";
import { Time } from "../kit/Time.tsx";
import type { PullRequest, PullState, Repository } from "./model.ts";

type Tab = "open" | "waiting" | "mine" | "merged" | "closed";

const stateWords: Readonly<
  Record<PullState, { readonly words: string; readonly tone: "ok" | "warn" | "bad" | "neutral" | "info" }>
> = {
  ready: { words: "Ready to merge", tone: "ok" },
  waiting: { words: "Waiting on you", tone: "warn" },
  blocked: { words: "Blocked", tone: "bad" },
  merged: { words: "Merged", tone: "info" },
  closed: { words: "Closed", tone: "neutral" },
};

function inTab(p: PullRequest, tab: Tab): boolean {
  switch (tab) {
    case "open":
      return p.state === "ready" || p.state === "waiting" || p.state === "blocked";
    case "waiting":
      return p.state === "waiting";
    case "mine":
      return p.mine;
    case "merged":
      return p.state === "merged";
    default:
      return p.state === "closed";
  }
}

/** PullsTab answers, on each row, "can this merge?": its checks, what it does to security and coverage, what it touches in the
 * software graph, and the one thing it waits for. */
export function PullsTab({ repo }: { readonly repo: Repository }) {
  const [tab, setTab] = useState<Tab>("open");
  const [query, setQuery] = useState("");
  const q = query.toLowerCase();
  const shown = repo.pulls.filter((p) => inTab(p, tab) && `${p.title} ${p.author} ${p.from}`.toLowerCase().includes(q));
  const count = (t: Tab) => repo.pulls.filter((p) => inTab(p, t)).length;
  return (
    <>
      <Toolbar>
        <FilterTabs<Tab>
          label="Which pull requests"
          value={tab}
          onChange={setTab}
          options={[
            { id: "open", label: "Open", count: count("open") },
            { id: "waiting", label: "Waiting on me", count: count("waiting") },
            { id: "mine", label: "Mine" },
            { id: "merged", label: "Merged" },
            { id: "closed", label: "Closed" },
          ]}
        />
        <div className="field grow">
          <SearchField label="Filter by title, author or branch" value={query} onChange={setQuery} />
        </div>
      </Toolbar>
      {shown.length === 0 ? (
        <EmptyState title="No pull request here">Nothing matches this tab and filter.</EmptyState>
      ) : (
        <ul className="pull-list" aria-label="Pull requests">
          {shown.map((p) => (
            <li key={p.number} className="pull">
              <Split ratio="2:1">
                <div className="pull-main">
                  <p className="pull-title">
                    {p.title} <span className="pull-number">#{p.number}</span>
                  </p>
                  <p className="branch-line">
                    <code>{p.from}</code> → <code>{p.into}</code> · opened by {p.author}{" "}
                    <Time at={p.openedAt} relative={true} /> · {p.files} files, +{p.added} −{p.removed}
                  </p>
                  <p className="pull-signals">
                    {p.signals.map((s) => (
                      <Pill key={s.words} tone={s.tone}>
                        {s.words}
                      </Pill>
                    ))}
                  </p>
                  <p className="branch-line">{p.touches}</p>
                </div>
                <div className="pull-state">
                  <Pill tone={stateWords[p.state].tone}>{stateWords[p.state].words}</Pill>
                  <span className="branch-line">{p.waitsFor}</span>
                </div>
              </Split>
            </li>
          ))}
        </ul>
      )}
    </>
  );
}
