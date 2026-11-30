import { cleanup, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it, vi } from "vitest";
import { MeContext } from "../auth";
import { me } from "../test/fixtures";
import { inspection } from "../test/standardsFixtures";
import { InspectionPanel } from "./Inspection";

afterEach(() => { cleanup(); vi.unstubAllGlobals(); });

const serve = (body: unknown) => vi.stubGlobal("fetch", vi.fn(async () => new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } })));
const show = () => render(<MeContext.Provider value={me()}><InspectionPanel runId="run_7" project="shop-api" version="1" /></MeContext.Provider>);

// A scan that did not run is never shown as a pass or as "found nothing": the three outcomes read apart.
describe("the outcomes of a scan", () => {
  it("shows ran with nothing, ran with something, and could not run with its reason", async () => {
    serve({
      ...inspection(false), findings: [], matched: 0, counts: {}, scans_ran: 1, scans_total: 3, incomplete: ["vuln-deps"],
      summary: "Passed, but 1 of 3 scans could not run: this change introduces nothing at high or above in what was scanned.",
      checks: [
        { id: "secrets", title: "Secrets in the repository's history", state: "block", ran: true, outcome: "nothing_found", new: 0, total: 0 },
        { id: "sast-go", title: "Security rules for Go code", state: "advise", ran: true, outcome: "found", new: 0, total: 4 },
        { id: "vuln-deps", title: "Known vulnerabilities in dependencies", state: "block", ran: false, outcome: "could_not_run", reason: "the OSV advisory database (api.osv.dev) could not be reached", new: 0, total: 0 },
      ],
    });
    show();
    expect(await screen.findByText("Passed, but some scans could not run")).toBeTruthy();
    expect(screen.queryByText("Passed")).toBeNull();
    expect(screen.getByText("ran, found nothing")).toBeTruthy();
    expect(screen.getByText("ran, found something")).toBeTruthy();
    expect(screen.getByText("could not run")).toBeTruthy();
    expect(screen.getByText(/api\.osv\.dev\) could not be reached/)).toBeTruthy();
    expect(screen.getByText("The checks that ran found nothing.")).toBeTruthy();
  });

  it("reads as a plain pass only when every scan ran", async () => {
    serve({ ...inspection(false), findings: [], matched: 0, counts: {}, checks: [{ id: "secrets", title: "Secrets", state: "block", ran: true, outcome: "nothing_found", new: 0, total: 0 }] });
    show();
    expect(await screen.findByText("Passed")).toBeTruthy();
  });
});
