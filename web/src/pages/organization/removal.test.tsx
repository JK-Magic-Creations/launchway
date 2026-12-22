import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { beforeEach, describe, expect, it } from "vitest";
import { memberSession } from "../../access/memberSession.ts";
import { fakeServer, problem, type Reply } from "../../api/testing.server.ts";
import { App } from "../../app/App.tsx";
import { fakeAuthenticator } from "../../webauthn/testing.passkeys.ts";
import { asMember, member, memberMe } from "../testing.member.ts";

type Routes = Readonly<Record<string, Reply | readonly Reply[]>>;

const sam = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4d01";
const thing = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4d0";
const base = "/v1/organizations/acme";
const list = `GET ${base}/members?limit=50`;
const remove = `DELETE ${base}/members/${sam}`;
const made = `GET ${base}/members/${sam}/made?limit=20`;
const former = `GET ${base}/former-members?limit=20`;
const forget = `DELETE ${base}/former-members/${sam}`;
const at = "2026-01-02T03:04:05Z";

const page = (items: readonly unknown[], more: object = {}): Reply => ({ status: 200, body: { items, ...more } });
const alex = { ...member(memberMe.member, "owner"), name: "Alex Example" };
const samIn = { ...member(sam), name: "Sam Example", origin: "invited" };
const left = { id: sam, name: "Sam Example", left_at: at };
const recorded = { unrecorded: false, unrecorded_join_codes: false };
const none = page([], recorded);

function open(routes: Routes) {
  window.history.replaceState(null, "", "/o/acme/members");
  const sent = fakeServer({ ...asMember, [list]: page([alex, samIn]), [made]: none, ...routes });
  render(<App />);
  return sent;
}

const ask = async () => fireEvent.click(await screen.findByRole("button", { name: "Remove member Sam Example" }));
const question = () => screen.findByRole("group", { name: "Remove Sam Example from acme?" });

beforeEach(() => {
  memberSession.forget();
  fakeAuthenticator();
});

