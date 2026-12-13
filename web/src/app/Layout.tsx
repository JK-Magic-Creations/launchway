import { type ReactNode, useId, useState } from "react";
import { Button } from "../kit/Button.tsx";
import { Icon } from "../kit/Icon.tsx";
import { Link } from "../kit/Link.tsx";
import { useNavigation } from "./access.ts";
import { applyTheme, nextTheme, savedTheme, type Theme } from "./theme.ts";

const themeWords: Readonly<Record<Theme, string>> = { system: "System colors", light: "Light", dark: "Dark" };

/** Layout is the frame of every page: the navigation, the header and the content. */
export function Layout({ path, children }: { readonly path: string; readonly children: ReactNode }) {
  const nav = useNavigation();
  // On a narrow screen the navigation is opened by the menu button, on the page where it was pressed; moving to another page
  // closes it.
  const [openOn, setOpenOn] = useState<string | null>(null);
  const open = openOn === path;
  const [theme, setTheme] = useState<Theme>(savedTheme);
  const navId = useId();
  const contentId = useId();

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
        <ul>
          {nav.map((p) => (
            <li key={p.path}>
              <Link to={p.path} current={p.path === path}>
                {p.nav === undefined ? null : <Icon name={p.nav.icon} />}
                <span>{p.nav?.label}</span>
              </Link>
            </li>
          ))}
        </ul>
        <div className="side-foot">
          <Link to="/sign-in" current={path === "/sign-in"}>
            <Icon name="user" />
            <span>Signed out</span>
          </Link>
        </div>
      </nav>
      <main id={contentId} tabIndex={-1}>
        {children}
      </main>
    </div>
  );
}
