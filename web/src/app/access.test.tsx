import { renderHook } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { useNavigation, usePage } from "./access.ts";
import type { Page } from "./define.ts";

vi.mock("./modules.ts", () => {
  const Blank = () => null;
  return {
    pages: [
      { path: "/b", title: "B", access: "public", component: Blank, nav: { label: "B", icon: "info", order: 20 } },
      { path: "/a", title: "A", access: "public", component: Blank, nav: { label: "A", icon: "home", order: 10 } },
      { path: "/hidden", title: "Hidden", access: "public", component: Blank },
      {
        path: "/audit",
        title: "Audit",
        access: { permission: "audit.read" },
        component: Blank,
        nav: { label: "Audit", icon: "info", order: 5 },
      },
    ] satisfies Page[],
  };
});

describe("access", () => {
  it("lists the public pages of the navigation in their order, and no page that needs a permission", () => {
    expect(renderHook(() => useNavigation()).result.current.map((p) => p.path)).toEqual(["/a", "/b"]);
  });

  it("opens a public page, and treats a page that needs a permission the caller lacks as no page", () => {
    expect(renderHook(() => usePage("/hidden")).result.current?.title).toBe("Hidden");
    expect(renderHook(() => usePage("/audit")).result.current).toBeUndefined();
  });
});
