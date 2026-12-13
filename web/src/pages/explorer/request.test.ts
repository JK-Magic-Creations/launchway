import { describe, expect, it } from "vitest";
import { type Operation, readReference } from "./reference.ts";
import { build, curl, fieldsOf, placeViolations, prefill, whyNot } from "./request.ts";
import { served } from "./testing.contract.ts";

const ref = readReference(served());

function op(id: string): Operation {
  const found = ref.operations.find((o) => o.id === id);
  if (found === undefined) {
    throw new Error(`the contract has no ${id}`);
  }
  return found;
}

describe("fieldsOf", () => {
  it("makes a field of each parameter a person fills in, and leaves the page's own header and the cookies out", () => {
    const keys = fieldsOf(op("createOrganization"), ref).map((f) => f.key);
    expect(keys).toEqual(["body:name", "body:key", "body:slug"]);
    expect(fieldsOf(op("listOrganizations"), ref).map((f) => [f.key, f.kind, f.required])).toEqual([
      ["query:after", "text", false],
      ["query:state", "choice", false],
      ["query:limit", "text", false],
    ]);
    expect(fieldsOf(op("startOperatorSetup"), ref).some((f) => f.place === "cookie")).toBe(false);
  });

  it("offers the values a closed list allows, and takes JSON for a member that is an object", () => {
    const reason = fieldsOf(op("suspendOrganization"), ref).find((f) => f.key === "body:reason");
    expect(reason).toMatchObject({ kind: "choice", required: true });
    expect(reason?.choices).toContain("billing");
    const credential = fieldsOf(op("finishOperatorSignIn"), ref).find((f) => f.key === "body:credential");
    expect(credential?.kind).toBe("json");
  });

  it("takes a body that is not an object with members as one JSON field", () => {
    const odd = readReference({
      paths: {
        "/x": {
          post: {
            operationId: "x",
            requestBody: { required: true, content: { "application/json": { schema: { type: "array" } } } },
          },
        },
      },
    });
    const [o] = odd.operations;
    if (o === undefined) {
      throw new Error("no operation");
    }
    expect(fieldsOf(o, odd).map((f) => [f.key, f.kind, f.required])).toEqual([["body:", "json", true]]);
  });
});

describe("prefill", () => {
  it("fills the fields from the chosen example, and the parameters from theirs", () => {
    const o = op("createOrganization");
    const values = prefill(o, fieldsOf(o, ref), o.body?.media.examples[0] ?? null, null);
    expect(values["body:name"]).toBeTruthy();
    expect(values["body:slug"]).toBeTruthy();
    const echo = op("echo");
    expect(prefill(echo, fieldsOf(echo, ref), null, null)).toEqual({ "path:organization": "acme" });
  });

  it("puts the slug of the Organization this browser is signed in to before the contract's example", () => {
    const m = op("listMembers");
    expect(prefill(m, fieldsOf(m, ref), null, "globex")["path:organization"]).toBe("globex");
  });

  it("writes a member that is an object as JSON, and a number or a truth as text", () => {
    const fin = op("finishOperatorSignIn");
    const values = prefill(fin, fieldsOf(fin, ref), fin.body?.media.examples[0] ?? null, null);
    expect(JSON.parse(values["body:credential"] ?? "")).toHaveProperty("type", "public-key");
    const odd = readReference({
      paths: {
        "/x": {
          post: {
            operationId: "x",
            requestBody: {
              content: {
                "application/json": {
                  schema: {
                    type: "object",
                    properties: { n: { type: "integer" }, b: { type: "boolean" }, gone: { type: "string" } },
                  },
                  example: { n: 3, b: false },
                },
              },
            },
          },
        },
      },
    });
    const [o] = odd.operations;
    if (o === undefined) {
      throw new Error("no operation");
    }
    expect(prefill(o, fieldsOf(o, odd), o.body?.media.examples[0] ?? null, null)).toEqual({
      "body:n": "3",
      "body:b": "false",
    });
  });
});

