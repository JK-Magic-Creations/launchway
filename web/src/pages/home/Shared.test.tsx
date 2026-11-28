import type { WidgetProps } from "./widgets";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import type { WidgetDef } from "../../api/dashboard";
import { me } from "../../test/fixtures";
import { scan } from "../../test/axe";
import { CustomWidgetCard } from "./Custom";
import { leadProjects, ShareDialog, SharedBanner } from "./Shared";

const offer = { project: "pay-api", name: "Pay team", by: "lena", at: 1 };
const noop = () => {};

describe("shared layouts on Home", () => {
  it("offers a Project's layout to a person who has none of their own, as a copy or to follow", async () => {
    const use = vi.fn();
    const { container } = render(<SharedBanner offers={[offer]} following={null} customized={false} busy={false} onUse={use} onStop={noop} onArrange={noop} />);
    expect(screen.getByText(/Use Pay team/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Use Pay team as a copy" }));
    await userEvent.click(screen.getByRole("button", { name: "Follow Pay team" }));
    expect(use.mock.calls).toEqual([["pay-api", "adopt"], ["pay-api", "follow"]]);
    expect(await scan(container)).toEqual([]);
  });
  it("is quiet for a person who arranged their own", () => {
    const { container } = render(<SharedBanner offers={[offer]} following={null} customized busy={false} onUse={noop} onStop={noop} onArrange={noop} />);
    expect(container).toBeEmptyDOMElement();
  });
  it("tells a follower what they follow, and lets them keep it or arrange their own", async () => {
    const stop = vi.fn(), arrange = vi.fn();
    render(<SharedBanner offers={[]} following={{ ...offer }} customized={false} busy={false} onUse={noop} onStop={stop} onArrange={arrange} />);
    expect(screen.getByText(/You are following/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: /Stop following/ }));
    await userEvent.click(screen.getByRole("button", { name: "Arrange my own" }));
    expect(stop).toHaveBeenCalledTimes(1);
    expect(arrange).toHaveBeenCalledTimes(1);
  });
  it("lets only the lead of a Project share with it", () => {
    const projects = [{ name: "pay-api" }, { name: "web" }] as never;
    expect(leadProjects(me({ admin: false, roles: { "pay-api": "admin", web: "operator" } }), projects)).toEqual(["pay-api"]);
    expect(leadProjects(me({ admin: true }), projects)).toEqual(["pay-api", "web"]);
    expect(leadProjects(me({ admin: false, roles: { web: "operator" } }), projects)).toEqual([]);
  });
  it("shares under a name, and stops sharing", async () => {
    const share = vi.fn().mockResolvedValue(undefined), unshare = vi.fn().mockResolvedValue(undefined), close = vi.fn();
    render(<ShareDialog projects={["pay-api"]} offers={[offer]} onShare={share} onUnshare={unshare} onClose={close} />);
    await userEvent.type(screen.getByLabelText("Name of the layout"), "On call");
    await userEvent.click(screen.getByRole("button", { name: "Share" }));
    await waitFor(() => expect(share).toHaveBeenCalledWith("pay-api", "On call"));
    await userEvent.click(screen.getByRole("button", { name: "Stop sharing" }));
    await waitFor(() => expect(unshare).toHaveBeenCalledWith("pay-api"));
  });
});

describe("custom widgets", () => {
  const def = (view: WidgetDef["view"]): WidgetDef => ({ id: "x-abc123", title: "Mine", description: "", view, sizes: ["m"], scopes: [], source: "", settings: {}, custom: { id: "x-abc123", title: "Mine", view, sizes: ["m"], audience: "person", source: { kind: "query" } } });
  let answer: unknown;
  beforeEach(() => {
    vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify(answer), { status: 200, headers: { "Content-Type": "application/json" } })));
  });
  afterEach(() => vi.unstubAllGlobals());
  const props = (view: WidgetDef["view"]) => ({ def: def(view), item: { id: "x-abc123", size: "m" as const }, me: me({}), now: 2000, onScope: noop, onUnavailable: noop, needs: {} as WidgetProps["needs"] });

  it("draws the rows of a list, with links on this server only", async () => {
    answer = { view: "list", count: 2, at: 1, rows: [{ label: "web #3", detail: "failed main", href: "/runs/r3", state: "bad" }, { label: "elsewhere", href: "https://example.com" }] };
    const { container } = render(<CustomWidgetCard {...props("list")} />);
    expect(await screen.findByRole("link", { name: "web #3" })).toHaveAttribute("href", "/runs/r3");
    expect(screen.queryByRole("link", { name: "elsewhere" })).toBeNull();
    expect(await scan(container)).toEqual([]);
  });
  it("draws a number with its unit, and says when a step is still making the rows", async () => {
    answer = { view: "number", count: 1, value: 12.34, unit: "s", at: 1, rows: [] };
    const { unmount } = render(<CustomWidgetCard {...props("number")} />);
    expect(await screen.findByText("12.3")).toBeInTheDocument();
    unmount();
    answer = { view: "table", count: 0, preparing: true, rows: [], at: 1 };
    render(<CustomWidgetCard {...props("table")} />);
    expect(await screen.findByText("Preparing…")).toBeInTheDocument();
  });
  it("shows a table with headers", async () => {
    answer = { view: "table", count: 1, at: 1, rows: [{ label: "a", detail: "b", value: "3" }] };
    render(<CustomWidgetCard {...props("table")} />);
    expect(await screen.findByRole("columnheader", { name: "Detail" })).toBeInTheDocument();
  });
});
