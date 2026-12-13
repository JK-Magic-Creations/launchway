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
  building: (
    <>
      <path d="M5 20V4.5a.5.5 0 0 1 .5-.5h8a.5.5 0 0 1 .5.5V20M14 9h4.5a.5.5 0 0 1 .5.5V20M3 20h18" />
      <path d="M8.5 8h2M8.5 12h2M8.5 16h2" />
    </>
  ),
  people: (
    <>
      <circle cx="9" cy="8.5" r="3.3" />
      <path d="M3 19.5a6 6 0 0 1 12 0M15.5 5.4a3.3 3.3 0 0 1 0 6.2M17.5 14a6 6 0 0 1 3.5 5.5" />
    </>
  ),
  trail: (
    <>
      <circle cx="12" cy="12" r="8.5" />
      <path d="M12 7.5V12l3 2" />
    </>
  ),
  plus: <path d="M12 5v14M5 12h14" />,
  code: <path d="M8.5 7 3.5 12l5 5M15.5 7l5 5-5 5M13.5 5l-3 14" />,
  link: <path d="M10 14a4 4 0 0 0 5.7 0l3-3a4 4 0 0 0-5.7-5.7l-1 1M14 10a4 4 0 0 0-5.7 0l-3 3a4 4 0 0 0 5.7 5.7l1-1" />,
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
