import { useEffect, useRef, useState } from "react";
import { type Located, parseDefinition } from "./definition.ts";
import { useHistory } from "./useHistory.ts";

const quiet = 350;

/** useDefinitionText holds the text of a definition for every view of it. The history keeps the last text that could be read; the draft
 * is what the file box shows, which may be a text that cannot be read yet. Typing is read again a moment after it stops: a text that
 * reads becomes the next step of the history, one that does not says where, and the last good one stays. A change from the runway or a
 * chip, or an undo, replaces the draft. */
export function useDefinitionText(initial: string) {
  const hist = useHistory(initial);
  const [draft, setDraft] = useState(initial);
  const [errors, setErrors] = useState<readonly Located[]>(() => {
    const p = parseDefinition(initial);
    return p.ok ? [] : p.located;
  });
  const typed = useRef(initial);
  const timer = useRef<number | undefined>(undefined);
  useEffect(() => () => window.clearTimeout(timer.current), []);

  useEffect(() => {
    // The history moved (an undo, or a change made in the runway): the file shows it too.
    if (hist.text !== typed.current) {
      typed.current = hist.text;
      setDraft(hist.text);
      setErrors([]);
    }
  }, [hist.text]);

  const change = (next: string, key?: string) => {
    window.clearTimeout(timer.current);
    typed.current = next;
    hist.commit(next, key);
    setDraft(next);
    setErrors([]);
  };
  const type = (text: string) => {
    setDraft(text);
    window.clearTimeout(timer.current);
    timer.current = window.setTimeout(() => {
      const p = parseDefinition(text);
      setErrors(p.ok ? [] : p.located);
      if (p.ok) {
        typed.current = text;
        hist.commit(text, "typing");
      }
    }, quiet);
  };
  const settle = (action: () => void) => {
    window.clearTimeout(timer.current);
    action();
  };
  const reset = (text: string) => {
    hist.reset(text);
    typed.current = text;
    setDraft(text);
    setErrors([]);
  };
  return {
    text: hist.text,
    draft,
    errors,
    change,
    type,
    reset,
    undo: () => settle(hist.undo),
    redo: () => settle(hist.redo),
    canUndo: hist.canUndo,
    canRedo: hist.canRedo,
  };
}