describe("removing a member", () => {
  it("says what ends, what stays with links, and what happens to their passkeys, then removes them", async () => {
    const sent = open({
      [list]: [page([alex, samIn]), page([alex])],
      [former]: [page([]), page([left])],
      [made]: page(
        [
          { id: `${thing}1`, kind: "service_account", name: "deployer", created_at: at },
          { id: `${thing}2`, kind: "deploy_key", name: "mirror", created_at: at },
          { id: `${thing}3`, kind: "station_pool", name: "builders", created_at: at },
          { id: `${thing}4`, kind: "service_token", name: "nightly", created_at: at },
          { id: `${thing}5`, kind: "identity_connection", name: "Example ID", created_at: at },
        ],
        { unrecorded: true, unrecorded_join_codes: false },
      ),
      [remove]: { status: 204 },
    });
    await ask();
    const asked = await question();
    expect(asked.textContent).toContain("Within two seconds, on every server");
    expect(asked.textContent).toContain("Copies they have already cloned stay with them");
    expect(asked.textContent).toContain("passkeys and SSH keys are deleted after a day");
    const stays = await within(asked).findByRole("list", { name: "What stays" });
    expect(
      within(stays)
        .getAllByRole("link")
        .map((l) => l.getAttribute("href")),
    ).toEqual([
      `/o/acme/trail?target=${thing}1`,
      "/deploy-keys",
      "/stations",
      `/o/acme/trail?target=${thing}4`,
      "/identity-providers",
    ]);
    expect(within(asked).getByText(/the maker is not recorded/)).toBeTruthy();
    expect(sent.some((s) => s.route === remove)).toBe(false);
    fireEvent.click(within(asked).getByRole("button", { name: "Remove Sam Example" }));
    expect(await screen.findByText("Sam Example is removed.")).toBeTruthy();
    expect(sent.find((s) => s.route === remove)?.headers.get("X-Launchway-CSRF")).toBe("1");
    expect(await screen.findByRole("list", { name: "Former members" })).toBeTruthy();
  });

  it("changes nothing when the question is answered with No, and gives the focus back", async () => {
    const sent = open({});
    await ask();
    const asked = await question();
    expect(await within(asked).findByText(/Nothing that stays is recorded/)).toBeTruthy();
    expect(within(asked).queryByText(/the maker is not recorded/)).toBeNull();
    expect(within(asked).queryByText(/no recorded maker/)).toBeNull();
    fireEvent.click(within(asked).getByRole("button", { name: "No, keep them" }));
    expect(document.activeElement?.textContent).toBe("Remove");
    expect(sent.some((s) => s.route === remove)).toBe(false);
  });

  it("lists the Stations they brought, each with a way to revoke it, and says that open codes without a maker go on", async () => {
    const station = `${thing}6`;
    const revoke = `DELETE ${base}/stations/${station}`;
    const sent = open({
      [made]: page([{ id: station, kind: "station", name: "builders", created_at: at }], {
        ...recorded,
        unrecorded_join_codes: true,
      }),
      [revoke]: [problem(404, "not_found"), { status: 204 }],
    });
    await ask();
    const asked = await question();
    const stays = await within(asked).findByRole("list", { name: "What stays" });
    expect(stays.textContent).toContain(`Station ${station} in the pool builders`);
    expect(within(asked).getByText(/no recorded maker/).textContent).toContain("within 7 days");
    const press = () => fireEvent.click(within(stays).getByRole("button", { name: `Revoke Station ${station}` }));
    press();
    expect(sent.some((s) => s.route === revoke)).toBe(false);
    press();
    expect(await within(stays).findByText("This Station is gone")).toBeTruthy();
    press();
    press();
    expect(await within(stays).findByText("It is revoked.")).toBeTruthy();
    expect(sent.some((s) => s.route === remove)).toBe(false);
  });

  it("waits until what stays was read", async () => {
    open({});
    await ask();
    const asked = screen.getByRole("group", { name: "Remove Sam Example from acme?" });
    const button = within(asked).getByRole("button", { name: "Remove Sam Example" }) as HTMLButtonElement;
    expect(button.disabled).toBe(true);
    await within(asked).findByText(/Nothing that stays is recorded/);
    expect(button.disabled).toBe(false);
  });

  it("says before a demotion that tokens, invitations and join codes end", async () => {
    open({ [list]: page([alex, { ...samIn, role: "owner" }]) });
    fireEvent.click(await screen.findByRole("button", { name: "Change role of member Sam Example" }));
    expect(screen.queryByText(/Their API tokens end/)).toBeNull();
    fireEvent.change(screen.getByLabelText("Role"), { target: { value: "viewer" } });
    expect(screen.getByText(/Their API tokens end/)).toBeTruthy();
  });

  it("says why the last Owner stays", async () => {
    const own = `${base}/members/${memberMe.member}`;
    open({
      [`GET ${own}/made?limit=20`]: problem(503, "unavailable"),
      [`DELETE ${own}`]: problem(409, "conflict"),
    });
    fireEvent.click(await screen.findByRole("button", { name: "Remove member Alex Example" }));
    const asked = await screen.findByRole("group", { name: "Remove yourself from acme?" });
    expect(await within(asked).findByRole("alert")).toBeTruthy();
    // What stays could not be read: the removal waits for a word of its own.
    const button = within(asked).getByRole("button", { name: "Remove yourself" });
    expect((button as HTMLButtonElement).disabled).toBe(true);
    fireEvent.click(within(asked).getByRole("button", { name: "Go on without the list" }));
    expect((button as HTMLButtonElement).disabled).toBe(false);
    fireEvent.click(button);
    expect(await within(asked).findByText("The Organization needs an Owner who can sign in")).toBeTruthy();
  });

  it("offers nothing for an Owner the host's command made, and says so", async () => {
    open({ [list]: page([alex, { ...member(sam, "owner"), name: "Sam Example", origin: "host" }]) });
    expect(await screen.findByText(/they cannot be removed or given another role here/)).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Remove member Sam Example" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Change role of member Sam Example" })).toBeNull();
  });

  it("offers nothing to a viewer", async () => {
    const sent = open({ "GET /v1/access/member/me": { status: 200, body: { ...memberMe, role: "viewer" } } });
    expect(await screen.findByRole("heading", { name: "Sam Example" })).toBeTruthy();
    expect(screen.queryByRole("button", { name: /^Remove member/ })).toBeNull();
    expect(screen.queryByRole("heading", { name: "Former members" })).toBeNull();
    expect(sent.some((s) => s.route === former)).toBe(false);
  });
});

describe("the former members", () => {
  it("says who left with what they did, and forgets one after asking", async () => {
    const sent = open({
      [former]: [page([left]), page([])],
      [forget]: [problem(404, "not_found"), { status: 204 }],
    });
    const names = await screen.findByRole("list", { name: "Former members" });
    expect(within(names).getByRole("link", { name: "What they did" }).getAttribute("href")).toBe(
      `/o/acme/trail?actor=${sam}`,
    );
    const twice = async () => {
      fireEvent.click(within(names).getByRole("button", { name: "Forget Sam Example" }));
      fireEvent.click(within(names).getByRole("button", { name: "Forget Sam Example" }));
    };
    await twice();
    expect(await within(names).findByText("This name is gone already")).toBeTruthy();
    await waitFor(() => expect(within(names).getByRole("button", { name: "Forget Sam Example" })).toBeTruthy());
    await twice();
    expect(await screen.findByText("The name is deleted.")).toBeTruthy();
    expect(await screen.findByText("Nobody has left, or the names are gone.")).toBeTruthy();
    expect(sent.filter((s) => s.route === forget)).toHaveLength(2);
    fireEvent.click(screen.getByRole("button", { name: "Dismiss this notice" }));
    expect(screen.queryByText("The name is deleted.")).toBeNull();
  });

  it("says that they could not be read", async () => {
    open({ [former]: problem(503, "unavailable") });
    expect(await screen.findByRole("alert")).toBeTruthy();
  });
});
