const format = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "short" });
const exactFormat = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "long" });
const utcFormat = new Intl.DateTimeFormat(undefined, { dateStyle: "medium", timeStyle: "long", timeZone: "UTC" });
const relativeFormat = new Intl.RelativeTimeFormat(undefined, { numeric: "auto" });

/** formatTime writes a moment the server sent in the reader's own time zone and words; a value that is not a time is
 * returned as the server sent it. */
export function formatTime(at: string): string {
  const t = new Date(at);
  return Number.isNaN(t.getTime()) ? at : format.format(t);
}

/** exactTime writes a moment to the second in the reader's own time zone, naming the zone; in UTC, when asked. A value that is
 * not a time is returned as the server sent it. */
function exactTime(at: string, zone: "local" | "utc" = "local"): string {
  const t = new Date(at);
  return Number.isNaN(t.getTime()) ? at : (zone === "utc" ? utcFormat : exactFormat).format(t);
}

const steps: readonly (readonly [Intl.RelativeTimeFormatUnit, number])[] = [
  ["second", 60],
  ["minute", 60],
  ["hour", 24],
  ["day", 30],
  ["month", 12],
];

/** relativeTime writes a moment as a distance from now in the reader's words ("5 minutes ago", "in 3 hours"); a value that is
 * not a time is returned as the server sent it. */
function relativeTime(at: string, now: number = Date.now()): string {
  const t = new Date(at).getTime();
  if (Number.isNaN(t)) {
    return at;
  }
  let amount = (t - now) / 1000;
  for (const [unit, next] of steps) {
    if (Math.abs(amount) < next) {
      return relativeFormat.format(Math.round(amount), unit);
    }
    amount /= next;
  }
  return relativeFormat.format(Math.round(amount), "year");
}

/** Time shows a moment the server sent, in the reader's words, with the exact value kept for machines. A relative time
 * ("5 minutes ago") shows the exact one when pointed at; a page that shows a relative time also shows the exact one where a
 * keyboard reaches it. */
export function Time({
  at,
  relative = false,
  exact,
}: {
  readonly at: string;
  readonly relative?: boolean;
  /** Write the moment to the second, naming its zone: the reader's own, or UTC. The other is shown when pointed at. */
  readonly exact?: "local" | "utc";
}) {
  if (exact !== undefined) {
    return (
      <time dateTime={at} title={exactTime(at, exact === "local" ? "utc" : "local")}>
        {exactTime(at, exact)}
      </time>
    );
  }
  return relative ? (
    <time dateTime={at} title={formatTime(at)}>
      {relativeTime(at)}
    </time>
  ) : (
    <time dateTime={at}>{formatTime(at)}</time>
  );
}
