import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { memberSession } from "../access/memberSession.ts";
import { operatorSession } from "../access/session.ts";
import { About } from "./About.tsx";
import { Crash } from "./Crash.tsx";
import { Home } from "./Home.tsx";
import { NotFound } from "./NotFound.tsx";
import { offered } from "./operations.ts";
import { contractInfo } from "./server.ts";
import { me } from "./testing.operator.ts";

const contract = {
  openapi: "3.1.0",
  info: { title: "Launchway API", version: "1" },
  paths: {
    "/v1/ping": { get: { operationId: "ping", summary: "Check that the server answers", "x-launchway-auth": "none" } },
    "/v1/organizations/{organization}/echo": {
      post: { operationId: "echo", summary: "Repeat a message back", "x-launchway-auth": "required" },
      parameters: [],
    },
    "/v1/odd": { get: { operationId: "odd" }, put: "not an operation" },
    "/v1/broken": "not a path item",
  },
};

type Reply = { status: number; body: unknown; id?: string };

function server(replies: Record<string, Reply | "no answer">): void {
  vi.stubGlobal("fetch", (url: string) => {
    const r = replies[url];
    if (r === undefined || r === "no answer") {
      return Promise.reject(new TypeError("Failed to fetch"));
    }
    const problem = r.status >= 400;
    return Promise.resolve(
      new Response(JSON.stringify(r.body), {
        status: r.status,
        headers: {
          "Content-Type": problem ? "application/problem+json" : "application/json",
          ...(r.id === undefined ? {} : { "X-Request-Id": r.id }),
        },
      }),
    );
  });
}

const ready: Record<string, Reply> = {
  "/v1/health": { status: 200, body: { status: "ok" }, id: "id-health" },
  "/v1/ready": { status: 200, body: { status: "ok" } },
  "/v1/openapi.json": { status: 200, body: contract, id: "id-contract" },
};

const unavailable: Reply = {
  status: 503,
  body: {
    type: "t",
    title: "t",
    status: 503,
    code: "unavailable",
    detail: "The database does not answer.",
    request_id: "id-503",
  },
};

const signedOut: Reply = {
  status: 401,
  body: { type: "t", title: "t", status: 401, code: "unauthenticated", detail: "Sign in.", request_id: "id-401" },
};

describe("Home", () => {
  beforeEach(async () => {
    server({ "/v1/access/me": { status: 200, body: me }, "/v1/access/member/me": signedOut });
    await operatorSession.read();
    await memberSession.read();
  });

  it("asks the server nothing while it is not known whether the operator is a member too", async () => {
    memberSession.forget();
    const asked = vi.fn(() => Promise.reject(new TypeError("Failed to fetch")));
    vi.stubGlobal("fetch", asked);
    render(<Home />);
    expect(screen.getByRole("status").textContent).toBe("Reading your session…");
    expect(asked).not.toHaveBeenCalled();
  });

  it("shows a ready server, with each request id", async () => {
    server(ready);
    render(<Home />);
    expect(screen.getByRole("status").textContent).toBe("Reading the state of the server…");
    expect(await screen.findByText("The server is running and ready.")).toBeTruthy();
    expect(screen.getByText("Launchway API, version 1")).toBeTruthy();
    expect(screen.getByText("id-health").tagName).toBe("CODE");
    expect(screen.getByText("None")).toBeTruthy();
    expect(screen.queryByRole("alert")).toBeNull();
  });

  it("shows a server that is not ready, with the problem and its request id", async () => {
    server({ ...ready, "/v1/ready": unavailable });
    render(<Home />);
    expect(await screen.findByText("The server is running, and not ready to take requests.")).toBeTruthy();
    expect(screen.getByText("No: The server cannot take requests now")).toBeTruthy();
    expect(screen.getByRole("alert").textContent).toContain("The database does not answer.");
    expect(screen.getAllByText("id-503")).toHaveLength(2);
  });

  it("shows a server that does not answer, and a contract with no title", async () => {
    server({ "/v1/openapi.json": { status: 200, body: {} } });
    render(<Home />);
    expect(await screen.findByText("The server did not answer the health check.")).toBeTruthy();
    expect(screen.getByText("A document without a title or version")).toBeTruthy();
  });

  it("checks again on request and says how it went, until dismissed", async () => {
    server(ready);
    render(<Home />);
    await screen.findByText("The server is running and ready.");
    server({ ...ready, "/v1/ready": unavailable });
    fireEvent.click(screen.getByRole("button", { name: "Check again" }));
    expect(
      await screen.findByText("Checked again: The server is running, and not ready to take requests."),
    ).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Dismiss this notice" }));
    expect(screen.queryByText(/Checked again/)).toBeNull();
  });
});

