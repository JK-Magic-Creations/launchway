import type { ProjectsSource } from "./model.ts";

// The sample data is read where it is asked for, by a dynamic import behind the build's own flag, so a production build holds none
// of it: the check is written out here, not called, so the bundler can see it is false and leave the import out.
const sample: ProjectsSource = {
  portfolio: async (signal) => (await import("./sample.ts")).sampleSource.portfolio(signal),
};

/** projectsSource is where the Projects pages read from: the sample data on a development build, and nothing in a production
 * build, which has no such operation of the server yet and so shows no Projects page. When the operations of
 * projects-api-proposal.md exist, the real source is returned here, and sample data stays only for the development build. */
export function projectsSource(): ProjectsSource | null {
  return import.meta.env.VITE_SAMPLE_DATA === "1" ? sample : null;
}
