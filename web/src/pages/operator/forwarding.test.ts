import { describe, expect, it } from "vitest";
import { judgeForwarding } from "./forwarding.ts";

const forged = "203.0.113.251";
const you = "198.51.100.7";

describe("the check of forwarded addresses", () => {
  const judge = (forwarded_for: string[], proxies: number, client = you, peer = "10.0.0.1") =>
    judgeForwarding(you, forged, { client, peer, forwarded_for, proxies });

  it("is right when as many proxies are named as added an address", () => {
    expect(judge([forged, you], 1)).toMatch(/^Right/);
    expect(judge([forged, you, "192.0.2.1"], 2)).toMatch(/^Right/);
    expect(judge([you], 1)).toMatch(/^Right/);
  });

  it("finds a made-up address that was believed", () => {
    expect(judge([forged, you], 2, forged)).toMatch(/made-up address changed/);
  });

  it("finds the public proxy named where it adds nothing to read past, as behind a passed-through listener", () => {
    expect(judge([forged, you], 2)).toMatch(/more proxies are named/);
  });

  it("finds a proxy that is not named", () => {
    expect(judge([forged, you, "192.0.2.1"], 1, you)).toMatch(/fewer proxies/);
    expect(
      judgeForwarding("10.0.0.1", forged, {
        client: "10.0.0.1",
        peer: "10.0.0.1",
        forwarded_for: [forged, you],
        proxies: 1,
      }),
    ).toMatch(/proxy that connects/);
  });

  it("says when there is no proxy, and when the named ones added nothing", () => {
    expect(judge([forged], 0)).toMatch(/^No proxy/);
    expect(judge([forged], 1)).toMatch(/none added/);
  });
});
