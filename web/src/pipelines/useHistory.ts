import { useCallback, useRef, useState } from "react";

type State = { readonly past: readonly string[]; readonly present: string; readonly future: readonly string[] };

/** useHistory keeps a text and every earlier one, so the last change can be undone wherever it was made: in the picture, in a chip or
 * in the file. Two changes made to the same thing within a second are one step, so typing is not undone a letter at a time. */
export function useHistory(initial: string) {
  const [state, setState] = useState<State>({ past: [], present: initial, future: [] });
  const last = useRef<{ readonly key: string; readonly at: number } | null>(null);
  const commit = useCallback((next: string, key = "") => {
    const now = Date.now();
    // Whether this joins the last change is decided now: the update below runs later, after this call has noted itself.
    const before = last.current;
    const joined = key !== "" && before?.key === key && now - before.at < 1000;
    setState((s) => {
      if (next === s.present) {
        return s;
      }
      return { past: joined ? s.past : [...s.past, s.present], present: next, future: [] };
    });
    last.current = { key, at: now };
  }, []);
  const undo = useCallback(() => {
    last.current = null;
    setState((s) => {
      const previous = s.past[s.past.length - 1];
      return previous === undefined
        ? s
        : { past: s.past.slice(0, -1), present: previous, future: [s.present, ...s.future] };
    });
  }, []);
  const redo = useCallback(() => {
    last.current = null;
    setState((s) => {
      const [next, ...rest] = s.future;
      return next === undefined ? s : { past: [...s.past, s.present], present: next, future: rest };
    });
  }, []);
  const reset = useCallback((text: string) => {
    last.current = null;
    setState({ past: [], present: text, future: [] });
  }, []);
  return {
    text: state.present,
    canUndo: state.past.length > 0,
    canRedo: state.future.length > 0,
    commit,
    undo,
    redo,
    reset,
  };
}
