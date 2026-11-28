import { describe, expect, it } from "vitest";
import { me } from "../../test/fixtures";
import type { DashboardLayout, WidgetDef } from "../../api/dashboard";
import { add, dashboardRole, moveBy, moveTo, notOnLayout, remove, resize } from "./layout";

const L: DashboardLayout = { widgets: [{ id: "a", size: "s" }, { id: "b", size: "m" }, { id: "c", size: "l" }] };
const def = (id: string, sizes: WidgetDef["sizes"] = ["s", "m"]): WidgetDef => ({ id, title: id, description: "", view: "list", sizes, scopes: ["mine", "all"], source: "", settings: {} });

describe("the dashboard role", () => {
  it("is read from what the server says about the person", () => {
    expect(dashboardRole(me({ admin: true }), 0)).toBe("administrator");
    expect(dashboardRole(me({ admin: false, groups: ["platform-leads"] }), 0)).toBe("team-lead");
    expect(dashboardRole(me({ admin: false, groups: [], roles: { shop: "viewer" } }), 2)).toBe("approver");
    expect(dashboardRole(me({ admin: false, groups: [], roles: { shop: "operator" } }), 2)).toBe("developer");
    expect(dashboardRole(me({ admin: false, groups: [], roles: { shop: "viewer" } }), 0)).toBe("developer");
  });
});

describe("editing a layout", () => {
  it("moves a widget to a place, and by one step, never out of range", () => {
    expect(moveTo(L, "c", 0).widgets.map((w) => w.id)).toEqual(["c", "a", "b"]);
    expect(moveBy(L, "a", 1).widgets.map((w) => w.id)).toEqual(["b", "a", "c"]);
    expect(moveBy(L, "a", -1)).toBe(L);
    expect(moveBy(L, "c", 1)).toBe(L);
  });
  it("resizes and removes", () => {
    expect(resize(L, "a", "m").widgets[0].size).toBe("m");
    expect(remove(L, "b").widgets.map((w) => w.id)).toEqual(["a", "c"]);
  });
  it("adds from the catalog once, in a size, up to the longest dashboard", () => {
    const x = add(L, def("x"), 24);
    expect(x.widgets[3]).toEqual({ id: "x", size: "m", scope: "mine" });
    expect(add(x, def("x"), 24)).toBe(x);
    expect(add(L, def("y"), 3)).toBe(L);
    expect(notOnLayout(L, [def("a"), def("z")]).map((d) => d.id)).toEqual(["z"]);
  });
});
