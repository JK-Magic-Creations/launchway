import type { ReactElement } from "react";

// The icons the shell draws: a 24 px grid, a 1.75 px stroke, round caps and joins. Each is a fixed drawing; nothing from data
// reaches it. The logo is the product's mark: a runway seen from its threshold.
const drawings = {
  logo: (
    <>
      <path d="M5 21 9.6 3.5h4.8L19 21" strokeWidth="2" />
      <path d="M12 19v2M12 14.5v2M12 10v2" strokeWidth="2" />
    </>
  ),
  home: <path d="M4 11 12 4l8 7v8.5a.5.5 0 0 1-.5.5H15v-6H9v6H4.5a.5.5 0 0 1-.5-.5z" />,
  info: (
    <>
      <circle cx="12" cy="12" r="8.5" />
      <path d="M12 11v5" />
      <circle className="dot" cx="12" cy="8" r="0.6" />
    </>
  ),
  menu: <path d="M4 7h16M4 12h16M4 17h16" />,
  user: (
    <>
      <circle cx="12" cy="8.5" r="3.8" />
      <path d="M4.5 20a7.5 7.5 0 0 1 15 0" />
    </>
  ),
  sun: (
    <>
      <circle cx="12" cy="12" r="4" />
      <path d="M12 3v2M12 19v2M3 12h2M19 12h2M5.6 5.6 7 7M17 17l1.4 1.4M5.6 18.4 7 17M17 7l1.4-1.4" />
    </>
  ),
  moon: <path d="M20 14.5A8 8 0 0 1 9.5 4 8 8 0 1 0 20 14.5z" />,
  key: (
    <>
      <circle cx="8" cy="15" r="4" />
      <path d="M11 12 19 4M16 7l2 2M14 9l2 2" />
    </>
  ),
  shield: <path d="M12 3 5 6v5c0 4.5 3 8 7 10 4-2 7-5.5 7-10V6z" />,
  device: (
    <path d="M4 5.5a.5.5 0 0 1 .5-.5h15a.5.5 0 0 1 .5.5v10a.5.5 0 0 1-.5.5h-15a.5.5 0 0 1-.5-.5zM9 20h6M12 16v4" />
  ),
  signOut: (
    <>
      <path d="M14 4h4.5a.5.5 0 0 1 .5.5v15a.5.5 0 0 1-.5.5H14" />
      <path d="M10 8l-4 4 4 4M6 12h9" />
    </>
  ),
} satisfies Record<string, ReactElement>;

export type IconName = keyof typeof drawings;

/** Icon draws one icon. It is decorative: the words beside it carry the meaning, so screen readers do not read it. */
export function Icon({ name, large = false }: { readonly name: IconName; readonly large?: boolean }) {
  return (
    <svg className={large ? "icon large" : "icon"} viewBox="0 0 24 24" aria-hidden="true" focusable="false">
      {drawings[name]}
    </svg>
  );
}
