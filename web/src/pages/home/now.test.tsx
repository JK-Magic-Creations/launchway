import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { fakeServer, problem } from "../../api/testing.server.ts";
import { Numbers } from "../../kit/Numbers.tsx";
import type { Now, Run } from "./data.ts";
import { NowList } from "./Now.tsx";

const steps = (run: string) => `GET /v1/organizations/acme/flights/${run}/steps?limit=200`;

const step = (step: string, status: string, needs: readonly string[] = [], exit?: number) => ({
  id: step,
  step,
  needs,
  status,
  attempt: 1,
  ...(exit === undefined ? {} : { exit_code: exit }),
});

function line(pipeline: string, state: Now["state"], waits: Run["waits"] = null): Now {
  const status = state === "failing" ? "failed" : state;
  return {
    state,
    run: {
      id: pipeline,
      number: 3,
      pipeline,
      repository: "checkout",
      status,
      ref: "main",
      commit: null,
      startedBy: { kind: "person", id: "p" },
      createdAt: "2026-01-01T00:00:00Z",
      startedAt: null,
      finishedAt: null,
      waits,
    },
  };
}

const lines = () => screen.getAllByRole("listitem").map((li) => li.textContent ?? "");

describe("the lines of what stands now", () => {
  it("says which step failed, with its exit code when it has one, and which one runs", async () => {
    fakeServer({
      [steps("api")]: {
        status: 200,
        body: { items: [step("fetch", "succeeded"), step("test", "failed", ["fetch"], 2)] },
      },
      [steps("docs")]: { status: 200, body: { items: [step("build", "failed")] } },
      [steps("web")]: {
        status: 200,
        body: { items: [step("fetch", "succeeded"), step("push", "running", ["fetch"])] },
      },
    });
    render(<NowList slug="acme" now={[line("api", "failing"), line("docs", "failing"), line("web", "running")]} />);
    expect(await screen.findByText("test: Failed")).toBeTruthy();
    expect(lines().join(" ")).toContain("test failed with exit code 2");
    expect(lines().join(" ")).toContain("build failed, run 3");
    expect(lines().join(" ")).toContain("Step 2 of 2, push");
    expect(screen.getAllByText("See why").map((e) => e.className)).toEqual(["button primary", "button secondary"]);
  });

  it("says what it can without the steps, why a run waits, and how many lines are not shown", async () => {
    fakeServer({
      [steps("a")]: problem(503, "unavailable"),
      [steps("b")]: { status: 200, body: { items: [] } },
      [steps("c")]: { status: 200, body: { items: [step("build", "queued")] } },
    });
    render(
      <NowList
        slug="acme"
        now={[
          line("a", "failing"),
          line("b", "queued", "no_station"),
          line("c", "running"),
          line("d", "queued"),
          line("e", "queued"),
        ]}
      />,
    );
    expect(await screen.findByText("build: Waiting for a Station")).toBeTruthy();
    const all = lines().join(" ");
    expect(all).toContain("The run failed");
    expect(all).toContain("No Station can take it yet");
    expect(all).toContain("Running, run 3");
    expect(all).toContain("A Station has not read its pipeline file yet");
    expect(screen.getByRole("link", { name: "1 more" })).toBeTruthy();
  });

  it("says that the Git server is waited for when a step is held back for it", () => {
    fakeServer({});
    render(<NowList slug="acme" now={[line("a", "queued", "git_unconfirmed")]} />);
    expect(lines().join(" ")).toContain("The Git server has not confirmed its commit yet");
  });

  it("says that an older run is waited for while it stops", () => {
    fakeServer({});
    render(<NowList slug="acme" now={[line("a", "queued", "older_stopping")]} />);
    expect(lines().join(" ")).toContain("Waiting for an older run to stop");
    expect(lines().join(" ")).not.toContain("pipeline file");
  });

  it("draws a number with or without the line under it and the chart beside it", () => {
    render(
      <Numbers
        label="A period"
        items={[
          { id: "a", label: "Runs", value: "3" },
          { id: "b", label: "Passed", value: "100%", sub: "of those that ended", chart: <span>chart</span> },
        ]}
      />,
    );
    const strip = screen.getByRole("region", { name: "A period" });
    expect(strip.textContent).toBe("Runs3Passed100%of those that endedchart");
  });
});
