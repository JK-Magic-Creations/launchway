import type { PipelinesSource } from "./model.ts";

// The sample data is read where it is asked for, by a dynamic import behind the build's own flag, so a production build holds none
// of it (the check is written out, not called, so the bundler can see it is false).
const sample: PipelinesSource = {
  list: async (signal) => (await import("./sample.ts")).samplePipelines.list(signal),
  get: async (name, signal) => (await import("./sample.ts")).samplePipelines.get(name, signal),
  save: (name, text) => {
    void import("./sample.ts").then((m) => m.samplePipelines.save(name, text));
  },
  run: async (name, number, signal) => (await import("./sample.ts")).samplePipelines.run(name, number, signal),
};

/** pipelinesSource is where the pipeline pages read what the server has no operation for: the sample on a development build, nothing in
 * a production build, which then shows the pipelines and runs the server does give. */
export function pipelinesSource(): PipelinesSource | null {
  return import.meta.env.VITE_SAMPLE_DATA === "1" ? sample : null;
}
