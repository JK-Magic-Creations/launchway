import { describe, expect, it } from "vitest";
import { matches, readReference, refName } from "./reference.ts";
import { served } from "./testing.contract.ts";

function count(doc: Record<string, unknown>): number {
  const paths = doc.paths as Record<string, Record<string, unknown>>;
  return Object.values(paths).reduce(
    (n, item) => n + ["get", "put", "post", "delete", "patch"].filter((m) => m in item).length,
    0,
  );
}

describe("readReference, on the contract the server serves", () => {
  const doc = served();
  const ref = readReference(doc);

  it("reads every operation, each once, in a part the contract describes", () => {
    expect(ref.operations).toHaveLength(count(doc));
    expect(new Set(ref.operations.map((o) => o.id)).size).toBe(ref.operations.length);
    const parts = ref.parts.map((p) => p.name);
    expect(parts).toEqual(((doc.tags as { name: string }[]) ?? []).map((t) => t.name));
    for (const p of ref.parts) {
      expect(p.description).not.toBeNull();
    }
    expect(ref.parts.flatMap((p) => p.operations)).toHaveLength(ref.operations.length);
    expect(ref.title).toBe((doc.info as { title: string }).title);
  });

  it("knows whose session sends each operation", () => {
    // Only the operations of a Station (its items and the objects it writes), of a Role replica and of a mirror or a held plan need a credential that is neither: each signs its own requests
    // with its own key, which a page cannot.
    expect(
      ref.operations
        .filter((o) => o.sender === null)
        .map((o) => o.id)
        .sort(),
    ).toEqual([
      "appendStationObject",
      "claimStationItems",
      "commitStationObject",
      "dropStationItems",
      "finishStationItem",
      "getRoleSelf",
      "gitFinishMirrorPush",
      "gitGetMirrorPush",
      "pingFinishStationEcho",
      "pingGetStationEcho",
      "pipelinesDivideStep",
      "pipelinesFinishPlan",
      "pipelinesFinishStep",
      "pipelinesHeldPlan",
      "pipelinesHeldStep",
      "pipelinesReadInput",
      "releaseStationItem",
      "renewStationItem",
      "rotateRoleKey",
      "rotateStationKey",
      "startStationObject",
      "uploadStationObjectPart",
    ]);
    const by = (id: string) => ref.operations.find((o) => o.id === id);
    expect(by("getHealth")?.sender).toBe("none");
    expect(by("listOrganizations")?.sender).toBe("operator");
    expect(by("listMembers")?.sender).toBe("member");
    expect(by("getMemberMe")?.sender).toBe("member");
  });

  it("reads the permission from the catalog, the passkey check, and what cannot be sent from a page", () => {
    const create = ref.operations.find((o) => o.id === "createOrganization");
    expect(create?.permission).toMatchObject({ name: "organization.manage", held: "installation" });
    expect(create?.permission?.description).toContain("create");
    expect(create?.stepUp).toBe(300);
    const members = ref.operations.find((o) => o.id === "listMembers");
    expect(members?.permission?.roles).toContain("viewer");
    expect(ref.operations.find((o) => o.id === "startOperatorSignIn")?.ceremony).toBe(true);
    expect(ref.operations.find((o) => o.id === "signOutOperator")?.ceremony).toBe(true);
    expect(ref.operations.find((o) => o.id === "watch")?.stream).toBe(true);
    expect(ref.operations.find((o) => o.id === "getHealth")?.stepUp).toBeNull();
  });

  it("follows shared parameters and answers to their components, with their examples", () => {
    const members = ref.operations.find((o) => o.id === "listMembers");
    const org = members?.params.find((p) => p.name === "organization");
    expect(org).toMatchObject({ in: "path", required: true, example: "acme" });
    const list = ref.operations.find((o) => o.id === "listOrganizations");
    const ok = list?.answers.find((a) => a.status === "200");
    expect(ok?.media[0]?.examples.map((e) => e.name)).toEqual(["default", "empty"]);
    expect(ok?.media[0]?.examples[1]?.summary).toBe("An installation with no Organization yet");
    const refused = list?.answers.find((a) => a.status === "403");
    expect(refused?.media[0]?.type).toBe("application/problem+json");
    const create = ref.operations.find((o) => o.id === "createOrganization");
    expect(create?.body?.required).toBe(true);
    expect(create?.body?.media.examples).toHaveLength(1);
    expect(create?.params.find((p) => p.name === "X-Launchway-CSRF")?.in).toBe("header");
  });

  it("resolves a schema reference to its component, and names it", () => {
    const create = ref.operations.find((o) => o.id === "createOrganization");
    const schema = create?.body?.media.schema ?? {};
    expect(refName(schema)).toBe("NewOrganization");
    expect(ref.resolve(schema)?.type).toBe("object");
    expect(ref.resolve({ $ref: "#/components/schemas/Nothing" })).toBeNull();
    expect(ref.resolve({ $ref: "elsewhere.yaml#/Thing" })).toBeNull();
    expect(refName({ type: "string" })).toBeNull();
  });
});

describe("readReference, on what it does not recognize", () => {
  it("leaves out what is not an operation, and reads a document that is not one as empty", () => {
    const ref = readReference({
      info: { title: "  " },
      tags: [{ name: "unused", description: "A part with no operation" }, "not a tag"],
      paths: {
        "/a": { get: { operationId: "a", responses: { "200": { $ref: "#/components/responses/Missing" } } } },
        "/b": { get: { summary: "no id" }, post: "not an operation" },
        "/c": {
          put: {
            operationId: "c",
            tags: ["later"],
            parameters: [{ name: "x", in: "body" }, { in: "query" }, "nothing"],
            requestBody: { content: { "text/plain": {} } },
            "x-launchway-auth": "required",
          },
        },
      },
    });
    expect(ref.title).toBeNull();
    expect(ref.version).toBeNull();
    expect(ref.operations.map((o) => o.id)).toEqual(["a", "c"]);
    const [a, c] = ref.operations;
    expect(a).toMatchObject({ part: "other", summary: "a", sender: null, permission: null, body: null });
    expect(a?.answers[0]).toMatchObject({ status: "200", description: null, media: [] });
    expect(c?.params).toEqual([]);
    expect(c?.body).toBeNull();
    expect(ref.parts.map((p) => [p.name, p.description])).toEqual([
      ["other", null],
      ["later", null],
    ]);
    expect(readReference("not a document").operations).toEqual([]);
  });

  it("reads named examples that hold a value and drops the rest", () => {
    const ref = readReference({
      paths: {
        "/a": {
          post: {
            operationId: "a",
            requestBody: {
              content: { "application/json": { examples: { one: { value: 1 }, none: { summary: "no value" } } } },
            },
          },
        },
      },
    });
    expect(ref.operations[0]?.body?.media.examples).toEqual([{ name: "one", summary: null, value: 1 }]);
  });
});

describe("matches", () => {
  const ref = readReference(served());
  const create = ref.operations.find((o) => o.id === "createOrganization");

  it("finds an operation by any of its words, in any case and order", () => {
    if (create === undefined) {
      throw new Error("the contract has no createOrganization");
    }
    expect(matches(create, "")).toBe(true);
    expect(matches(create, "ORGANIZATION post")).toBe(true);
    expect(matches(create, "organization.manage")).toBe(true);
    expect(matches(create, "/v1/operator")).toBe(true);
    expect(matches(create, "organizations create")).toBe(true);
    expect(matches(create, "delete")).toBe(false);
  });
});
