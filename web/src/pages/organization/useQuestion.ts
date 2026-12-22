import { type RefObject, useEffect, useRef, useState } from "react";

/** useQuestion is a question a button opens in its own place. The focus goes back to the button when the question is put away; where it
 * goes when the question opens is the question's own matter. */
export function useQuestion(): {
  readonly asking: boolean;
  readonly ask: () => void;
  readonly close: () => void;
  /** opener goes on what holds the button. */
  readonly opener: RefObject<HTMLDivElement | null>;
} {
  const [asking, setAsking] = useState(false);
  const opener = useRef<HTMLDivElement>(null);
  const asked = useRef(false);
  useEffect(() => {
    if (asking) {
      asked.current = true;
    } else if (asked.current) {
      opener.current?.querySelector("button")?.focus();
    }
  }, [asking]);
  return { asking, ask: () => setAsking(true), close: () => setAsking(false), opener };
}
