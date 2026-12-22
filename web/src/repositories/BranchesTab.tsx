import { useState } from "react";
import { BranchBar } from "../kit/BranchBar.tsx";
import { FilterTabs } from "../kit/FilterTabs.tsx";
import { Link } from "../kit/Link.tsx";
import { Toolbar } from "../kit/layout.tsx";
import { Pill } from "../kit/Pill.tsx";
import { SearchField } from "../kit/SearchField.tsx";
import { Time } from "../kit/Time.tsx";
import { repositoryAddress } from "./addresses.ts";
import type { Branch, Repository } from "./model.ts";

type Tab = "all" | "mine" | "active" | "stale" | "findings";

function keep(b: Branch, tab: Tab): boolean {
  switch (tab) {
    case "all":
      return true;
    case "mine":
      return b.mine;
    case "active":
      return !b.stale;
    case "stale":
      return b.stale;
    default:
      return b.findings;
  }
}

function Row({ repo, branch }: { readonly repo: Repository; readonly branch: Branch }) {
  return (
    <tr>
      <td data-heading="Branch">
        <Link to={repositoryAddress(repo.name, "code", branch.name)}>
          <code>{branch.name}</code>
        </Link>{" "}
        {branch.isDefault ? <Pill>default</Pill> : null}
        <span className="branch-line">
          {branch.commit.subject} · {branch.commit.author} · <Time at={branch.commit.at} relative={true} />
        </span>
      </td>
      <td data-heading="Behind · ahead of main">
        {branch.isDefault ? "—" : `${branch.behind} behind · ${branch.ahead} ahead`}
      </td>
      <BranchBar view={branch.view} as="cells" />
    </tr>
  );
}

/** BranchesTab is one row per branch, each with the same status the Code page shows for the branch picked. */
export function BranchesTab({ repo }: { readonly repo: Repository }) {
  const [tab, setTab] = useState<Tab>("all");
  const [query, setQuery] = useState("");
  const shown = repo.branches.filter((b) => keep(b, tab) && b.name.toLowerCase().includes(query.toLowerCase()));
  return (
    <>
      <Toolbar>
        <FilterTabs<Tab>
          label="Which branches"
          value={tab}
          onChange={setTab}
          options={[
            { id: "all", label: "All", count: repo.branches.length },
            { id: "mine", label: "Mine" },
            { id: "active", label: "Active" },
            { id: "stale", label: "Stale" },
            { id: "findings", label: "With findings", count: repo.branches.filter((b) => b.findings).length },
          ]}
        />
        <div className="field grow">
          <SearchField label="Filter branches" value={query} onChange={setQuery} />
        </div>
      </Toolbar>
      <div className="table-box">
        <table className="branch-table">
          <caption className="visually-hidden">Branches of {repo.name}</caption>
          <thead>
            <tr>
              <th scope="col">Branch</th>
              <th scope="col">Behind · ahead of main</th>
              <th scope="col">Pipelines</th>
              <th scope="col">Tests · coverage</th>
              <th scope="col">Security</th>
              <th scope="col">Live</th>
              <th scope="col">Pull request</th>
            </tr>
          </thead>
          <tbody>
            {shown.map((b) => (
              <Row key={b.name} repo={repo} branch={b} />
            ))}
          </tbody>
        </table>
      </div>
    </>
  );
}
