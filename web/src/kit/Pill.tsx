import type { ReactNode } from "react";

/** Pill is a short status beside what it describes: "This browser", "Synced", "Suspended". Its words carry the meaning, never
 * its color alone. */
export function Pill({
  tone = "neutral",
  children,
}: {
  readonly tone?: "neutral" | "ok" | "info" | "warn" | "bad";
  readonly children: ReactNode;
}) {
  return <span className={`pill ${tone}`}>{children}</span>;
}
