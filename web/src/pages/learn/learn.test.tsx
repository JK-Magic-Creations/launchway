import { cleanup, render, screen, within } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { memberSession, rememberOrganization } from "../../access/memberSession.ts";
import { fakeServer } from "../../api/testing.server.ts";
import { asMember, memberMe } from "../testing.member.ts";
import { Downloads } from "./Downloads.tsx";
import { Learn } from "./Learn.tsx";
import { lessons } from "./lessons.ts";
import { learnListPages, learnSamplePages } from "./pages.ts";
import { progressOf } from "./progress.ts";

afterEach(() => {
  vi.unstubAllEnvs();
  cleanup();
});

const org = "/v1/organizations/acme";

describe("Learn and Downloads", () => {
  it("has Learn always and Downloads only with sample data, both at the foot of the sidebar", () => {
    expect(learnListPages.map((p) => `${p.path} ${p.nav?.foot}`)).toEqual(["/learn true"]);
    expect([...learnListPages, ...learnSamplePages].map((p) => `${p.path} ${p.nav?.foot}`)).toEqual([
      "/learn true",
      "/downloads true",
    ]);
  });

  it("Downloads has a card for each platform with the install command and the checksum", () => {
    render(<Downloads />);
    expect(screen.getByRole("heading", { level: 1, name: "Downloads" })).toBeTruthy();
    const cli = screen.getByRole("region", { name: "The command line" });
    expect(within(cli).getAllByRole("region")).toHaveLength(4);
    expect(within(cli).getByText("brew install launchway")).toBeTruthy();
    expect(within(screen.getByRole("region", { name: "The Station" })).getAllByText(/^sha256 /)).toHaveLength(2);
    expect(screen.getByText("Sample data")).toBeTruthy();
  });

  it("Downloads leads with the visitor's own platform, as its focal card, and keeps the others behind a click", () => {
    const leads = [
      ["Mozilla/5.0 (Windows NT 10.0; Win64; x64)", "Windows"],
      ["Mozilla/5.0 (X11; Linux aarch64)", "Linux, 64-bit Arm"],
      ["Mozilla/5.0 (X11; Linux x86_64)", "Linux, 64-bit Intel or AMD"],
    ] as const;
    for (const [agent, name] of leads) {
      vi.spyOn(navigator, "userAgent", "get").mockReturnValue(agent);
      const { container, unmount } = render(<Downloads />);
      expect(container.querySelectorAll("[data-focal]")).toHaveLength(1);
      const own = container.querySelector("[data-focal]");
      expect(own?.textContent).toContain("Your platform");
      expect(own?.textContent).toContain(name);
      expect(container.querySelectorAll("details")).toHaveLength(2);
      unmount();
    }
  });

  it("Downloads leads with the first platform of a product that has none for the visitor's", () => {
    vi.spyOn(navigator, "userAgent", "get").mockReturnValue("Mozilla/5.0 (Macintosh; Intel Mac OS X 14_0)");
    const { container } = render(<Downloads />);
    const station = screen.getByRole("region", { name: "The Station" });
    expect(within(station).getByText("Linux, 64-bit Intel or AMD", { selector: "h2" })).toBeTruthy();
    expect(container.querySelector("[data-focal]")?.textContent).toContain("macOS");
  });

  it("Learn judges each lesson from what the Organization holds, and does not guess the rest", async () => {
    fakeServer({
      ...asMember,
      "GET /v1/access/member/ssh-keys": { status: 200, body: { keys: [{ id: "k" }] } },
      [`GET ${org}/git/repositories?limit=100`]: {
        status: 200,
        body: { items: [{ id: "a", created_at: "2026-01-01T00:00:00Z", updated_at: "2026-01-02T00:00:00Z" }] },
      },
      [`GET ${org}/pipelines?limit=25`]: { status: 200, body: { items: [] } },
      [`GET ${org}/station-pools?limit=100`]: { status: 200, body: { items: [] } },
      [`GET ${org}/members?limit=100`]: { status: 200, body: { items: [{ id: memberMe.member }] } },
      [`GET ${org}/deploy-keys`]: {
        status: 403,
        body: {
          type: "urn:launchway:problem:forbidden",
          title: "forbidden",
          status: 403,
          code: "forbidden",
          request_id: "r",
        },
      },
    });
    await memberSession.read();
    rememberOrganization("acme");
    render(<Learn />);
    expect(await screen.findByText("3 of 8 done")).toBeTruthy();
    expect(screen.getByText("Create a repository")).toBeTruthy();
    expect(screen.getByText("Not known")).toBeTruthy();
    expect(screen.getAllByText("Done")).toHaveLength(3);
    expect(screen.getAllByRole("link", { name: "Open it" }).length).toBeGreaterThan(3);
  });

  it("Learn asks for the Organization when it is not known", async () => {
    rememberOrganization(null);
    fakeServer(asMember);
    await memberSession.read();
    render(<Learn />);
    expect(screen.getByRole("heading", { name: "Name your Organization first" })).toBeTruthy();
  });
});

describe("progress", () => {
  it("is to do while reading, and not known when a read was left out", () => {
    const loading = { state: "loading" } as const;
    const out = { state: "left-out" } as const;
    const reads = {
      repositories: loading,
      runs: loading,
      stations: loading,
      members: loading,
      sshKeys: loading,
      deployKeys: loading,
    };
    expect(progressOf("ssh", reads)).toBe("todo");
    expect(progressOf("run", reads)).toBe("todo");
    expect(progressOf("station", reads)).toBe("todo");
    const none = { ...reads, repositories: out, runs: out, stations: out, members: out, sshKeys: out, deployKeys: out };
    for (const l of lessons) {
      expect(progressOf(l.id, none)).toBe("unknown");
    }
    expect(lessons).toHaveLength(8);
  });
});
