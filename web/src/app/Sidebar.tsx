import { Icon } from "../kit/Icon.tsx";
import { Link } from "../kit/Link.tsx";
import { match } from "./define.ts";
import { navigation, settingsPages } from "./registry.ts";

type NavEntry = ReturnType<typeof navigation>[number];

import { SessionMenu } from "./SessionMenu.tsx";
import { canOpen, type Viewer } from "./viewer.ts";

/** isHere says whether an entry stands for the page shown: its own address, or a page below it, such as a project under Projects. */
function isHere(entry: NavEntry, path: string): boolean {
  if (entry.path === "/settings" && settingsPages().some((p) => match(p.path, path) !== null)) {
    return true;
  }
  const own = [entry.path, ...(entry.nav.covers ?? [])];
  return entry.path === "/" ? path === "/" : own.some((a) => path === a || path.startsWith(`${a}/`));
}

/** The sidebar: the places of the product, a rule, Settings, and at its foot the account. Settings is shown to who is signed in;
 * a place is listed only when its page exists. */
export function Sidebar({
  id,
  open,
  path,
  viewer,
}: {
  readonly id: string;
  readonly open: boolean;
  readonly path: string;
  readonly viewer: Viewer;
}) {
  const signedIn = viewer.operator || viewer.member;
  const open_ = navigation().filter((p) => canOpen(p.access, viewer));
  const entries = open_.filter((p) => p.nav.below !== true && p.nav.foot !== true);
  const foot = open_.filter((p) => p.nav.foot === true);
  const below = open_.filter((p) => p.nav.below === true && signedIn);
  const link = (p: NavEntry) => (
    <li key={p.path}>
      <Link to={p.path} current={isHere(p, path)}>
        <Icon name={p.nav.icon} />
        <span>{p.nav.label}</span>
      </Link>
    </li>
  );
  return (
    <nav id={id} className={open ? "side open" : "side"} aria-label="Main">
      <div>
        <ul>{entries.map(link)}</ul>
        {below.length === 0 ? null : (
          <>
            <hr className="side-rule" />
            <ul>{below.map(link)}</ul>
          </>
        )}
      </div>
      <div className="side-foot">
        {foot.length === 0 || !viewer.member ? null : <ul className="side-foot-links">{foot.map(link)}</ul>}
        <SessionMenu path={path} />
      </div>
    </nav>
  );
}
