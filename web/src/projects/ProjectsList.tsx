import { type ReactNode, useState } from "react";
import { EmptyState } from "../kit/EmptyState.tsx";
import { FilterTabs } from "../kit/FilterTabs.tsx";
import { Icon } from "../kit/Icon.tsx";
import { Link } from "../kit/Link.tsx";
import { Page, Row, Stack, Toolbar } from "../kit/layout.tsx";

import { Pill } from "../kit/Pill.tsx";
import { SearchField } from "../kit/SearchField.tsx";
import { SelectField } from "../kit/SelectField.tsx";
import { Time } from "../kit/Time.tsx";
import { productAddress, projectAddress } from "./addresses.ts";
import type { Portfolio, Product, Project } from "./model.ts";
import { ProjectMark, ResultPill, SampleBadge, WithPortfolio } from "./parts.tsx";
import {
  build,
  countOf,
  type Filter,
  filterProjects,
  groupByProduct,
  live,
  needsAttention,
  type Sort,
  sortProjects,
} from "./rollup.ts";
import "./projects.css";

function Cell({ value, note }: { readonly value: ReactNode; readonly note: ReactNode }) {
  return (
    <span>
      <span className="cell-value">{value}</span>
      <span className="cell-note">{note}</span>
    </span>
  );
}

function ProjectRow({ project }: { readonly project: Project }) {
  const repositories = countOf(project, "repository");
  const runs = project.week.passed + project.week.failed;
  return (
    <li>
      <Row columns={5} to={projectAddress(project.id)}>
        <span className="project-id">
          <ProjectMark name={project.name} mark={project.mark} />
          <span>
            <span className="project-name">
              {project.name}
              {project.starred ? (
                <>
                  <Icon name="star" />
                  <span className="visually-hidden">Starred</span>
                </>
              ) : null}
            </span>
            <p>{project.summary}</p>
          </span>
        </span>
        <Cell value={project.owner.split(" ")[0]} note="Owner" />
        <Cell
          value={`${repositories} ${repositories === 1 ? "repository" : "repositories"}`}
          note={
            <>
              <ResultPill result={build(project)} />
              {runs === 0 ? null : `${runs} runs this week`}
            </>
          }
        />
        <Cell
          value={project.environments.map((e) => e.name).join(" · ") || "Not deployed"}
          note={<ResultPill result={live(project)} />}
        />
        <Cell value={<Time at={project.lastActivity.at} relative={true} />} note={project.lastActivity.what} />
      </Row>
    </li>
  );
}

function GroupHead({ product, count }: { readonly product: Product | null; readonly count: number }) {
  if (product === null) {
    return (
      <div className="group-head">
        <h2>Not in a product</h2>
      </div>
    );
  }
  return (
    <div className="group-head">
      <h2>
        <Link to={productAddress(product.id)}>{product.name}</Link>
      </h2>
      <small>{`product · ${count} ${count === 1 ? "project" : "projects"} · business owner ${product.owner.split(" ")[0]}`}</small>
      <span className="group-cmdb">{product.cmdb.linked ? "CMDB linked" : "Not in the CMDB"}</span>
    </div>
  );
}

/** The repositories that belong to no project yet, as one line at the end of the list: nothing can be done with them here. */
function Unsorted({ count }: { readonly count: number }) {
  return (
    <li>
      <Row columns={5}>
        <span className="project-id">
          <ProjectMark name="none" mark="–" />
          <span>
            <span className="project-name">No project yet</span>
            <p>{`${count} repositories are not in a project.`}</p>
          </span>
        </span>
        <span />
        <Cell value={`${count} repositories`} note={<Pill>Unsorted</Pill>} />
      </Row>
    </li>
  );
}

function Groups({
  portfolio,
  grouped,
  shown,
  showUnsorted,
}: {
  readonly portfolio: Portfolio;
  readonly grouped: boolean;
  readonly shown: readonly Project[];
  readonly showUnsorted: boolean;
}) {
  const groups = grouped ? groupByProduct(portfolio, shown) : [{ id: "all", product: null, projects: shown }];
  const loose = showUnsorted && portfolio.unsorted > 0;
  const withUnsorted = grouped && loose && !groups.some((g) => g.product === null);
  const all = withUnsorted ? [...groups, { id: "none", product: null, projects: [] as readonly Project[] }] : groups;
  return (
    <Stack gap="loose">
      {all.map((g, i) => (
        <section key={g.id} aria-label={g.product?.name ?? (grouped ? "Not in a product" : "All projects")}>
          {grouped ? <GroupHead product={g.product} count={g.projects.length} /> : null}
          <ul
            className="project-list"
            {...(i === 0 ? { "data-kit": "focal", "data-weight": "focal", "data-focal": "" } : {})}
          >
            {g.projects.map((p) => (
              <ProjectRow key={p.id} project={p} />
            ))}
            {grouped && g.product === null && loose ? <Unsorted count={portfolio.unsorted} /> : null}
          </ul>
        </section>
      ))}
    </Stack>
  );
}

function List({ portfolio }: { readonly portfolio: Portfolio }) {
  const [tab, setTab] = useState<Filter>("all");
  const [query, setQuery] = useState("");
  const [grouped, setGrouped] = useState<"product" | "none">("product");
  const [sort, setSort] = useState<Sort>("activity");
  const live = portfolio.projects.filter((p) => !p.archived);
  const shown = sortProjects(filterProjects(portfolio.projects, tab, query), sort);
  const showUnsorted = tab === "all" && query === "";
  return (
    <>
      <Toolbar>
        <FilterTabs<Filter>
          label="Which projects"
          value={tab}
          onChange={setTab}
          options={[
            { id: "all", label: "All", count: live.length },
            { id: "mine", label: "Mine" },
            { id: "starred", label: "Starred" },
            {
              id: "attention",
              label: "Needs attention",
              count: portfolio.projects.filter((p) => !p.archived && needsAttention(p)).length,
            },
            { id: "archived", label: "Archived" },
          ]}
        />
        <div className="field grow">
          <SearchField label="Filter by name, owner or tag" value={query} onChange={setQuery} />
        </div>
        <SelectField
          label="Group"
          value={grouped}
          onChange={setGrouped}
          choices={[
            { value: "product", label: "By product" },
            { value: "none", label: "No grouping" },
          ]}
        />
        <SelectField
          label="Sort"
          value={sort}
          onChange={setSort}
          choices={[
            { value: "activity", label: "Last activity" },
            { value: "name", label: "Name" },
          ]}
        />
      </Toolbar>
      {shown.length === 0 && !(showUnsorted && portfolio.unsorted > 0) ? (
        <EmptyState title="No project matches">Clear the filter, or choose another tab.</EmptyState>
      ) : (
        <Groups portfolio={portfolio} grouped={grouped === "product"} shown={shown} showUnsorted={showUnsorted} />
      )}
    </>
  );
}

/** ProjectsList is every project of the Organization, searchable, under the product each belongs to, with how it is doing on every row. */
export function ProjectsList() {
  return (
    <Page
      title="Projects"
      lead="A project is one service or system: its components, its pipelines, where it runs and who owns it. Products group projects."
      badge={<SampleBadge />}
    >
      <WithPortfolio what="the projects">{(portfolio) => <List portfolio={portfolio} />}</WithPortfolio>
    </Page>
  );
}
