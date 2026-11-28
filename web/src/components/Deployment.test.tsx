import { render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import type { RunDetail } from "../api";
import { launchRun } from "../test/launchFixtures";
import { step } from "../test/fixtures";
import { DeploymentPanel } from "./Deployment";
import { locate } from "../nav/model";

afterEach(() => vi.unstubAllGlobals());

describe("the deployment panel", () => {
  it("links to the run page's ?launch= form, which is a route", () => {
    vi.stubGlobal("fetch", vi.fn().mockResolvedValue(new Response("{}", { status: 200, headers: { "content-type": "application/json" } })));
    const run = launchRun({} as RunDetail);
    render(<DeploymentPanel run={run} step={step({ id: "deploy-prod", kind: "deploy", environment: "prod" })} />);
    const href = screen.getByRole("link", { name: "Open this Launch" }).getAttribute("href")!;
    expect(href).toBe("/runs/run_7?launch=dep_1");
    expect(locate(href.split("?")[0]!)).not.toBeNull();
  });
});
