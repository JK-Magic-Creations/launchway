import { useState } from "react";
import { useMayChange } from "../app/viewer.ts";
import { Button } from "../kit/Button.tsx";
import { Card } from "../kit/Card.tsx";
import { Facts } from "../kit/Facts.tsx";
import { Graph } from "../kit/Graph.tsx";
import type { GraphEdge, GraphNode } from "../kit/graphLayout.ts";
import { Cell, Grid, Toolbar } from "../kit/layout.tsx";
import { Pill } from "../kit/Pill.tsx";
import { type ListRow, RowList } from "../kit/RowList.tsx";
import { type Choice, SelectField } from "../kit/SelectField.tsx";
import { Time } from "../kit/Time.tsx";
import { projectAddress } from "./addresses.ts";
import type { Component, Portfolio, Project, Relationship, Severity } from "./model.ts";
import { ResultPill } from "./parts.tsx";
import { kindCounts, kindWords, severities } from "./rollup.ts";
import "./projects.css";
import "./relations.surface.css";

const severityWords: Readonly<Record<Severity, string>> = {
  critical: "Critical",
  high: "High",
  medium: "Medium",
  low: "Low",
};

const originWords = { home: "home", found: "found", "by hand": "by hand" } as const;

function componentRow(c: Component): ListRow {
  return {
    id: c.id,
    icon: {
      name:
        c.kind === "repository"
          ? "repository"
          : c.kind === "pipeline"
            ? "pipeline"
            : c.kind === "namespace"
              ? "layers"
              : "folder",
      tone: c.state.tone === "neutral" ? "info" : c.state.tone,
    },
    title: (
      <>
        {c.name} <Pill>{kindWords[c.kind]}</Pill>
        <span className="origin">{originWords[c.origin]}</span>
      </>
    ),
    detail: c.detail,
    end: <Pill tone={c.state.tone}>{c.state.words}</Pill>,
  };
}

/** ComponentsCard lists what makes the project up, by kind, and says how each came to be in it. */
export function ComponentsCard({
  project,
  all = false,
  span,
}: {
  readonly project: Project;
  readonly all?: boolean;
  readonly span?: 8 | 12;
}) {
  const shown = all ? project.components : project.components.slice(0, 4);
  return (
    <Card
      title="Components"
      {...(all
        ? {}
        : { go: { label: `All ${project.components.length}`, to: projectAddress(project.id, "components") } })}
      {...(span === undefined ? {} : { span })}
    >
      <p className="kinds">
        {kindCounts(project.components).map((k) => (
          <span key={k.kind}>
            <strong>{k.count}</strong> {k.words}
          </span>
        ))}
      </p>
      <RowList label={`Components of ${project.name}`} rows={shown.map(componentRow)} />
    </Card>
  );
}

/** AboutCard says who owns the project and where it sits. */
export function AboutCard({
  project,
  productName,
  span,
}: {
  readonly project: Project;
  readonly productName: string | null;
  readonly span?: 4;
}) {
  return (
    <Card title="About" {...(span === undefined ? {} : { span })}>
      <Facts
        items={[
          { name: "Owner", value: project.owner },
          {
            name: "Importance",
            value: (
              <>
                <Pill tone={project.importance === "high" || project.importance === "critical" ? "warn" : "neutral"}>
                  {project.importance[0]?.toUpperCase()}
                  {project.importance.slice(1)}
                </Pill>{" "}
                {project.importanceNote}
              </>
            ),
          },
          {
            name: "Tags",
            value: (
              <span className="tags">
                {project.tags.map((t) => (
                  <span key={t} className="tag">
                    {t}
                  </span>
                ))}
              </span>
            ),
          },
          { name: "Product", value: productName ?? "None" },
          { name: "Support", value: project.support },
          { name: "CMDB", value: project.cmdb.system },
          { name: "Runs in", value: project.runsIn },
          { name: "Links", value: project.urls.join(" · ") },
        ]}
      />
    </Card>
  );
}

