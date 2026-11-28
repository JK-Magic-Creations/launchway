import { Icon } from "../kit/Icon";
import { onLink } from "../router";
import type { Ctx } from "../nav/model";
import { currentItem, visibleGroups } from "../nav/sidebar";

export type PulseState = "quiet" | "running" | "waiting" | "failing";

/** The hairline under the top bar: one line for the whole installation. Empty when all is well; an
 * amber or red segment appears only when something needs a person, and a slow comet crosses while work runs. */
export function Pulse({ state }: { state: PulseState }) {
  return (
    <div className="pulse" data-state={state} aria-hidden="true">
      <i className="p-run" />
      <i className="p-wait" />
      <i className="p-bad" />
    </div>
  );
}

/** The bottom bar on a phone: Home, the runs, what waits for a Clearance, the deployments and the menu (the drawer). */
export function TabBar({ ctx, path, needs, onMenu }: { ctx: Ctx; path: string; needs: number; onMenu: () => void }) {
  const here = currentItem(path);
  const ids = ["home", "flights", "clearances", "launches"];
  const items = visibleGroups(ctx).flatMap((g) => g.items).filter((i) => ids.includes(i.id));
  const waiting = ctx.facts.approvals;
  return (
    <nav className="tabbar" aria-label="Areas, bottom bar">
      {items.map((i) => (
        <a key={i.id} href={i.href} onClick={onLink} aria-current={here === i.id ? "page" : undefined}>
          <Icon name={i.icon} />{i.label}
          {i.id === "home" && needs > 0 && <span className="badge" aria-label={`${needs} need you`}>{needs}</span>}
          {i.id === "clearances" && waiting > 0 && <span className="badge warn" aria-label={`${waiting} waiting on you`}>{waiting}</span>}
        </a>
      ))}
      <button type="button" onClick={onMenu} data-act="menu-bar"><Icon name="menu" />Menu</button>
    </nav>
  );
}
