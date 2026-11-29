import { describe, expect, it } from "vitest";
import { me } from "../../test/fixtures";
import type { DashboardLayout, WidgetSize } from "../../api/dashboard";
import { add, dashboardRole, moveBy, moveTo, notOnLayout, remove, resize } from "./layout";

const L: DashboardLayout = { widgets: [{ id: "a", size: "s" }, { id: "b", size: "m" }, { id: "c", size: "l" }] };
const def = (id: string, sizes: WidgetSize[] = ["s", "m"]) => ({ id, sizes, controls: { viewing: true } });

describe("the dashboard role", () => {
  it("is read from what the server says about the person", () => {
    expect(dashboardRole(me({ admin: true }))).toBe("administrator");
    expect(dashboardRole(me({ admin: false, groups: ["platform-leads"] }))).toBe("team-lead");
    expect(dashboardRole(me({ admin: false, groups: ["release-approvers"], roles: { shop: "viewer" } }))).toBe("approver");
    expect(dashboardRole(me({ admin: false, groups: ["release-approvers"], roles: { shop: "operator" } }))).toBe("developer");
    expect(dashboardRole(me({ admin: false, groups: [], roles: { shop: "viewer" } }))).toBe("developer");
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
  it("adds a widget that may be there several times as many times as asked, each with its own id", () => {
    const note = { ...def("note"), multiple: true };
    const two = add(add(L, note, 24), note, 24);
    expect(two.widgets.slice(3).map((w) => w.id)).toEqual(["note", "note-2"]);
    expect(notOnLayout(two, [note]).map((d) => d.id)).toEqual(["note"]);
  });
  it("adds from the catalog once, in a size, up to the longest dashboard", () => {
    const x = add(L, def("x"), 24);
    expect(x.widgets[3]).toEqual({ id: "x", size: "s", scope: "mine" });
    expect(add(L, def("z", ["l", "m"]), 24).widgets[3].size).toBe("l"); // the first size is the default
    expect(add(L, { id: "y", sizes: ["s"] }, 24).widgets[3]).toEqual({ id: "y", size: "s" }); // no scope switch: no scope
    expect(add(x, def("x"), 24)).toBe(x);
    expect(add(L, def("y"), 3)).toBe(L);
    expect(notOnLayout(L, [def("a"), def("z")]).map((d) => d.id)).toEqual(["z"]);
  });
});
