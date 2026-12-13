import { type ReactNode, useId, useState } from "react";
import { memberSession, membersAddress, trailAddress, useOrganizationSlug } from "../access/memberSession.ts";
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
  first,
}: {
  readonly pages: typeof navigation;
  readonly path: string;
  readonly labelledBy?: string;
  readonly first?: ReactNode;
}) {
  return (
    <ul aria-labelledby={labelledBy}>
      {first}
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

/** The pages of the Organization the person is signed in to: their addresses hold the Organization's slug, so a link goes to
 * the page that asks for it when this page has not learned it. */
function OrganizationLinks({ path }: { readonly path: string }) {
  const known = useOrganizationSlug();
  return (
    <>
      <li>
        <Link to={membersAddress(known)} current={path === "/organization" || /^\/o\/[^/]+\/members$/.test(path)}>
          <Icon name="people" />
          <span>Members</span>
        </Link>
      </li>
      <li>
        <Link to={trailAddress(known)} current={/^\/o\/[^/]+\/trail$/.test(path)}>
          <Icon name="trail" />
          <span>Audit trail</span>
        </Link>
      </li>
    </>
  );
}

/** Layout is the frame of every page: the navigation, the header and the content. The operator's own part of the navigation
 * is shown, under its own heading, only to a signed-in operator, and the part of the Organization only to a person signed in to
 * one; the step-up dialog is drawn here, over whatever page asked. */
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
  const organizationId = useId();
  const signedIn = useSession().state === "signed-in";
  const inOrganization = memberSession.useSession().state === "signed-in";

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
          {inOrganization ? (
            <div className="side-section">
              <h2 id={organizationId} className="side-heading">
                <Icon name="building" />
                <span>Organization</span>
              </h2>
              <NavList
                pages={nav.filter((p) => p.nav.section === "organization")}
                path={path}
                labelledBy={organizationId}
                first={<OrganizationLinks path={path} />}
              />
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
