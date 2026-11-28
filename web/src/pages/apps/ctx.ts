import type { AccessView } from "../../accessApi";
import type { DeploymentView } from "../../api";
import type { Loaded } from "../../guided/useLoad";
import type { TreeView } from "../../launchApi";
import type { AppCell } from "./model";

/** What every tab of an application's page knows: which application, which environment, the launch that is live there and what the person may do. */
export interface AppCtx {
  unit: string; repo: string; service: string;
  environment: string;
  cell: AppCell;
  /** The newest launch in this environment: its Flight (run) and deployment make the address of everything read from the pods. */
  d?: DeploymentView;
  run: string; dep: string;
  access: Loaded<AccessView>;
  tree: Loaded<TreeView>;
  now: number;
  /** Every environment the application has been launched to. */
  envNames: string[];
  cells: AppCell[];
  /** Open the Logs tab on one source (pod:NAME, role:stable, …). */
  readLogs: (src: string) => void;
}