describe("build", () => {
  it("sends the parameters in their places, leaves out what is empty, and adds the page's header to a change", () => {
    const o = op("echo");
    const built = build(o, fieldsOf(o, ref), { "path:organization": "acme", "body:message": "hi" });
    expect(built.errors).toEqual({});
    expect(built.input).toEqual({
      path: { organization: "acme" },
      query: {},
      headers: { "X-Launchway-CSRF": "1" },
      body: { message: "hi" },
    });
    const read = op("listOrganizations");
    expect(build(read, fieldsOf(read, ref), { "query:limit": "5", "query:after": "" }).input).toEqual({
      path: {},
      query: { limit: "5" },
      headers: {},
    });
  });

  it("sends a number and a truth as the schema's type, and text the server will judge as it is", () => {
    const odd = readReference({
      paths: {
        "/x": {
          post: {
            operationId: "x",
            requestBody: {
              content: {
                "application/json": {
                  schema: {
                    type: "object",
                    properties: { n: { type: "integer" }, b: { type: "boolean" }, o: { type: "object" } },
                  },
                },
              },
            },
          },
        },
      },
    });
    const [o] = odd.operations;
    if (o === undefined) {
      throw new Error("no operation");
    }
    const fields = fieldsOf(o, odd);
    expect(build(o, fields, { "body:n": "12", "body:b": "true", "body:o": '{"a":1}' }).input.body).toEqual({
      n: 12,
      b: true,
      o: { a: 1 },
    });
    expect(build(o, fields, { "body:n": "twelve" }).input.body).toEqual({ n: "twelve" });
    expect(build(o, fields, { "body:o": "{not json" }).errors).toEqual({ "body:o": "This is not JSON." });
  });

  it("refuses an empty part of the address before anything is sent", () => {
    const o = op("echo");
    expect(build(o, fieldsOf(o, ref), { "body:message": "hi" }).errors).toEqual({
      "path:organization": "Fill this in: it is part of the address.",
    });
  });

  it("sends a whole body written as JSON", () => {
    const odd = readReference({
      paths: {
        "/x": {
          put: { operationId: "x", requestBody: { content: { "application/json": { schema: { type: "array" } } } } },
        },
      },
    });
    const [o] = odd.operations;
    if (o === undefined) {
      throw new Error("no operation");
    }
    expect(build(o, fieldsOf(o, odd), { "body:": "[1,2]" }).input.body).toEqual([1, 2]);
    expect(build(o, fieldsOf(o, odd), {}).input.body).toBeUndefined();
    expect(build(o, fieldsOf(o, odd), { "body:": "[" }).errors).toEqual({ "body:": "This is not JSON." });
  });
});

describe("placeViolations", () => {
  it("puts each violation on the field it names, and keeps the others", () => {
    const o = op("echo");
    const placed = placeViolations(fieldsOf(o, ref), [
      { pointer: "/message", message: "is too long" },
      { pointer: "organization", message: "does not match" },
      { pointer: "/unknown", message: "is not a member" },
      { pointer: "", message: "is required" },
    ]);
    expect(placed.byField).toEqual({ "body:message": "is too long", "path:organization": "does not match" });
    expect(placed.rest).toEqual([
      { pointer: "/unknown", message: "is not a member" },
      { pointer: "", message: "is required" },
    ]);
  });

  it("puts a violation inside a member on that member, and the first of two on it", () => {
    const o = op("finishOperatorSignIn");
    const placed = placeViolations(fieldsOf(o, ref), [
      { pointer: "/credential/id", message: "is missing" },
      { pointer: "/credential/type", message: "is wrong" },
    ]);
    expect(placed.byField).toEqual({ "body:credential": "/credential/id is missing; /credential/type is wrong" });
  });
});

describe("curl", () => {
  it("writes the request as a command with no credential in it", () => {
    const o = op("echo");
    const built = build(o, fieldsOf(o, ref), { "path:organization": "acme", "body:message": "it's" });
    expect(curl(o, "https://launchway.example", built.input)).toBe(
      [
        "curl -X POST 'https://launchway.example/v1/organizations/acme/echo' \\",
        "  -H 'Accept: application/json, application/problem+json' \\",
        "  -H 'X-Launchway-CSRF: 1' \\",
        "  -H 'Content-Type: application/json' \\",
        `  --data '{"message":"it'\\''s"}'`,
      ].join("\n"),
    );
    const read = op("listOrganizations");
    expect(curl(read, "https://l.example", build(read, fieldsOf(read, ref), { "query:limit": "5" }).input)).toBe(
      [
        "curl -X GET 'https://l.example/v1/operator/organizations?limit=5' \\",
        "  -H 'Accept: application/json, application/problem+json'",
      ].join("\n"),
    );
  });
});

describe("whyNot", () => {
  it("sends what a page can send, and says why not for the rest", () => {
    expect(whyNot(op("getHealth"))).toBeNull();
    expect(whyNot(op("createOrganization"))).toBeNull();
    expect(whyNot(op("watch"))).toMatch(/stream/);
    expect(whyNot(op("startOperatorSignIn"))).toMatch(/passkey ceremony/);
    expect(whyNot(op("signOutOperator"))).toMatch(/session/);
  });

  it("does not send an operation this build of the page has no client for, or one that needs another credential", () => {
    const odd = readReference({
      paths: {
        "/x": { get: { operationId: "notInThisBuild", "x-launchway-auth": "none" } },
        "/v1/health": {
          get: { operationId: "getHealth", "x-launchway-auth": "required", "x-launchway-scope": "global" },
        },
      },
    });
    expect(whyNot(odd.operations.find((o) => o.id === "notInThisBuild") as Operation)).toMatch(/built without/);
    expect(whyNot(odd.operations.find((o) => o.id === "getHealth") as Operation)).toMatch(/credential/);
  });
});
