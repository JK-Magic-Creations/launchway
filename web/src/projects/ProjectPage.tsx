import { useParam, useQuery } from "../app/router.ts";
import { EmptyState } from "../kit/EmptyState.tsx";
import { Icon } from "../kit/Icon.tsx";
import { Link } from "../kit/Link.tsx";
import { Grid, Page, Split, Stack } from "../kit/layout.tsx";
import { Pill } from "../kit/Pill.tsx";
import { StatTile } from "../kit/StatTile.tsx";
import { Tabs } from "../kit/Tabs.tsx";
import { type ProjectTab, productAddress, projectAddress, projectsAddress, projectTabs } from "./addresses.ts";
import type { Portfolio, Project } from "./model.ts";
import {
  AboutCard,
  ComponentsCard,
  EnvironmentsCard,
  GraphCard,
  RelationshipsCard,
  RunsCard,
  SecurityCard,
} from "./ProjectCards.tsx";
import { ProjectMark, ResultPill, SampleBadge, WithPortfolio } from "./parts.tsx";
import { live, originCounts, severities, worstSeverity } from "./rollup.ts";
import "./projects.css";

const tabWords: Readonly<Record<ProjectTab, string>> = {
  overview: "Overview",
  components: "Components",
  pipelines: "Pipelines",
  deployments: "Deployments",
  security: "Security",
  graph: "Software graph",
};

function tabOf(query: URLSearchParams): ProjectTab {
  const asked = query.get("tab");
  return projectTabs.find((t) => t === asked) ?? "overview";
}

function Tiles({ project }: { readonly project: Project }) {
  const origin = originCounts(project);
  const worst = worstSeverity(project.security.counts);
  const state = live(project);
  const first = project.environments[0];
  return (
    <>
      <StatTile
        span={3}
        label="Components"
        value={String(project.components.length)}
        to={projectAddress(project.id, "components")}
      >
        {`${origin.found} found automatically · ${origin.byHand} added by hand`}
      </StatTile>
      <StatTile
        span={3}
        label="Runs, 7 days"
        value={String(project.week.passed + project.week.failed)}
        to={projectAddress(project.id, "pipelines")}
      >
        <Pill tone="ok">{`${project.week.passed} passed`}</Pill> {`${project.week.failed} failed`}
      </StatTile>
      <StatTile
        span={3}
        label="Live"
        focal={true}
        value={first?.name ?? "Not deployed"}
        to={projectAddress(project.id, "deployments")}
      >
        <ResultPill result={state} /> {first === undefined ? "" : first.detail}
      </StatTile>
      <StatTile
        span={3}
        label="Security"
        value={worst === null ? "0" : String(project.security.counts[worst])}
        {...(worst === null ? {} : { unit: worst })}
        to={projectAddress(project.id, "security")}
      >
        {severities.map((s) => `${project.security.counts[s]} ${s}`).join(" · ")}
      </StatTile>
    </>
  );
}

function Overview({
  project,
  portfolio,
  product,
}: {
  readonly project: Project;
  readonly portfolio: Portfolio;
  readonly product: string | null;
}) {
  return (
    <Stack>
      <Grid>
        <Tiles project={project} />
      </Grid>
      <Split ratio="2:1">
        <Stack>
          <ComponentsCard project={project} span={8} />
          <RunsCard project={project} span={8} />
        </Stack>
        <Stack>
          <AboutCard project={project} productName={product} span={4} />
          <SecurityCard project={project} span={4} />
          <EnvironmentsCard project={project} span={4} />
        </Stack>
      </Split>
      <GraphCard project={project} />
      <RelationshipsCard project={project} portfolio={portfolio} />
    </Stack>
  );
}

function Tab({
  tab,
  project,
  portfolio,
  product,
}: {
  readonly tab: ProjectTab;
  readonly project: Project;
  readonly portfolio: Portfolio;
  readonly product: string | null;
}) {
  switch (tab) {
    case "overview":
      return <Overview project={project} portfolio={portfolio} product={product} />;
    case "components":
      return (
        <Grid>
          <ComponentsCard project={project} all={true} span={12} />
        </Grid>
      );
    case "pipelines":
      return (
        <Grid>
          <RunsCard project={project} span={12} />
        </Grid>
      );
    case "deployments":
      return (
        <Grid>
          <EnvironmentsCard project={project} span={6} />
        </Grid>
      );
    case "security":
      return (
        <Grid>
          <SecurityCard project={project} span={12} />
        </Grid>
      );
    default:
      return (
        <Grid>
          <GraphCard project={project} whole={true} />
        </Grid>
      );
  }
}

function Content({ project, portfolio }: { readonly project: Project; readonly portfolio: Portfolio }) {
  const tab = tabOf(useQuery());
  const product = portfolio.products.find((p) => p.id === project.productId) ?? null;
  const count = (k: string) => project.components.filter((c) => c.kind === k).length;
  const counts: Readonly<Record<ProjectTab, number | undefined>> = {
    overview: undefined,
    components: project.components.length,
    pipelines: count("pipeline"),
    deployments: project.environments.length,
    security: project.security.top.length,
    graph: undefined,
  };
  return (
    <Page
      crumbs={[
        { label: "Projects", to: projectsAddress },
        ...(product === null ? [] : [{ label: product.name, to: productAddress(product.id) }]),
      ]}
      here={project.name}
      title={project.name}
      lead={project.summary}
      mark={<ProjectMark name={project.name} mark={project.mark} large={true} />}
      badge={
        <>
          {project.starred ? (
            <span className="starred">
              <Icon name="star" />
              <span className="visually-hidden">Starred</span>
            </span>
          ) : null}
          <SampleBadge />
        </>
      }
    >
      <Tabs
        label={`${project.name} sections`}
        current={tab}
        tabs={projectTabs.map((t) => {
          const n = counts[t];
          return {
            id: t,
            label: tabWords[t],
            to: projectAddress(project.id, t),
            ...(n === undefined ? {} : { count: n }),
          };
        })}
      />
      <Tab tab={tab} project={project} portfolio={portfolio} product={product?.name ?? null} />
    </Page>
  );
}

/** ProjectPage is one project: tabs for its parts, and an overview that sums them up. */
export function ProjectPage() {
  const id = useParam("project");
  return (
    <WithPortfolio what="the project">
      {(portfolio) => {
        const project = portfolio.projects.find((p) => p.id === id);
        return project === undefined ? (
          <Page title="Project not found" badge={<SampleBadge />}>
            <EmptyState title="No project has this name">
              <Link to={projectsAddress}>Back to all projects</Link>.
            </EmptyState>
          </Page>
        ) : (
          <Content project={project} portfolio={portfolio} />
        );
      }}
    </WithPortfolio>
  );
}
