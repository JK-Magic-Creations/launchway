import { useState, type ReactNode } from "react";
import { ErrorBox } from "../components/ui";
import { ActionMenu } from "../kit/ActionMenu";
import { Dialog } from "../kit/Dialog";
import { Icon } from "../kit/Icon";
import { onLink } from "../router";
import type { Action, Context, RowView } from "./contract";

export const reasonOff = (a: Action, ctx: Context): string => { const r = a.allowed?.(ctx); return typeof r === "string" ? r : ""; };

/** The row's actions: one button (or link) and, for the rest, a "more" menu. A widget never draws its own buttons. When the
 * main button is off, `why` names the text that says why (the shell shows it under the row). */
export function RowActions({ row, ctx, act, why, busy }: { row: RowView; ctx: Context; act(a: Action): void; why?: string; busy?: boolean }) {
  const off = (a: Action) => reasonOff(a, ctx);
  const p = row.primary;
  const reason = p ? off(p) : "";
  return (
    <>
      {p && (p.href ? <a className="btn btn-sm btn-primary" href={p.href} onClick={onLink} aria-label={p.name ?? `${p.label}: ${row.title}`}>{p.label}</a> : (
        <button type="button" className="btn btn-sm btn-primary" aria-label={p.name ?? `${p.label}: ${row.title}`} disabled={!!reason || busy} title={reason || undefined} aria-describedby={reason ? why : undefined} onClick={() => act(p)}>{p.label}</button>
      ))}
      {!!row.more?.length && (
        <ActionMenu className="wmore-menu" label={<Icon name="more" size="s" />} caret={false} ariaLabel={`More for ${row.title}`}
          entries={row.more.map((a) => ({ id: a.label, label: off(a) ? `${a.label} (${off(a)})` : a.label, disabled: !!off(a) || busy, onChoose: () => act(a) }))} />
      )}
    </>
  );
}

/** Asks before something that stops or changes work; says why when it fails and stays open. */
export function Confirm({ title, children, go, label, danger, disabled, onClose }: { disabled?: boolean; title: string; children: ReactNode; go: () => Promise<void>; label: string; danger?: boolean; onClose: () => void }) {
  const [busy, setBusy] = useState(false);
  const [error, setError] = useState<unknown>(null);
  return (
    <Dialog label={title} onClose={onClose} className="hconfirm">
      <div className="sh-h"><h2>{title}</h2></div>
      <div className="hconfirm-b">
        {children}
        <ErrorBox error={error} />
        <div className="hconfirm-a">
          <button type="button" className="btn" onClick={onClose} data-autofocus>Not now</button>
          <button type="button" className={"btn " + (danger ? "btn-danger" : "btn-primary")} disabled={busy || disabled}
            onClick={() => { setBusy(true); setError(null); go().then(onClose, (e) => { setError(e); setBusy(false); }); }}>{busy ? "Working…" : label}</button>
        </div>
      </div>
    </Dialog>
  );
}
