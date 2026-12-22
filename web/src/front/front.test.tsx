import { cleanup, render, screen, waitFor, within } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import words from "../../gates/words.json";
import { fakeServer, problem, type Reply } from "../api/testing.server.ts";
import { App } from "../app/App.tsx";
import { asMember, nobody } from "../pages/testing.member.ts";

const line = "Your code’s runway to production.";

function open(path: string, routes: Readonly<Record<string, Reply>> = nobody) {
  cleanup();
  window.history.replaceState(null, "", path);
  const sent = fakeServer(routes);
  return { sent, ...render(<App />) };
}

const heading = (name: string) => screen.findByRole("heading", { level: 1, name });

const hrefs = (root: HTMLElement) =>
  [
    ...new Set(
      within(root)
        .queryAllByRole("link")
        .map((l) => l.getAttribute("href")),
    ),
  ].sort();

describe("the front page", () => {
  it("is what a visitor sees, with no frame of the application and only two ways on", async () => {
    const { sent, container } = open("/");
    await heading(line);
    expect(document.title).toBe("Launchway: your code’s runway to production");
    expect(hrefs(container)).toEqual(
      [`#${container.querySelector("main")?.id}`, "/", "/organization/sign-in", "/register"].sort(),
    );
    expect(screen.queryByRole("navigation")).toBeNull();
    expect(screen.queryByRole("button")).toBeNull();
    expect(screen.queryByRole("textbox")).toBeNull();
    expect(screen.getAllByRole("heading", { level: 1 })).toHaveLength(1);
    expect(screen.getByRole("heading", { level: 2, name: "Coming next" })).toBeTruthy();
    expect(container.textContent).not.toMatch(/request id|price|sponsor/i);
    for (const w of words.banned.map((b) => atob(b))) {
      expect((container.textContent ?? "").toLowerCase()).not.toMatch(new RegExp(`\\b${w}\\b`));
    }
    // It asks the server who is signed in and nothing else.
    expect(sent.map((s) => s.route).sort()).toEqual(["GET /v1/access/me", "GET /v1/access/member/me"]);
  });

  it("is not what a signed-in person sees", async () => {
    open("/", asMember);
    await screen.findByRole("navigation", { name: "Main" });
    expect(screen.queryByRole("heading", { name: line })).toBeNull();
    expect(screen.queryByRole("link", { name: "Register" })).toBeNull();
  });

  it("is shown when the server cannot say who is signed in", async () => {
    open("/", { ...nobody, "GET /v1/access/me": problem(503, "unavailable") });
    expect(await heading(line)).toBeTruthy();
  });

  it("sends a visitor who asks for another page to sign in, with the way back", async () => {
    for (const path of ["/api-explorer", "/installation", "/settings"]) {
      open(path);
      await heading("Sign in to an Organization");
      await waitFor(() => expect(window.location.pathname).toBe("/organization/sign-in"));
      expect(new URLSearchParams(window.location.search).get("next")).toBe(path);
      expect(screen.queryByRole("navigation")).toBeNull();
      expect(screen.queryByRole("link", { name: /operator/i })).toBeNull();
    }
  });
});

describe("the register page", () => {
  it("says that Organizations open by invitation, and asks for nothing", async () => {
    const { container } = open("/register");
    await heading("Register");
    expect(screen.getByText("New Organizations are opened by invitation for now.")).toBeTruthy();
    expect(container.querySelector("form, input, button")).toBeNull();
    expect(screen.getByRole("link", { name: "Sign in" }).getAttribute("href")).toBe("/organization/sign-in");
  });
});
