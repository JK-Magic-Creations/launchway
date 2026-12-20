import { useState } from "react";
import { Button } from "../kit/Button.tsx";
import { Icon } from "../kit/Icon.tsx";
import { Link } from "../kit/Link.tsx";
import { OrganizationSwitcher } from "./OrganizationSwitcher.tsx";
import { applyTheme, nextTheme, savedTheme, type Theme } from "./theme.ts";
import type { Viewer } from "./viewer.ts";

const themeWords: Readonly<Record<Theme, string>> = { system: "System colors", light: "Light", dark: "Dark" };

/** The top of every page: the mark and name, the Organization the person works in, the search, and the colors. On a narrow
 * screen the name gives way to the menu button that opens the sidebar. */
export function TopBar({
  viewer,
  menu,
  onSearch,
}: {
  readonly viewer: Viewer;
  readonly menu: { readonly open: boolean; readonly controls: string; readonly toggle: () => void };
  readonly onSearch: () => void;
}) {
  const [theme, setTheme] = useState<Theme>(savedTheme);
  return (
    <header className="top">
      <span className="menu-button">
        <Button kind="quiet" label="Menu" expanded={menu.open} controls={menu.controls} onClick={menu.toggle}>
          <Icon name="menu" />
        </Button>
      </span>
      <Link to="/" className="brand">
        <Icon name="logo" large={true} />
        <span>Launchway</span>
      </Link>
      <OrganizationSwitcher viewer={viewer} />
      <button
        type="button"
        className="search-box"
        onClick={onSearch}
        aria-keyshortcuts="Control+K"
        aria-label="Search or jump to… Ctrl K"
      >
        <Icon name="search" />
        <span className="search-text">Search or jump to…</span>
        <kbd>Ctrl K</kbd>
      </button>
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
      </div>
    </header>
  );
}