/** RunsCard lists the project's newest runs. */
export function RunsCard({ project, span }: { readonly project: Project; readonly span?: 8 | 12 }) {
  return (
    <Card
      title="Recent runs in this project"
      {...(span === undefined ? {} : { span })}
      {...(project.runs.length === 0
        ? {}
        : { go: { label: "Pipelines", to: projectAddress(project.id, "pipelines") } })}
    >
      {project.runs.length === 0 ? (
        <p className="empty-line">No pipeline has run in this project.</p>
      ) : (
        <RowList
          label={`Recent runs of ${project.name}`}
          rows={project.runs.map((r) => ({
            id: r.id,
            lead: (
              <ResultPill
                result={{
                  words: r.status === "passed" ? "Passed" : r.status === "failed" ? "Failed" : "Running",
                  tone: r.status === "passed" ? "ok" : r.status === "failed" ? "bad" : "info",
                }}
              />
            ),
            title: r.pipeline,
            detail: `${r.branch} · ${r.commit} · ${r.note}`,
            code: true,
            end: <Time at={r.at} relative={true} />,
          }))}
        />
      )}
    </Card>
  );
}

/** SecurityCard shows the open findings by severity, the worst of them with where they run, and what the last scan found. */
export function SecurityCard({ project, span }: { readonly project: Project; readonly span?: 4 | 12 }) {
  const s = project.security;
  return (
    <Card title="Security" {...(span === undefined ? {} : { span })}>
      <section aria-label="Open findings by severity">
        <Grid>
          {severities.map((sev) => (
            <Cell key={sev} span={3}>
              <div className={sev === "high" && s.counts[sev] > 0 ? "severity-item hot" : "severity-item"}>
                <b>{s.counts[sev]}</b>
                <span>{severityWords[sev]}</span>
              </div>
            </Cell>
          ))}
        </Grid>
      </section>
      {s.top.length === 0 ? (
        <p className="empty-line">No open findings above low.</p>
      ) : (
        <RowList
          label={`Top findings of ${project.name}`}
          rows={s.top.map((f) => ({
            id: f.id,
            lead: (
              <Pill tone={f.severity === "critical" || f.severity === "high" ? "warn" : "neutral"}>
                {severityWords[f.severity]}
              </Pill>
            ),
            title: f.title,
            detail: f.where,
            end: f.openFor,
          }))}
        />
      )}
      <p className="scan">
        <Pill tone="ok">Secrets: {s.secrets}</Pill>
        <Pill
          tone={s.signed.done === s.signed.total ? "ok" : "warn"}
        >{`Images signed ${s.signed.done} of ${s.signed.total}`}</Pill>
        <Pill tone="ok">Licenses: {s.licenses}</Pill>
        <Pill>
          Last scan <Time at={s.scannedAt} relative={true} />
        </Pill>
      </p>
    </Card>
  );
}

/** graphOf draws the project's links as a graph: the components that a build or a deployment linked, with the ones that have an
 * open finding outlined and the one where it runs marked. */
function graphOf(project: Project): {
  readonly nodes: readonly GraphNode[];
  readonly edges: readonly GraphEdge[];
} {
  const linked = new Set(project.connections.flatMap((c) => [c.from, c.to]));
  const hot = new Set(project.security.top.map((f) => f.componentId));
  const nodes = project.components
    .filter((c) => linked.has(c.id))
    .map((c): GraphNode => {
      const mark = hot.has(c.id) ? "finding" : c.kind === "namespace" ? "runs" : undefined;
      return {
        id: c.id,
        title: c.name,
        subtitle: `${c.kind} · ${c.state.words.toLowerCase()}`,
        ...(mark === undefined ? {} : { mark }),
      };
    });
  const edges = project.connections.map(
    (c): GraphEdge => ({ from: c.from, to: c.to, label: c.label, ...(c.dashed === true ? { dashed: true } : {}) }),
  );
  return { nodes, edges };
}

function GraphLegend() {
  return (
    <p className="legend">
      <span>
        <span className="swatch" aria-hidden="true" />A component
      </span>
      <span>
        <span className="swatch finding" aria-hidden="true" />
        Has an open finding
      </span>
      <span>
        <span className="swatch runs" aria-hidden="true" />
        Where it runs
      </span>
      <span>Every link was recorded by a build or a deployment; none was typed.</span>
    </p>
  );
}

/** GraphCard is the software graph: repository, pipeline, image, where it runs and what it uses. */
export function GraphCard({ project, whole = false }: { readonly project: Project; readonly whole?: boolean }) {
  const { nodes, edges } = graphOf(project);
  return (
    <Card
      title="Software graph"
      span={12}
      {...(whole ? {} : { go: { label: "Open the full graph", to: projectAddress(project.id, "graph") } })}
    >
      {nodes.length === 0 ? (
        <p className="empty-line">No build or deployment has linked the components of this project yet.</p>
      ) : (
        <>
          <Graph label={`Software graph of ${project.name}`} nodes={nodes} edges={edges} />
          <GraphLegend />
        </>
      )}
    </Card>
  );
}

