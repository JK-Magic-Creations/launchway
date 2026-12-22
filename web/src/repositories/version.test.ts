import { afterEach, describe, expect, it, vi } from "vitest";
import { fakeServer, problem } from "../api/testing.server.ts";
import { readVersion } from "./version.ts";

afterEach(() => {
  vi.unstubAllGlobals();
});

const route = "GET /v1/organizations/acme/git/repositories/tools";

describe("the version of a repository", () => {
  it("is the ETag the read answers with, and nothing when it sends none", async () => {
    fakeServer({
      [route]: [
        { status: 200, body: { name: "tools" }, etag: '"v2"' },
        { status: 200, body: {} },
      ],
    });
    const signal = new AbortController().signal;
    expect(await readVersion("acme", "tools", signal)).toEqual({ repository: { name: "tools" }, etag: '"v2"' });
    expect((await readVersion("acme", "tools", signal)).etag).toBe("");
  });

  it("is refused as the read is", async () => {
    fakeServer({ [route]: problem(404, "not_found") });
    await expect(readVersion("acme", "tools", new AbortController().signal)).rejects.toMatchObject({
      code: "not_found",
    });
  });
});
