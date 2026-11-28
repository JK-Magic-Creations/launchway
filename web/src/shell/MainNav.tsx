import { useEffect, useRef } from "react";
import type { Me } from "../api";
import { Icon } from "../kit/Icon";
import { currentItem, roleLine, visibleGroups } from "../nav/sidebar";
import type { Ctx } from "../nav/model";
import { isLearn } from "../nav/model";
import { onLink } from "../router";
import { terms } from "../terms";
import { UserMenu } from "./UserMenu";

/** MainNav is the grouped left sidebar: where the areas are, in the order of a change's journey, with the person
 * and the way to fold it to icons at the bottom. Below 1100 px it is a drawer that the menu button opens. */
export function MainNav({ ctx, me, path, collapsed, onCollapse, open, onClose }: {
  ctx: Ctx; me: Me; path: string; collapsed: boolean; onCollapse: () => void; open: boolean; onClose: () => void;
}) {
  const here = currentItem(path);
  const groups = visibleGroups(ctx);
  const waiting = ctx.facts.approvals;
  const box = useRef<HTMLElement>(null);
  // As a drawer it is a modal dialog: it takes focus, the page behind it is inert (so Tab stays in the drawer), it gives
  // focus back, and Escape closes it.
  useEffect(() => {
    if (!open) return;
    const behind = [...document.querySelectorAll<HTMLElement>(".app-main, .tabbar, .skip-link")];
    behind.forEach((b) => b.setAttribute("inert", ""));
    box.current?.querySelector<HTMLElement>("a")?.focus();
    const key = (e: KeyboardEvent) => { if (e.key === "Escape") { onClose(); document.querySelector<HTMLElement>("[data-act='menu']")?.focus(); } };
    document.addEventListener("keydown", key);
    return () => { document.removeEventListener("keydown", key); behind.forEach((b) => b.removeAttribute("inert")); };
  }, [open, onClose]);
  const go = (e: React.MouseEvent<HTMLAnchorElement>) => { onLink(e); onClose(); };
  const learn = terms().say("{Learn}");
  return (
    <>
      <aside className={"mainnav" + (collapsed ? " collapsed" : "") + (open ? " open" : "")} aria-label="Main navigation" ref={box} data-open={open ? "1" : "0"} role={open ? "dialog" : undefined} aria-modal={open ? true : undefined}>
        <a className="brand" href="/" onClick={go} aria-label="Launchway home" title="Launchway">
          <Icon name="logo" size="xl" /><span className="bn lbl">Launchway</span>
        </a>
        <nav className="mn-scroll" aria-label="Areas">
          {groups.map((g) => (
            <div key={g.id} className="mn-group">
              {g.title && <div className="grp" id={"mn-" + g.id}>{g.title}</div>}
              <ul aria-labelledby={g.title ? "mn-" + g.id : undefined}>
                {g.items.map((i) => (
                  <li key={i.id}>
                    <a href={i.href} onClick={go} title={collapsed ? i.label : i.hint} aria-current={here === i.id ? "page" : undefined} data-nav={i.id}>
                      <Icon name={i.icon} />
                      <span className="lbl">{i.label}</span>
                      {i.id === "clearances" && waiting > 0 && <span className="mn-badge" aria-label={`${waiting} waiting on you`}>{waiting}</span>}
                    </a>
                  </li>
                ))}
              </ul>
            </div>
          ))}
        </nav>
        <div className="mn-foot">
          <ul>
            <li><a href="/learn" onClick={go} title={collapsed ? learn : undefined} aria-current={isLearn(path) ? "page" : undefined} data-nav="learn"><Icon name="book" /><span className="lbl">{learn}</span></a></li>
          </ul>
          <UserMenu me={me} role={roleLine(me)} side />
          <button type="button" className="mn-collapse" onClick={onCollapse} aria-expanded={!collapsed} aria-label={collapsed ? "Expand the menu" : "Collapse the menu"} title={collapsed ? "Expand the menu" : "Collapse the menu"} data-act="collapse">
            <Icon name="chev" className={collapsed ? "" : "flip"} /><span className="lbl">Collapse</span>
          </button>
        </div>
      </aside>
      {open && <div className="mn-back" onClick={onClose} aria-hidden="true" />}
    </>
  );
}