/** EnvironmentsCard says where the project is live and how it is. */
export function EnvironmentsCard({ project, span }: { readonly project: Project; readonly span?: 4 | 6 }) {
  return (
    <Card title="Where it is live" {...(span === undefined ? {} : { span })}>
      {project.environments.length === 0 ? (
        <p className="empty-line">Not deployed anywhere yet.</p>
      ) : (
        <RowList
          label={`Environments of ${project.name}`}
          rows={project.environments.map((e) => ({
            id: e.name,
            title: e.name,
            detail: e.detail,
            end: <Pill tone={e.health === "healthy" ? "ok" : e.health === "failing" ? "bad" : "warn"}>{e.words}</Pill>,
          }))}
        />
      )}
    </Card>
  );
}

const kindChoices: readonly Choice<string>[] = ["depends on", "part of", "runs on", "built from", "deployed to"].map(
  (k) => ({ value: k, label: k }),
);

function Side({ title, items }: { readonly title: string; readonly items: readonly Relationship[] }) {
  return (
    <ul className="map-column" aria-label={title}>
      {items.map((r) => (
        <li key={r.id} className="map-node">
          {r.other}
          <small>{r.note}</small>
        </li>
      ))}
    </ul>
  );
}

/** RelationshipsCard draws what the project depends on and what depends on it, and adds one more in one line. Added here, a
 * relationship is kept on this page only: the server has no operation for it yet. */
export function RelationshipsCard({
  project,
  portfolio,
}: {
  readonly project: Project;
  readonly portfolio: Portfolio;
}) {
  const may = useMayChange();
  const [added, setAdded] = useState<readonly Relationship[]>([]);
  const own = project.components[0]?.id ?? "";
  const [from, setFrom] = useState(own);
  const [kind, setKind] = useState("depends on");
  const targets: readonly Choice<string>[] = [
    ...portfolio.projects
      .filter((p) => p.id !== project.id)
      .map((p) => ({ value: `project:${p.name}`, label: `${p.name} (project)` })),
    ...portfolio.projects
      .filter((p) => p.id !== project.id)
      .flatMap((p) =>
        p.components.map((c) => ({ value: `component:${c.name}:${p.id}`, label: `${c.name} (${p.name})` })),
      ),
  ];
  const [target, setTarget] = useState(targets[0]?.value ?? "");
  const all = [...project.relationships, ...added];
  const left = all.filter((r) => r.direction === "depends on");
  const right = all.filter((r) => r.direction === "used by");
  const componentChoices = project.components.map((c) => ({ value: c.id, label: c.name }));
  const add = () => {
    const picked = targets.find((t) => t.value === target);
    const part = project.components.find((c) => c.id === from);
    if (picked === undefined || part === undefined) {
      return;
    }
    setAdded([
      ...added,
      {
        id: `added-${added.length}`,
        kind,
        direction: "depends on",
        other: picked.label.replace(/ \(.*\)$/, ""),
        note: `${part.name} ${kind}`,
      },
    ]);
  };
  return (
    <Card title="Relationships" span={12}>
      <div className="map">
        <Side title="Depends on" items={left} />
        <div className="map-word">depends on →</div>
        <div className="map-column">
          <div className="map-node here">
            {project.name}
            <small>this project · {project.components.length} components</small>
          </div>
        </div>
        <div className="map-word">← used by</div>
        <Side title="Used by" items={right} />
      </div>
      {may ? (
        <div className="add-relation">
          <Toolbar>
            <SelectField label="Component" value={from} choices={componentChoices} onChange={setFrom} />
            <SelectField label="Relationship" value={kind} choices={kindChoices} onChange={setKind} />
            <SelectField label="Target" value={target} choices={targets} onChange={setTarget} />
            <Button kind="primary" onClick={add} disabled={targets.length === 0}>
              Add a relationship
            </Button>
          </Toolbar>
          <p className="note">
            Kinds: part of · depends on · runs on · built from · deployed to · your own. A relationship added here stays
            on this page until the server can keep it.
          </p>
        </div>
      ) : null}
    </Card>
  );
}
