// What the trail pages say about who acted, in words.
import type { Schemas } from "../../api/contract.gen.ts";

/** The kinds of party that act, in the words the trail of an Organization uses. */
export const actorWords: Readonly<Record<Schemas["AuditActor"]["kind"], string>> = {
  person: "a person",
  service: "a service",
  station: "a Station",
  agent: "an agent",
  system: "the platform",
  operator: "an operator",
  vendor: "the vendor",
  role: "a role server's replica",
  deploy_key: "a deploy key",
};

/** The kinds of party that act on the installation, in words. */
export const installationActorWords: Readonly<Record<Schemas["InstallationActor"]["kind"], string>> = {
  system: "the platform",
  operator: "an operator",
};
