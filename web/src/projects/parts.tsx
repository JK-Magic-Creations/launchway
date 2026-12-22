import type { ReactNode } from "react";
import { EmptyState } from "../kit/EmptyState.tsx";
import { ErrorState } from "../kit/ErrorState.tsx";
import { Loading } from "../kit/Loading.tsx";
import { Pill } from "../kit/Pill.tsx";
import type { Tone } from "../kit/RowList.tsx";
import type { Portfolio } from "./model.ts";
import type { Result } from "./rollup.ts";
import { usePortfolio } from "./usePortfolio.ts";
import "./projects.css";

const marks: readonly Tone[] = ["info", "ok", "warn", "bad", "neutral"];

/** toneOf gives a name the same tone every time, so a project keeps its color. */
function toneOf(name: string): Tone {
  let sum = 0;
  for (const ch of name) {
    sum += ch.charCodeAt(0);
  }
  return marks[sum % marks.length] ?? "neutral";
}

/** ProjectMark is the initial of a project or product on a small tile. */
export function ProjectMark({
  name,
  mark,
  large = false,
}: {
  readonly name: string;
  readonly mark: string;
  readonly large?: boolean;
}) {
  return (
    <span className={`mark ${toneOf(name)}${large ? " large" : ""}`} aria-hidden="true">
      {mark}
    </span>
  );
}

/** ResultPill says a result in words. */
export function ResultPill({ result }: { readonly result: Result }) {
  return <Pill tone={result.tone}>{result.words}</Pill>;
}

/** SampleBadge says, in the header of a page, that what it shows is sample data. */
export function SampleBadge() {
  return <Pill tone="info">Sample data</Pill>;
}

/** WithPortfolio reads the portfolio and draws what the page makes of it, or the state of the read. */
export function WithPortfolio({
  what,
  children,
}: {
  readonly what: string;
  readonly children: (portfolio: Portfolio) => ReactNode;
}) {
  const { read } = usePortfolio();
  if (read.state === "loading") {
    return <Loading what={what} />;
  }
  if (read.state === "failed") {
    return <ErrorState error={read.error} />;
  }
  if (read.value === null) {
    return (
      <EmptyState title="Projects are not set up here">This installation has no source for projects yet.</EmptyState>
    );
  }
  return children(read.value);
}
