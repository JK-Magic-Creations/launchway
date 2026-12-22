import { useRef } from "react";
import { settled } from "../api/http.ts";
import type { Flight, PipelineSource } from "./reads.ts";

/** useStartRun starts a run of a pipeline, with one key for each start intended: the key is kept until the server says yes or no to it,
 * so that a press again after no answer makes no second run. `at` is the ref the person means; `chosen` is what the server is sent,
 * which is nothing for the default branch. */
export function useStartRun(
  source: PipelineSource,
): (at: string | null, chosen: string | undefined, signal: AbortSignal) => Promise<Flight> {
  const intent = useRef<{ readonly at: string | null; readonly key: string } | null>(null);
  return async (at, chosen, signal) => {
    const asked = intent.current?.at === at ? intent.current : { at, key: crypto.randomUUID() };
    intent.current = asked;
    try {
      const flight = await source.start(chosen, asked.key, signal);
      intent.current = null;
      return flight;
    } catch (err) {
      if (settled(err)) {
        intent.current = null;
      }
      throw err;
    }
  };
}
