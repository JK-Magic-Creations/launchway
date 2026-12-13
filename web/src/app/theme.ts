/** The person's choice of colors: the system's, or always light, or always dark. */
export type Theme = "system" | "light" | "dark";

const key = "launchway.theme";
const order: readonly Theme[] = ["system", "light", "dark"];

/** savedTheme is the choice kept in this browser; a preference, never data of the server. */
export function savedTheme(): Theme {
  const v = window.localStorage.getItem(key);
  return v === "light" || v === "dark" ? v : "system";
}

/** applyTheme draws the page in the theme and keeps the choice. */
export function applyTheme(theme: Theme): void {
  if (theme === "system") {
    delete document.documentElement.dataset.theme;
    window.localStorage.removeItem(key);
  } else {
    document.documentElement.dataset.theme = theme;
    window.localStorage.setItem(key, theme);
  }
}

/** nextTheme is the choice after this one, in the order system, light, dark. */
export function nextTheme(theme: Theme): Theme {
  return order[(order.indexOf(theme) + 1) % order.length] ?? "system";
}
