import { act, cleanup, render } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { ApiError, call } from "../api/http.ts";
import { type Next, usePoller } from "./poll.ts";

afterEach(() => {
  cleanup();
  vi.useRealTimers();
  vi.unstubAllGlobals();
});

const refused = (retryAfter: number | null) =>
  new ApiError({
    kind: "unavailable",
    status: 503,
    code: null,
    detail: null,
    requestId: null,
    violations: [],
    retryAfter,
  });

/** Probe polls with a round that fails each time with the error it is given, and counts the rounds. */
function Probe({ error, first, rounds }: { error: () => unknown; first: number; rounds: { n: number } }) {
  usePoller(
    (): Promise<Next> => {
      rounds.n += 1;
      return Promise.reject(error());
    },
    true,
    first,
    () => undefined,
  );
  return null;
}

/** waits returns the milliseconds between the rounds that follow the first, for a server that answers each with this error. */
async function waits(error: () => unknown, first: number, count: number): Promise<number[]> {
  vi.useFakeTimers();
  const rounds = { n: 0 };
  render(<Probe error={error} first={first} rounds={rounds} />);
  await act(() => vi.advanceTimersByTimeAsync(first));
  const gaps: number[] = [];
  for (let k = 1; k <= count; k += 1) {
    let waited = 0;
    while (rounds.n === k && waited < 200_000) {
      await act(() => vi.advanceTimersByTimeAsync(1));
      waited += 1;
    }
    gaps.push(waited);
  }
  return gaps;
}

describe("the wait after an answer that refused", () => {
  it("is never less than the first interval, whatever Retry-After says: 0 is no tight loop", async () => {
    expect(await waits(() => refused(0), 1000, 3)).toEqual([1000, 1000, 1000]);
  });

  it("holds a negative number of seconds, which no server sends, to the first interval", async () => {
    expect(await waits(() => refused(-30), 1000, 2)).toEqual([1000, 1000]);
  });

  it("does what the server asks when it asks for more than the first interval", async () => {
    expect(await waits(() => refused(7), 1000, 2)).toEqual([7000, 7000]);
  });

  it("never waits more than a minute, however long the server asks", async () => {
    expect(await waits(() => refused(86_400), 1000, 2)).toEqual([60_000, 60_000]);
    expect(await waits(() => refused(Number.MAX_SAFE_INTEGER), 1000, 1)).toEqual([60_000]);
  });

  it("waits twice as long each time when the server names no time, up to a minute", async () => {
    expect(await waits(() => refused(null), 1000, 4)).toEqual([2000, 4000, 8000, 16_000]);
  });

  it("treats a Retry-After that is a date, as an answer that names no time", async () => {
    vi.stubGlobal("fetch", () =>
      Promise.resolve(
        new Response("{}", {
          status: 503,
          headers: { "Content-Type": "application/problem+json", "Retry-After": "Wed, 21 Oct 2026 07:28:00 GMT" },
        }),
      ),
    );
    const err = await call("getReadiness", {}).catch((e: unknown) => e);
    expect(err).toBeInstanceOf(ApiError);
    expect((err as ApiError).retryAfter).toBeNull();
    expect(await waits(() => err, 1000, 2)).toEqual([2000, 4000]);
  });
});
