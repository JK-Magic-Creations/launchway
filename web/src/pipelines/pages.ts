import type { Page } from "../app/define.ts";
import { LazyPipeline, LazyRun, LazySamplePipeline, LazySampleRun } from "../app/lazyPages.tsx";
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
];

/** The sample pages of a pipeline (its definition with an editor, its runs) and of a run: they show what the server cannot yet give
 * (saving the file, tests, coverage), so they are there only with sample data on. */
export const pipelineSamplePages: readonly Page[] = [
  { path: "/pipelines/:pipeline", title: "Pipeline", component: LazySamplePipeline, access: "member" },
  { path: "/pipelines/:pipeline/runs/:number", title: "Run", component: LazySampleRun, access: "member" },
];

/** A pipeline's page and a run's page on real data: the runway drawn from the pipeline's file, its recent runs, and a run's steps, log
 * and artifacts, each read from the server's own operations. They are there in every build that does not show sample data, and the
 * sample pages above stand in their place when it does. */
export const pipelineServerPages: readonly Page[] = [
  { path: "/pipelines/:pipeline", title: "Pipeline", component: LazyPipeline, access: "member" },
  { path: "/pipelines/:pipeline/runs/:number", title: "Run", component: LazyRun, access: "member" },
];
