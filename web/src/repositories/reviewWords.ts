// What a review says, in plain words.
import type { PullReview, PullStanding, Verdict } from "./pulls.ts";

const kinds: Readonly<Record<string, string>> = { agent: "An agent", service: "A service", system: "The system" };

/** personWords names a principal as far as the server tells: the reader, or the kind, never a name it does not give. */
export function personWords(id: string, kind: string, me: string | null): string {
  return id === me ? "You" : (kinds[kind] ?? "Another person");
}

export const verdictWords: Readonly<Record<Verdict, string>> = {
  approve: "Approved",
  request_changes: "Asked for changes",
  comment: "Commented",
};

const notCounted: Readonly<Record<string, string>> = {
  stale: "it is of an older commit",
  author: "the author's own review does not count",
  pusher: "whoever pushed last cannot approve",
  no_longer_a_reviewer: "they may not review any more",
};

export function notCountedWords(reason: string | undefined): string {
  return reason === undefined || reason === "" ? "it does not count" : (notCounted[reason] ?? "it does not count");
}

const many = (n: number, one: string, more: string) => `${n} ${n === 1 ? one : more}`;

/** standingSentence is what the reviews come to now. */
export function standingSentence(s: PullStanding): string {
  const approvals =
    s.approvals === 0 ? "No approval counts yet" : many(s.approvals, "approval counts", "approvals count");
  return s.changes_requested === 0
    ? `${approvals}.`
    : `${approvals}, and ${many(s.changes_requested, "reviewer asks", "reviewers ask")} for changes.`;
}

/** ruleSentences is what the rule of approvals asks of an approval. */
export function ruleSentences(rule: PullStanding["rule"]): readonly string[] {
  return [
    ...(rule.required === 0
      ? []
      : [`${rule.required} ${rule.required === 1 ? "approval is" : "approvals are"} needed before it is merged.`]),
    ...(rule.fresh_only ? ["An approval counts only for the newest commit."] : []),
    ...(rule.not_by_author ? ["The author's own approval does not count."] : []),
    ...(rule.not_by_pusher ? ["An approval by whoever pushed last does not count."] : []),
  ];
}

/** dismissedWords says why a review no longer stands. */
export function dismissedWords(d: NonNullable<PullReview["dismissed"]>, me: string | null): string {
  return `Dismissed by ${d.by === me ? "you" : "another person"}: ${d.reason}`;
}
