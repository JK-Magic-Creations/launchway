import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import { onLink } from "../../router";

/** One entry of a menu: a link (href) or an action (onChoose). Entries that do not apply are left out by the caller. */
export type MoreEntry = { id: string; label: ReactNode; disabled?: boolean } & ({ href: string; onChoose?: undefined } | { onChoose: () => void; href?: undefined });

/** The "more" button of a header or a row. Arrow keys move, Home and End jump, Enter chooses, Escape closes and
 * returns to the button. With no entries it draws nothing, so a person who may do nothing sees no empty menu. */
export function MoreMenu({ label, entries, text }: { label: string; entries: MoreEntry[]; text?: string }) {
  const [open, setOpen] = useState(false);
  const btn = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const id = useId();
  useEffect(() => { if (open) list.current?.querySelector<HTMLElement>('[role="menuitem"]:not([aria-disabled="true"])')?.focus(); }, [open]);
  useEffect(() => {
    if (!open) return;
    const away = (e: MouseEvent) => { if (!list.current?.contains(e.target as Node) && !btn.current?.contains(e.target as Node)) setOpen(false); };
    document.addEventListener("mousedown", away);
    return () => document.removeEventListener("mousedown", away);
  }, [open]);
  if (entries.length === 0) return null;
  const close = () => { setOpen(false); btn.current?.focus(); };
  const keys = (e: React.KeyboardEvent) => {
    const items = [...(list.current?.querySelectorAll<HTMLElement>('[role="menuitem"]:not([aria-disabled="true"])') ?? [])];
    const i = items.indexOf(document.activeElement as HTMLElement);
    if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(); }
    else if (e.key === "ArrowDown") { e.preventDefault(); items[(i + 1) % items.length]?.focus(); }
    else if (e.key === "ArrowUp") { e.preventDefault(); items[(i - 1 + items.length) % items.length]?.focus(); }
    else if (e.key === "Home") { e.preventDefault(); items[0]?.focus(); }
    else if (e.key === "End") { e.preventDefault(); items[items.length - 1]?.focus(); }
    else if (e.key === "Tab") setOpen(false);
  };
  return (
    <span className="lk-menu">
      <button ref={btn} type="button" className={"btn btn-sm" + (text ? "" : " lk-more")} aria-haspopup="menu" aria-expanded={open} aria-controls={open ? id : undefined} aria-label={label} onClick={() => setOpen(!open)}>
        {text ? <>{text}<span aria-hidden="true"> ▾</span></> : <span aria-hidden="true">⋮</span>}
      </button>
      {open && (
        <div className="lk-menu-list" role="menu" tabIndex={-1} id={id} aria-label={label} ref={list} onKeyDown={keys}>
          {entries.map((e) => e.href !== undefined
            ? <a key={e.id} role="menuitem" href={e.href} onClick={(ev) => { setOpen(false); onLink(ev); }}>{e.label}</a>
            : <button key={e.id} type="button" role="menuitem" aria-disabled={e.disabled || undefined} onClick={() => { if (e.disabled) return; close(); e.onChoose(); }}>{e.label}</button>)}
        </div>
      )}
    </span>
  );
}
