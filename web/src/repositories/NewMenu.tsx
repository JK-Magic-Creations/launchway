import { useEffect, useId, useRef, useState } from "react";
import { useQueryString } from "../app/router.ts";
import { Button } from "../kit/Button.tsx";
import { Icon } from "../kit/Icon.tsx";
import { Link } from "../kit/Link.tsx";
import { newPipelineAddress } from "../pipelines/addresses.ts";
import { viewAddress, viewOf } from "./addresses.ts";

function Choices({ id, name }: { readonly id: string; readonly name: string }) {
  const view = viewOf(new URLSearchParams(useQueryString()));
  // A new file starts in the folder and on the branch looked at.
  const file = viewAddress(name, {
    ...(view.ref === undefined ? {} : { ref: view.ref }),
    ...(view.path === undefined ? {} : { path: view.path }),
    act: "new",
  });
  return (
    <ul id={id} className="menu-panel clone-panel" aria-label="What to add">
      <li>
        <Link to={file}>New file</Link>
      </li>
      <li>
        <Link to={viewAddress(name, { tab: "pulls", act: "new" })}>New pull request</Link>
      </li>
      <li>
        <Link to={`${newPipelineAddress}?repository=${encodeURIComponent(name)}`}>New pipeline</Link>
      </li>
    </ul>
  );
}

/** NewMenu is what can be added to a repository. It closes when a choice is followed, and with Escape. */
export function NewMenu({ name }: { readonly name: string }) {
  const search = useQueryString();
  // The menu is open for the address it was opened at, so following one of its links closes it.
  const [openAt, setOpenAt] = useState<string | null>(null);
  const open = openAt === search;
  const panel = useId();
  const wrap = useRef<HTMLDivElement>(null);
  useEffect(() => {
    if (!open) {
      return;
    }
    const onKey = (e: KeyboardEvent) => {
      if (e.key === "Escape" && wrap.current?.contains(document.activeElement) === true) {
        setOpenAt(null);
        wrap.current?.querySelector<HTMLElement>("button")?.focus();
      }
    };
    const outside = (e: Event) => {
      if (e.target instanceof Node && wrap.current?.contains(e.target) === false) {
        setOpenAt(null);
      }
    };
    document.addEventListener("keydown", onKey);
    document.addEventListener("pointerdown", outside);
    return () => {
      document.removeEventListener("keydown", onKey);
      document.removeEventListener("pointerdown", outside);
    };
  }, [open]);
  return (
    <div className="new-menu" ref={wrap}>
      <Button kind="primary" expanded={open} controls={panel} onClick={() => setOpenAt(open ? null : search)}>
        <Icon name="plus" /> New
      </Button>
      {open ? <Choices id={panel} name={name} /> : null}
    </div>
  );
}
