import type { Schemas } from "../../api/contract.gen.ts";

type State = Schemas["OrganizationInfo"]["state"];
type Reason = Schemas["StepReason"]["reason"];

/** How each state of an Organization is said and drawn. */
export const stateWords: Readonly<
  Record<State, { readonly label: string; readonly tone: "ok" | "warn" | "bad" | "neutral" }>
> = {
  active: { label: "Active", tone: "ok" },
  suspended: { label: "Suspended", tone: "warn" },
  deleting: { label: "Being deleted", tone: "bad" },
  deleted: { label: "Deleted", tone: "neutral" },
};

/** The reasons of the contract's closed list, in words. */
export const reasonWords: Readonly<Record<Reason, string>> = {
  billing: "Billing",
  abuse: "Abuse",
  security: "Security",
  legal: "Legal",
  owner_request: "The Owner asked",
  maintenance: "Maintenance",
  resolved: "Resolved",
};
