import { useParam } from "../app/router.ts";
import { Card } from "../kit/Card.tsx";
import { EmptyState } from "../kit/EmptyState.tsx";
import { Facts } from "../kit/Facts.tsx";
import { Graph } from "../kit/Graph.tsx";
import type { GraphEdge, GraphNode } from "../kit/graphLayout.ts";
import { Link } from "../kit/Link.tsx";
import { Grid, Page, Split, Stack } from "../kit/layout.tsx";
import { Pill } from "../kit/Pill.tsx";
import { StatTile } from "../kit/StatTile.tsx";
import { type Column, Table } from "../kit/Table.tsx";
import { projectAddress, projectsAddress } from "./addresses.ts";
import type { Portfolio, Product, Project } from "./model.ts";
import { ResultPill, SampleBadge, WithPortfolio } from "./parts.tsx";
import {
  build,
  dependenciesOf,
  live,
  projectsOf,
  securityOf,
  severities,
  uniqueDependencies,
  weekOf,
  worstSeverity,
} from "./rollup.ts";
import "./projects.css";

const columns: readonly Column<Project>[] = [
  {
    heading: "Project",
    cell: (p) => (
      <>
        <Link to={projectAddress(p.id)}>
          <strong>{p.name}</strong>
        </Link>
        <span className="cell-note">{p.summary}</span>
      </>
    ),
  },
  { heading: "Owner", cell: (p) => p.owner.split(" ")[0] ?? p.owner },
  { heading: "Components", cell: (p) => String(p.components.length) },
  { heading: "Pipelines", cell: (p) => <ResultPill result={build(p)} /> },
  {
    heading: "Security and live",
    cell: (p) => {
      const worst = worstSeverity(p.security.counts);
      return (
        <>
          <Pill tone={worst === "critical" || worst === "high" ? "warn" : "neutral"}>
            {worst === null ? "No findings" : `${p.security.counts[worst]} ${worst}`}
          </Pill>{" "}
          <ResultPill result={live(p)} />
        </>
      );
    },
  },
];

function connections(
  product: Product,
  inside: readonly Project[],
): { readonly nodes: readonly GraphNode[]; readonly edges: readonly GraphEdge[] } {
  const deps = uniqueDependencies(inside.flatMap(dependenciesOf));
  const names = new Set(deps.flatMap((d) => [d.from, d.to]));
  const insideNames = new Set(inside.map((p) => p.name));
  const nodes: GraphNode[] = [...names].map((name) => ({
    id: name,
    title: name,
    subtitle: insideNames.has(name) ? `in ${product.name}` : "another product or outside",
    ...(insideNames.has(name) ? { mark: "runs" as const } : {}),
  }));
  return { nodes, edges: deps.map((d) => ({ from: d.from, to: d.to, label: d.label })) };
}

function Content({ product, portfolio }: { readonly product: Product; readonly portfolio: Portfolio }) {
  const inside = projectsOf(portfolio, product);
  const week = weekOf(inside);
  const counts = securityOf(inside);
  const worst = worstSeverity(counts);
  const components = inside.reduce((n, p) => n + p.components.length, 0);
  const graph = connections(product, inside);
  const state = inside.map(live).find((r) => r.tone === "bad") ?? inside.map(live).find((r) => r.tone === "warn");
  return (
    <Page
      crumbs={[{ label: "Projects", to: projectsAddress }]}
      here={product.name}
      title={product.name}
      lead={`${product.summary} Business owner: ${product.owner}.`}
      badge={
        <>
          <Pill>Product</Pill> <SampleBadge />
        </>
      }
    >
      <Stack>
        <Grid>
          <StatTile
            span={3}
            label="Projects"
            value={String(inside.length)}
          >{`${components} components in all`}</StatTile>
          <StatTile span={3} label="Runs, 7 days" value={String(week.passed + week.failed)}>
            <Pill tone="ok">{`${week.passed} passed`}</Pill> {`${week.failed} failed`}
          </StatTile>
          <StatTile
            span={3}
            label="Security"
            value={worst === null ? "0" : String(counts[worst])}
            {...(worst === null ? {} : { unit: worst })}
          >
            {severities.map((s) => `${counts[s]} ${s}`).join(" · ")}
          </StatTile>
          <StatTile span={3} label="Live" value={state === undefined ? "Healthy" : state.words}>
            {inside.length} {inside.length === 1 ? "project" : "projects"} reporting
          </StatTile>
        </Grid>
        <Card title="Projects in this product" span={12} focal={true}>
          {inside.length === 0 ? (
            <EmptyState title="No project in this product yet">Projects you add to it are listed here.</EmptyState>
          ) : (
            <Table caption={`Projects in ${product.name}`} columns={columns} rows={inside} rowKey={(p) => p.id} />
          )}
        </Card>
        <Split ratio="2:1">
          <Card title="How the projects connect" span={8}>
            {graph.nodes.length === 0 ? (
              <p className="empty-line">No project of this product depends on another thing yet.</p>
            ) : (
              <Graph label={`How the projects of ${product.name} connect`} nodes={graph.nodes} edges={graph.edges} />
            )}
            <p className="legend">Open a project for its own graph, down to repository, build, image and workload.</p>
          </Card>
          <Card title="About" span={4}>
            <Facts
              items={[
                { name: "Kind", value: "Product (business application)" },
                { name: "Owner", value: product.owner },
                { name: "CMDB", value: product.cmdb.system },
                {
                  name: "Importance",
                  value: (
                    <Pill
                      tone={product.importance === "high" || product.importance === "critical" ? "warn" : "neutral"}
                    >
                      {product.importance[0]?.toUpperCase() + product.importance.slice(1)}
                    </Pill>
                  ),
                },
              ]}
            />
          </Card>
        </Split>
      </Stack>
    </Page>
  );
}

/** ProductPage is one product: a roll-up of its projects, with the same numbers added up from below. */
export function ProductPage() {
  const id = useParam("product");
  return (
    <WithPortfolio what="the product">
      {(portfolio) => {
        const product = portfolio.products.find((p) => p.id === id);
        return product === undefined ? (
          <Page title="Product not found" badge={<SampleBadge />}>
            <EmptyState title="No product has this name">
              <Link to={projectsAddress}>Back to all projects</Link>.
            </EmptyState>
          </Page>
        ) : (
          <Content product={product} portfolio={portfolio} />
        );
      }}
    </WithPortfolio>
  );
}
