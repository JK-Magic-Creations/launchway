import type { Page } from "../app/define.ts";
import { LazyNewPipeline, LazyPipeline, LazyRun, LazySampleRun } from "../app/lazyPages.tsx";
import { PipelinesList } from "./PipelinesList.tsx";

/** The pipeline list is the server's own pipelines and runs and is always there for a person in an Organization. */
export const pipelineListPages: readonly Page[] = [
  {
    path: "/pipelines",
    title: "Pipelines",
    component: PipelinesList,
    access: "member",
    nav: { label: "Pipelines", icon: "pipeline", order: 40, covers: ["/pipelines"] },
  },
  { path: "/new-pipeline", title: "New pipeline", component: LazyNewPipeline, access: "member" },
];

/** The sample page of a run: it shows what the server cannot yet give (tests, coverage, why in a sentence), so it is there only with
 * sample data on. The page of a pipeline is one page in every build. */
export const pipelineSamplePages: readonly Page[] = [
  { path: "/pipelines/:pipeline", title: "Pipeline", component: LazyPipeline, access: "member" },
  { path: "/pipelines/:pipeline/runs/:number", title: "Run", component: LazySampleRun, access: "member" },
];

/** A pipeline's page and a run's page on real data: the runway drawn from the pipeline's file, its recent runs, and a run's steps, log
 * and artifacts, each read from the server's own operations. */
export const pipelineServerPages: readonly Page[] = [
  { path: "/pipelines/:pipeline", title: "Pipeline", component: LazyPipeline, access: "member" },
  { path: "/pipelines/:pipeline/runs/:number", title: "Run", component: LazyRun, access: "member" },
];
