export const pipelinesAddress = "/pipelines";

export function pipelineAddress(name: string): string {
  return `/pipelines/${encodeURIComponent(name)}`;
}

export function runAddress(name: string, number: number): string {
  return `/pipelines/${encodeURIComponent(name)}/runs/${number}`;
}
