// The pages of a pipeline on real data, behind one door: they share the runway's drawing and the pipeline file's reader, so that
// they are loaded as one piece, when either is first opened, and none of it is in the first screen's script.

export { NewPipeline } from "./NewPipeline.tsx";
export { ServerPipeline } from "./ServerPipeline.tsx";
export { ServerRun } from "./ServerRun.tsx";
