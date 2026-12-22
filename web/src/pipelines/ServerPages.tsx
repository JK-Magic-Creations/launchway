// The pages of a pipeline on real data, behind one door: they share the runway's drawing and the pipeline file's reader, so that
// they are loaded as one piece, when either is first opened, and none of it is in the first screen's script. A repository's file
// editor comes through the same door, as it commits with the same panel: a second door would split that panel into a piece of its
// own, one more request on every pipeline page.

export { FileChange } from "../repositories/FileChange.tsx";
export { NewPipeline } from "./NewPipeline.tsx";
export { ServerPipeline } from "./ServerPipeline.tsx";
export { ServerRun } from "./ServerRun.tsx";
