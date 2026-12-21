import type { Page } from "../app/define.ts";
import { PipelinePage } from "./PipelinePage.tsx";
import { PipelinesList } from "./PipelinesList.tsx";
import { RunPage } from "./RunPage.tsx";

/** The pipeline list is the server's own pipelines and runs and is always there for a person in an Organization. */
export const pipelineListPages: readonly Page[] = [
  {
    path: "/pipelines",
    title: "Pipelines",
    component: PipelinesList,
    access: "member",
    nav: { label: "Pipelines", icon: "pipeline", order: 40, covers: ["/pipelines"] },
  },
];

/** A pipeline's page (its definition, its runs) and a run's page need operations the server does not have yet, so they are there only
 * with sample data on. */
export const pipelineSamplePages: readonly Page[] = [
  { path: "/pipelines/:pipeline", title: "Pipeline", component: PipelinePage, access: "member" },
  { path: "/pipelines/:pipeline/runs/:number", title: "Run", component: RunPage, access: "member" },
];
