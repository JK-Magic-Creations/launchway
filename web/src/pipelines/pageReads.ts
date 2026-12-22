// What the page of one pipeline reads and does, from the server, or, in a build with sample data on, from the sample. The page is the
// same either way: only where the answers come from differs.
import { serverCode } from "../repositories/code.ts";
import type { CodeSource } from "../repositories/source.ts";
import { checkDefinition, type PipelineSource, serverPipeline } from "./reads.ts";
import type { Validate } from "./useChecked.ts";

export type PageReads = {
  readonly source: PipelineSource;
  /** The branches and tags of the pipeline's repository, to choose from. */
  readonly code: (repository: string) => CodeSource | null;
  readonly validate: (path: string) => Validate;
};

export function pageReads(organization: string, pipeline: string): PageReads {
  if (import.meta.env.VITE_SAMPLE_DATA === "1") {
    // The sample is read by a dynamic import behind the build's own flag, so a production build holds none of it.
    const sample = () => import("./sample.ts");
    return {
      source: {
        ...serverPipeline(organization, pipeline),
        pipeline: async () => (await sample()).samplePipeline(pipeline),
        flights: async () => (await sample()).sampleFlights(pipeline),
        file: async (_repository, ref, path) => (await sample()).sampleFile(pipeline, ref, path),
        steps: () => Promise.resolve({ items: [], more: false }),
      },
      code: () => null,
      validate: () => async (text) => (await sample()).sampleCheck(text),
    };
  }
  return {
    source: serverPipeline(organization, pipeline),
    code: (repository) => serverCode(organization, repository),
    validate: (path) => checkDefinition(organization, path, pipeline),
  };
}
