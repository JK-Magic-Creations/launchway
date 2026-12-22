import { cleanup, fireEvent, render, screen } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { fakeServer, problem } from "../../api/testing.server.ts";
import { ForwardingCheck } from "./ForwardingCheck.tsx";

afterEach(cleanup);

const route = "GET /v1/access/installation";
const check = () => fireEvent.click(screen.getByRole("button", { name: "Check the forwarded addresses" }));

describe("checking the forwarded addresses", () => {
  it("sends an address it made up and says that it was not believed", async () => {
    const request = { client: "198.51.100.4", peer: "10.0.0.2", forwarded_for: ["203.0.113.251"], proxies: 0 };
    const sent = fakeServer({ [route]: { status: 200, body: { request } } });
    render(<ForwardingCheck client="198.51.100.4" />);
    check();
    expect(screen.getByRole("status").textContent).toBe("Checking");
    expect(
      await screen.findByText("No proxy is in front and none is named: each caller counts as itself."),
    ).toBeTruthy();
    expect(sent[0]?.headers.get("X-Forwarded-For")).toBe("203.0.113.251");
  });

  it("says that the check could not be made when the server refuses", async () => {
    fakeServer({ [route]: problem(503, "unavailable") });
    render(<ForwardingCheck client="198.51.100.4" />);
    check();
    expect(await screen.findByText("The check could not be made. Try again.")).toBeTruthy();
  });
});
