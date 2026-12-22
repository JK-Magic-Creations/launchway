import { useCallback } from "react";
import { useMemberId } from "../access/memberSession.ts";
import { useRead } from "../app/useRead.ts";
import { Card } from "../kit/Card.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Stack } from "../kit/layout.tsx";
import { Failed } from "./Failed.tsx";
import type { Pulls } from "./pulls.ts";
import { notCountedWords, personWords, ruleSentences, standingSentence, verdictWords } from "./reviewWords.ts";

/** StandingCard is what the reviews come to, and what the rule asks of them. */
export function StandingCard({ pulls, number }: { readonly pulls: Pulls; readonly number: string }) {
  const me = useMemberId();
  const read = useRead(useCallback((signal: AbortSignal) => pulls.standing(number, signal), [pulls, number]));
  return (
    <Card title="Reviews">
      {read.state === "loading" ? <Loading what="the reviews" /> : null}
      {read.state === "failed" ? <Failed error={read.error} what="The reviews" /> : null}
      {read.state === "done" ? (
        <Stack gap="tight">
          <p>
            <strong>{standingSentence(read.value)}</strong>
          </p>
          {read.value.standing.length === 0 ? null : (
            <ul className="plain" aria-label="What each reviewer said last">
              {read.value.standing.map((s) => (
                <li key={s.review}>
                  {personWords(s.reviewer, s.reviewer_kind, me)}: {verdictWords[s.verdict].toLowerCase()}
                  {s.counts ? "" : ` (${notCountedWords(s.not_counted)})`}
                </li>
              ))}
            </ul>
          )}
          {read.value.asked.length === 0 ? null : (
            <p className="muted">
              {read.value.asked.some((a) => a.reviewer === me)
                ? "Your review is asked for."
                : `Asked and not answered: ${read.value.asked.length}.`}
            </p>
          )}
          {ruleSentences(read.value.rule).map((r) => (
            <p key={r} className="muted">
              {r}
            </p>
          ))}
        </Stack>
      ) : null}
    </Card>
  );
}
