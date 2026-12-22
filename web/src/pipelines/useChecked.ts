import { useEffect, useRef, useState } from "react";
import type { Schemas } from "../api/contract.gen.ts";

/** How the server is asked what it makes of a text. */
export type Validate = (text: string, signal: AbortSignal) => Promise<Schemas["DefinitionChecked"]>;

type Checked =
  | { readonly state: "checking" }
  | { readonly state: "done"; readonly text: string; readonly answer: Schemas["DefinitionChecked"] }
  | { readonly state: "failed"; readonly text: string; readonly error: unknown };

const quiet = 600;

/** useChecked asks the server about the text: at once for the first, then a moment after the typing stops. Until the answer for a new
 * text is in, the last answer stands. */
export function useChecked(validate: Validate, text: string): Checked {
  const [checked, setChecked] = useState<Checked>({ state: "checking" });
  const asked = useRef(false);
  useEffect(() => {
    const abort = new AbortController();
    const timer = window.setTimeout(
      () => {
        asked.current = true;
        validate(text, abort.signal).then(
          (answer) => {
            if (!abort.signal.aborted) {
              setChecked({ state: "done", text, answer });
            }
          },
          (error: unknown) => {
            if (!abort.signal.aborted) {
              setChecked({ state: "failed", text, error });
            }
          },
        );
      },
      asked.current ? quiet : 0,
    );
    return () => {
      window.clearTimeout(timer);
      abort.abort();
    };
  }, [validate, text]);
  return checked;
}
