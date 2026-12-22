import { membersAddress } from "../../access/memberSession.ts";
import type { Schemas } from "../../api/contract.gen.ts";
import {
  readDeployKeys,
  readKeys,
  readMembers,
  readRepositories,
  readRunSummary,
  readRuns,
  readStations,
} from "./data.ts";
import { type Section, useSection } from "./useSection.ts";

type Me = Schemas["MemberMe"];

/** The reads Home makes, each once, shared by the cards that sum them up. */
export type Reads = {
  readonly repositories: Section<Awaited<ReturnType<typeof readRepositories>>>;
  readonly runs: Section<Awaited<ReturnType<typeof readRuns>>>;
  readonly stations: Section<Awaited<ReturnType<typeof readStations>>>;
  readonly members: Section<Awaited<ReturnType<typeof readMembers>>>;
  readonly sshKeys: Section<number>;
  /** Read for Learn only: Home has no use for it, and reads nothing it does not show. */
  readonly deployKeys: Section<number>;
};

const keysOf = (_slug: string, signal: AbortSignal) => readKeys(signal);

/** useReads makes the reads Home sums up, each once. */
export function useReads(slug: string): Omit<Reads, "deployKeys"> {
  return {
    repositories: useSection(slug, "repositories", readRepositories),
    runs: useSection(slug, "runs", readRuns),
    stations: useSection(slug, "stations", readStations),
    members: useSection(slug, "members", readMembers),
    sshKeys: useSection(slug, "ssh-keys", keysOf),
  };
}

/** useLearnReads makes the lighter reads that Learn needs: whether there is a pipeline and a run, not all of them. */
export function useLearnReads(slug: string): Reads {
  return {
    repositories: useSection(slug, "repositories", readRepositories),
    runs: useSection(slug, "runs-summary", readRunSummary),
    stations: useSection(slug, "stations", readStations),
    members: useSection(slug, "members", readMembers),
    sshKeys: useSection(slug, "ssh-keys", keysOf),
    deployKeys: useSection(slug, "deploy-keys", readDeployKeys),
  };
}

type Step = { readonly id: string; readonly words: string; readonly done: boolean; readonly to?: string };

/** stepsOf judges each step of Get started by what the server holds; a step whose read the person may not make is not listed. */
export function stepsOf(me: Me, all: Omit<Reads, "deployKeys">, slug: string): readonly Step[] {
  const { repositories, runs, stations, members, sshKeys } = all;
  const steps: Step[] = [];
  steps.push({ id: "passkey", words: "Register a passkey", done: me.passkeys > 0, to: "/account" });
  if (sshKeys.state === "done") {
    steps.push({ id: "ssh", words: "Add an SSH key", done: sshKeys.value > 0, to: "/account/ssh-keys" });
  }
  if (repositories.state === "done") {
    steps.push({ id: "repositories", words: "Bring in a repository", done: repositories.value.items.length > 0 });
  }
  if (stations.state === "done") {
    steps.push({
      id: "station",
      words: "Connect a Station",
      done: stations.value.stations.some((s) => s.revoked_at === undefined),
    });
  }
  if (runs.state === "done") {
    steps.push({ id: "run", words: "Run your first pipeline", done: runs.value.runs.length > 0 });
  }
  if (members.state === "done") {
    steps.push({ id: "member", words: "Invite a teammate", done: members.value.count > 1, to: membersAddress(slug) });
  }
  return steps;
}
