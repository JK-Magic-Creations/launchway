export const pipelinesAddress = "/pipelines";

/** A pipeline's address, with the ref a run would start at when one is chosen. */
export function pipelineAddress(name: string, ref?: string): string {
  const base = `/pipelines/${encodeURIComponent(name)}`;
  return ref === undefined || ref === "" ? base : `${base}?ref=${encodeURIComponent(ref)}`;
}

/** A run's address by its number. The id of its Flight, when the page that links knows it, goes with it so that the run opens with one
 * read; the page checks that the id is of this pipeline and has this number, so a wrong id opens nothing. */
export function runAddress(name: string, number: number, flight?: string): string {
  const base = `/pipelines/${encodeURIComponent(name)}/runs/${number}`;
  return flight === undefined ? base : `${base}?flight=${encodeURIComponent(flight)}`;
}

/** Where a new pipeline is written. */
export const newPipelineAddress = "/new-pipeline";
