import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { memberSession } from "../access/memberSession.ts";
import { ApiError, settled } from "../api/http.ts";
import { fakeServer, type Reply } from "../api/testing.server.ts";
import { asMember } from "../pages/testing.member.ts";
import { PipelinesList } from "./PipelinesList.tsx";

// The list asks again now and then; here it asks in tens of milliseconds.
vi.mock("./poll.ts", async (original) => ({
  ...(await original<typeof import("./poll.ts")>()),
  listEvery: 20,
}));

afterEach(() => {
  cleanup();
  vi.unstubAllGlobals();
});

const org = "/v1/organizations/acme";
const id = "0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a";
const pipeline = {
  id: `${id}71`,
  name: "p1",
  repository_url: "https://git.example.com/acme/r1.git",
  default_branch: "main",
  definition_path: "launchway.yml",
  settings: {},
  archived: false,
  created_at: "2026-01-01T00:00:00Z",
  updated_at: "2026-01-01T00:00:00Z",
};
const run = (status: string): Reply => ({
  status: 200,
  body: {
    items: [
      {
        id: `${id}11`,
        pipeline_id: pipeline.id,
        number: 1,
        status,
        ref: "main",
        started_by: { kind: "person", id: `${id}60` },
        cancel_requested: false,
        deadline: "2027-01-01T00:00:00Z",
        created_at: "2026-03-01T10:00:00Z",
      },
    ],
  },
});

async function open(items: object[], next: string | undefined, flights: readonly Reply[]) {
  fakeServer({
    ...asMember,
    [`GET ${org}/pipelines?limit=25`]: {
      status: 200,
      body: { items, ...(next === undefined ? {} : { next_cursor: next }) },
    },
    [`GET ${org}/pipelines/p1/flights?limit=10`]: flights,
  });
  await memberSession.read();
  render(<PipelinesList />);
  await screen.findByText("p1", {}, { timeout: 10_000 });
}

describe("the pipeline list while its page is open", () => {
  it("says how a row on the screen stands now", async () => {
    await open([pipeline], undefined, [run("running"), run("failed")]);
    expect((await screen.findAllByText("Failed", {}, { timeout: 10_000 })).length).toBeGreaterThan(0);
  }, 20_000);

  it("says that a search covers only the pipelines loaded, while there are more", async () => {
    await open([pipeline], "c1", [run("succeeded")]);
    expect(screen.queryByText(/cover the 1 pipelines loaded so far/)).toBeNull();
    fireEvent.change(screen.getByLabelText("Filter by name or repository"), { target: { value: "p" } });
    expect(screen.getByText(/cover the 1 pipelines loaded so far/)).toBeTruthy();
  }, 20_000);

  it("says nothing of the kind when the whole list is loaded", async () => {
    await open([pipeline], undefined, [run("succeeded")]);
    fireEvent.change(screen.getByLabelText("Filter by name or repository"), { target: { value: "p" } });
    expect(screen.queryByText(/loaded so far/)).toBeNull();
  }, 20_000);
});

describe("whether the server has decided a change", () => {
  const answered = (status: number | null) =>
    new ApiError({
      kind: "failed",
      status,
      code: null,
      detail: null,
      requestId: null,
      violations: [],
      retryAfter: null,
    });

  it("has when it refused for good, and has not when it gave no answer, could not take it or still works on it", () => {
    for (const status of [400, 401, 403, 404, 422]) {
      expect(settled(answered(status))).toBe(true);
    }
    for (const status of [null, 408, 409, 429, 500, 503, 504]) {
      expect(settled(answered(status))).toBe(false);
    }
    expect(settled(new Error("the page's own"))).toBe(false);
  });
});