describe("About", () => {
  it("lists the operations of the contract the server serves, and finds them by words", async () => {
    server(ready);
    render(<About />);
    expect(await screen.findByText("Launchway API, version 1.")).toBeTruthy();
    expect(screen.getAllByRole("row")).toHaveLength(4);
    expect(screen.getByText("Repeat a message back")).toBeTruthy();
    fireEvent.change(screen.getByLabelText("Find an operation"), { target: { value: "  PING  answers " } });
    expect(screen.getAllByRole("row")).toHaveLength(2);
    fireEvent.change(screen.getByLabelText("Find an operation"), { target: { value: "nothing like it" } });
    expect(screen.getByRole("heading", { name: "No operation matches" })).toBeTruthy();
    expect(screen.getByText("Try fewer or other words.")).toBeTruthy();
  });

  it("says when the contract has no title and no operation", async () => {
    server({ "/v1/openapi.json": { status: 200, body: { info: { title: 1 } } } });
    render(<About />);
    expect(await screen.findByText("The contract names no title or version.")).toBeTruthy();
    expect(screen.getByText("The contract lists no operation.")).toBeTruthy();
  });

  it("shows why the contract could not be read", async () => {
    server({ "/v1/openapi.json": unavailable });
    render(<About />);
    expect((await screen.findByRole("alert")).textContent).toContain("Request id: id-503");
  });
});

describe("the contract readers", () => {
  it("read a title and version, or nothing", () => {
    expect(contractInfo(contract)).toEqual({ title: "Launchway API", version: "1" });
    expect(contractInfo(null)).toBeNull();
    expect(contractInfo({ info: [] })).toBeNull();
  });

  it("list the operations, with a summary or else the id", () => {
    expect(offered(contract)).toEqual([
      { id: "odd", method: "GET", path: "/v1/odd", summary: "odd", signIn: true },
      {
        id: "echo",
        method: "POST",
        path: "/v1/organizations/{organization}/echo",
        summary: "Repeat a message back",
        signIn: true,
      },
      { id: "ping", method: "GET", path: "/v1/ping", summary: "Check that the server answers", signIn: false },
    ]);
    expect(offered([])).toEqual([]);
  });
});

describe("the other pages", () => {
  it("NotFound offers the way home", () => {
    render(<NotFound />);
    expect(screen.getByRole("link", { name: "go to Home" }).getAttribute("href")).toBe("/");
  });

  it("Crash names what failed and loads the page again", () => {
    const reload = vi.fn();
    vi.stubGlobal("location", { ...window.location, reload });
    const { rerender } = render(<Crash error={new Error("boom")} />);
    expect(screen.getByText("boom")).toBeTruthy();
    fireEvent.click(screen.getByRole("button", { name: "Load the page again" }));
    expect(reload).toHaveBeenCalledOnce();
    rerender(<Crash error="plain words" whole={true} />);
    expect(screen.getByText("plain words")).toBeTruthy();
    expect(screen.getByRole("heading", { level: 1, name: "The application failed" })).toBeTruthy();
    expect(screen.queryByText(/The rest of the application still works/)).toBeNull();
  });
});

describe("main", () => {
  it("draws the application in the root element", async () => {
    vi.stubGlobal("fetch", () => Promise.resolve(new Response(null, { status: 401 })));
    document.body.innerHTML = '<div id="root"></div>';
    await import("../main.tsx");
    await waitFor(() =>
      expect(document.querySelector("#root h1")?.textContent).toBe("Your code’s runway to production."),
    );
  });

  it("shows the failure page alone when the frame itself fails", async () => {
    vi.spyOn(console, "error").mockImplementation(() => undefined);
    vi.resetModules();
    vi.doMock("../app/App.tsx", () => ({
      App: () => {
        throw new Error("the frame broke");
      },
    }));
    document.body.innerHTML = '<div id="root"></div>';
    await import("../main.tsx");
    await waitFor(() => expect(document.querySelector("#root h1")?.textContent).toBe("The application failed"));
    expect(document.querySelector("#root main.crashed")).not.toBeNull();
    vi.doUnmock("../app/App.tsx");
  });

  it("stops at once on a page that has no root element", async () => {
    vi.resetModules();
    document.body.innerHTML = "";
    await expect(import("../main.tsx")).rejects.toThrow("the page has no element with the id root");
  });
});
