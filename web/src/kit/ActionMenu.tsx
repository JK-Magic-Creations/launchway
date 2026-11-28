import { useEffect, useId, useRef, useState, type ReactNode } from "react";
import "./menu.css";

// A button that opens a menu of actions, used by the work pages and by the cards of Home.

export interface MenuEntry { id: string; label: string; disabled?: boolean; onChoose: () => void }

/** A button that opens a menu. Arrow keys move, Enter chooses, Escape closes and returns to the button: nothing needs a pointer. */
export function ActionMenu({ label, entries, className, ariaLabel, caret = true }: { label: ReactNode; entries: MenuEntry[]; className?: string; ariaLabel?: string; caret?: boolean }) {
  const [open, setOpen] = useState(false);
  const btn = useRef<HTMLButtonElement>(null);
  const list = useRef<HTMLDivElement>(null);
  const id = useId();
  useEffect(() => {
    if (open) list.current?.querySelector<HTMLElement>('[role="menuitem"]:not([disabled])')?.focus();
  }, [open]);
  useEffect(() => {
    if (!open) return;
    const away = (e: MouseEvent) => { if (!list.current?.contains(e.target as Node) && !btn.current?.contains(e.target as Node)) setOpen(false); };
    document.addEventListener("mousedown", away);
    return () => document.removeEventListener("mousedown", away);
  }, [open]);
  const close = () => { setOpen(false); btn.current?.focus(); };
  const keys = (e: React.KeyboardEvent) => {
    const items = [...(list.current?.querySelectorAll<HTMLElement>('[role="menuitem"]:not([disabled])') ?? [])];
    const i = items.indexOf(document.activeElement as HTMLElement);
    if (e.key === "Escape") { e.preventDefault(); e.stopPropagation(); close(); }
    else if (e.key === "ArrowDown") { e.preventDefault(); items[(i + 1) % items.length]?.focus(); }
    else if (e.key === "ArrowUp") { e.preventDefault(); items[(i - 1 + items.length) % items.length]?.focus(); }
    else if (e.key === "Home") { e.preventDefault(); items[0]?.focus(); }
    else if (e.key === "End") { e.preventDefault(); items[items.length - 1]?.focus(); }
    else if (e.key === "Tab") setOpen(false);
  };
  return (
    <span className={"wk-menu " + (className ?? "")}>
      <button ref={btn} type="button" className="btn btn-sm btn-ghost" aria-haspopup="menu" aria-label={ariaLabel} aria-expanded={open} aria-controls={open ? id : undefined} onClick={() => setOpen(!open)}>
        {label}{caret && <span aria-hidden="true"> ▾</span>}
      </button>
      {open && (
        <div className="wk-menu-list" role="menu" tabIndex={-1} id={id} aria-label={ariaLabel ?? (typeof label === "string" ? label : undefined)} ref={list} onKeyDown={keys}>
          {entries.map((e) => (
            <button key={e.id} type="button" role="menuitem" disabled={e.disabled} onClick={() => { setOpen(false); btn.current?.focus(); e.onChoose(); }}>{e.label}</button>
          ))}
        </div>
      )}
    </span>
  );
}
