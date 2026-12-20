import { useEffect, useId, useRef, useState } from "react";
import { memberSession } from "../access/memberSession.ts";
import { Icon } from "../kit/Icon.tsx";
import { Link } from "../kit/Link.tsx";
import { roleWords } from "../pages/organization/words.ts";
import type { Viewer } from "./viewer.ts";

/** OrganizationSwitcher names the Organization the person is signed in to, the one place the scope of every page is chosen. A
 * session is for one Organization, so to work in another the person signs in to it: that is the way the menu offers. */
export function OrganizationSwitcher({ viewer }: { readonly viewer: Viewer }) {
  const [open, setOpen] = useState(false);
  const panel = useId();
  const here = useRef<HTMLDivElement>(null);
  const button = useRef<HTMLButtonElement>(null);
  const session = memberSession.useSession();

  useEffect(() => {
    if (!open) {
      return undefined;
    }
    // The menu closes on Escape, with the focus back on its button, and when the person goes anywhere else.
    const away = (e: Event) => {
      if (e.target instanceof Node && !here.current?.contains(e.target)) {
        setOpen(false);
      }
    };
    const onEscape = (e: KeyboardEvent) => {
      if (e.key === "Escape") {
        setOpen(false);
        button.current?.focus();
      }
    };
    document.addEventListener("pointerdown", away);
    document.addEventListener("focusin", away);
    document.addEventListener("keydown", onEscape);
    return () => {
      document.removeEventListener("pointerdown", away);
      document.removeEventListener("focusin", away);
      document.removeEventListener("keydown", onEscape);
    };
  }, [open]);

  if (session.state !== "signed-in") {
    return null;
  }
  const name = viewer.slug ?? "Your Organization";
  return (
    <div className="org" ref={here}>
      <button
        type="button"
        ref={button}
        className="org-button"
        aria-expanded={open}
        aria-controls={panel}
        aria-label={`${name.slice(0, 2).toUpperCase()} ${name}. Switch Organization`}
        onClick={() => setOpen(!open)}
      >
        <span className="org-mark" aria-hidden="true">
          {name.slice(0, 2).toUpperCase()}
        </span>{" "}
        <span className="org-name">{name}</span>
        <Icon name="caret" />
      </button>
      {open ? (
        <div id={panel} className="org-panel">
          <p className="org-current">
            <Icon name="check" />
            <span>
              <strong>{name}</strong>
              <small>Your role: {roleWords[session.me.role]}</small>
            </span>
          </p>
          <Link to="/organization/sign-in">Sign in to another Organization</Link>
        </div>
      ) : null}
    </div>
  );
}
