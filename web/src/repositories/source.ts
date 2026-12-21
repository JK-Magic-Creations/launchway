import type { RepositoriesSource } from "./model.ts";

// Read where asked for, by a dynamic import behind the build's own flag: a production build holds none of the sample data.
const sample: RepositoriesSource = {
  repositories: async (signal) => (await import("./sample.ts")).sampleRepositories.repositories(signal),
};

/** repositoriesSource is where the repository pages read what the server has no operation for yet: the sample data on a development
 * build, and nothing in a production build, which then shows only the repository list the server does give. */
export function repositoriesSource(): RepositoriesSource | null {
  return import.meta.env.VITE_SAMPLE_DATA === "1" ? sample : null;
}
