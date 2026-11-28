import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import { me } from "../../test/fixtures";
import { scan } from "../../test/axe";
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
