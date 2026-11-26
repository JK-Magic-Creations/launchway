import { call, type RunSummary } from "./api";

/** One pipeline file of a repository, as GET /api/v1/projects/{name}/pipelines lists it. */
export interface PipelineInfo {
  /** Empty for the default pipeline, else the file's name in .launchway/pipelines/. */
  key: string;
  path: string;
  name: string;
  triggers: string[];
  /** Why the file cannot be used; absent when it can. */
  problem?: string;
}

/** The repository's pipeline files at the tip of a branch (the default branch when ref is empty). */
export const pipelineList = (project: string, ref = "") =>
  call<PipelineInfo[]>("GET", `/api/v1/projects/${encodeURIComponent(project)}/pipelines${ref ? `?ref=${encodeURIComponent(ref)}` : ""}`);

/** The pipeline file the address asks for (?file=KEY); empty is the default. */
export const fileFromURL = (): string => new URLSearchParams(location.search).get("file") ?? "";

/** `&file=KEY` for an address that already has a query, or nothing for the default pipeline. */
export const fileParam = (key: string): string => (key ? `&file=${encodeURIComponent(key)}` : "");

/** The key of the pipeline file a run is of: empty for the default file (and for a run of an older server). */
export const runFileKey = (run: RunSummary): string => (run as RunSummary & { pipeline_file?: string }).pipeline_file ?? "";

/** Where a pipeline file of a key is kept in the repository. */
export const pipelinePath = (key: string): string => (key ? `.launchway/pipelines/${key}.yaml` : ".launchway/pipeline.yaml");
