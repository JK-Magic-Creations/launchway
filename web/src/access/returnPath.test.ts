import { describe, expect, it } from "vitest";
import { returnPath, signInAddress } from "./returnPath.ts";

describe("returnPath", () => {
  it.each([
    ["/operator/account", "/operator/account"],
    ["/operator/account?tab=1#sessions", "/operator/account?tab=1#sessions"],
    ["/", "/"],
    ["/a/../installation", "/installation"],
    ["/%2F%2Fexample.org", "/%2F%2Fexample.org"],
  ])("follows the path %j of this origin", (raw, want) => {
    expect(returnPath(raw)).toBe(want);
  });

  it.each([
    ["nothing", null],
    ["an empty value", ""],
    ["another site", "https://example.org/"],
    ["another site without a scheme", "//example.org/x"],
    ["a dot segment that resolves to two slashes", "/..//example.org"],
    ["an escaped dot segment that resolves to two slashes", "/%2e%2e//example.org/x"],
    ["a backslash that browsers read as a slash", "/\\example.org"],
    ["a backslash later on", "/x\\y"],
    ["a tab before the slashes", "/\t/example.org"],
    ["a leading space", " /operator/account"],
    ["a newline", "/operator\n/account"],
    ["a script address", "javascript:alert(1)"],
    ["a data address", "data:text/html,hi"],
    ["a relative path", "operator/account"],
    ["the sign-in page", "/sign-in"],
    ["the sign-in page with a slash", "/sign-in/"],
    ["the sign-in page that would come back to itself", "/sign-in?next=/sign-in"],
    ["the setup page", "/setup"],
    ["a path through to the sign-in page", "/a/../sign-in"],
    ["a value too long to be a path", `/${"a".repeat(2048)}`],
  ])("refuses %s", (_, raw) => {
    expect(returnPath(raw)).toBeNull();
  });
});

describe("signInAddress", () => {
  it("carries the path to come back to, escaped", () => {
    expect(signInAddress("/operator/account?x=1&y=2")).toBe("/sign-in?next=%2Foperator%2Faccount%3Fx%3D1%26y%3D2");
  });

  it("carries nothing it would not follow", () => {
    expect(signInAddress("//example.org")).toBe("/sign-in");
    expect(signInAddress("/sign-in")).toBe("/sign-in");
  });
});
