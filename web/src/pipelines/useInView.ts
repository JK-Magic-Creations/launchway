import { useCallback, useEffect, useRef, useState } from "react";

/** useInView says whether an element has come into view, once, and whether it is in view now: a list reads what each row needs only
 * when the row is seen, so a long list does not start a read for every row at once, and reads again only the rows on the screen.
 * Where the browser cannot tell, every row counts as seen and on the screen. The observer is disconnected when the element goes
 * away. */
export function useInView(): readonly [(el: Element | null) => void, boolean, boolean] {
  const [seen, setSeen] = useState(typeof IntersectionObserver === "undefined");
  const [visible, setVisible] = useState(typeof IntersectionObserver === "undefined");
  const watching = useRef<IntersectionObserver | null>(null);
  const ref = useCallback((el: Element | null) => {
    watching.current?.disconnect();
    watching.current = null;
    if (el === null || typeof IntersectionObserver === "undefined") {
      return;
    }
    const watch = new IntersectionObserver((entries) => {
      const now = entries[entries.length - 1]?.isIntersecting === true;
      setVisible(now);
      if (now) {
        setSeen(true);
      }
    });
    watching.current = watch;
    watch.observe(el);
  }, []);
  useEffect(() => () => watching.current?.disconnect(), []);
  return [ref, seen, visible];
}
