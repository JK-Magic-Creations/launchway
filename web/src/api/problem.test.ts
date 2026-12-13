import { describe, expect, it } from "vitest";
import { readProblem } from "./problem.ts";

const problem = {
  type: "urn:launchway:problem:unavailable",
  title: "The service is not available",
  status: 503,
  code: "unavailable",
  request_id: "r-1",
};

describe("readProblem", () => {
  it("reads a problem document with its detail and violations", () => {
    expect(
      readProblem({ ...problem, detail: "down", violations: [{ pointer: "/a", message: "bad" }, { pointer: 1 }, "x"] }),
    ).toEqual({ ...problem, detail: "down", violations: [{ pointer: "/a", message: "bad" }] });
  });

  it("reads a problem document without the optional members", () => {
    expect(readProblem(problem)).toEqual({ ...problem, violations: [] });
  });

  it.each([null, "text", [problem], { ...problem, status: "503" }, { ...problem, request_id: undefined }])(
    "refuses %j, which is not a problem document",
    (body) => {
      expect(readProblem(body)).toBeNull();
    },
  );
});
