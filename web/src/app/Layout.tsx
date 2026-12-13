import { type ReactNode, useId, useState } from "react";
import { StepUpDialog } from "../access/StepUpDialog.tsx";
import { useSession } from "../access/session.ts";
import { Button } from "../kit/Button.tsx";
import { Icon } from "../kit/Icon.tsx";
import { Link } from "../kit/Link.tsx";
import { navigation } from "./registry.ts";
import { SessionMenu } from "./SessionMenu.tsx";
import { applyTheme, nextTheme, savedTheme, type Theme } from "./theme.ts";

const themeWords: Readonly<Record<Theme, string>> = { system: "System colors", light: "Light", dark: "Dark" };

function NavList({
  pages,
  path,
  labelledBy,
}: {
  readonly pages: typeof navigation;
  readonly path: string;
  readonly labelledBy?: string;
}) {
  return (
    <ul aria-labelledby={labelledBy}>
      {pages.map((p) => (
        <li key={p.path}>
          <Link to={p.path} current={p.path === path}>
            <Icon name={p.nav.icon} />
            <span>{p.nav.label}</span>
          </Link>
        </li>
      ))}
    </ul>
  );
}

/** Layout is the frame of every page: the navigation, the header and the content. The operator's own part of the navigation
 * is shown, under its own heading, only to a signed-in operator; the step-up dialog is drawn here, over whatever page asked. */
export function Layout({ path, children }: { readonly path: string; readonly children: ReactNode }) {
  const nav = navigation;
  // On a narrow screen the navigation is opened by the menu button, on the page where it was pressed; moving to another page
  // closes it.
  const [openOn, setOpenOn] = useState<string | null>(null);
  const open = openOn === path;
  const [theme, setTheme] = useState<Theme>(savedTheme);
  const navId = useId();
  const contentId = useId();
  const operatorId = useId();
  const signedIn = useSession().state === "signed-in";

  return (
    <div className="frame">
      <a className="skip" href={`#${contentId}`}>
        Skip to content
      </a>
      <header className="top">
        <Link to="/" className="brand">
          <Icon name="logo" large={true} />
          <span>Launchway</span>
        </Link>
        <div className="top-actions">
          <Button
            kind="quiet"
            label={`Colors: ${themeWords[theme]}. Change`}
            onClick={() => {
              const next = nextTheme(theme);
              applyTheme(next);
              setTheme(next);
            }}
          >
            <Icon name={theme === "dark" ? "moon" : "sun"} />
            <span className="wide-only">{themeWords[theme]}</span>
          </Button>
          <span className="menu-button">
            <Button
              kind="quiet"
              label="Menu"
              expanded={open}
              controls={navId}
              onClick={() => setOpenOn(open ? null : path)}
            >
              <Icon name="menu" />
            </Button>
          </span>
        </div>
      </header>
      <nav id={navId} className={open ? "side open" : "side"} aria-label="Main">
        <div>
          <NavList pages={nav.filter((p) => p.nav.section === undefined)} path={path} />
          {signedIn ? (
            <div className="side-section">
              <h2 id={operatorId} className="side-heading">
                <Icon name="shield" />
                <span>Operator</span>
              </h2>
              <NavList pages={nav.filter((p) => p.nav.section === "operator")} path={path} labelledBy={operatorId} />
            </div>
          ) : null}
        </div>
        <div className="side-foot">
          <SessionMenu path={path} />
        </div>
      </nav>
      <main id={contentId} tabIndex={-1}>
        {children}
      </main>
      <StepUpDialog />
    </div>
  );
}
