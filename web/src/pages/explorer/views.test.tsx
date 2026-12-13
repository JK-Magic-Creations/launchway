import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { type Operation, readReference } from "./reference.ts";
import { SchemaView, typeWords } from "./SchemaView.tsx";
import { partTitle, senderWords, stepUpWords } from "./words.ts";

const doc = {
  paths: {},
  components: {
    schemas: {
      Node: {
        type: "object",
        description: "A node of a tree.",
        required: ["name"],
        properties: {
          name: { type: "string", minLength: 1, maxLength: 40, pattern: "^[a-z]+$" },
          size: { type: "integer", minimum: 0, maximum: 9 },
          kind: { enum: ["leaf", "branch"] },
          at: { type: "string", format: "date-time" },
          children: { type: "array", minItems: 0, maxItems: 3, items: { $ref: "#/components/schemas/Node" } },
          free: { description: "Anything at all." },
        },
      },
    },
  },
};

describe("SchemaView", () => {
  const ref = readReference(doc);

  it("draws an object's members with what each allows, and a schema it already drew only once", () => {
    render(<SchemaView reference={ref} schema={{ $ref: "#/components/schemas/Node" }} />);
    expect(screen.getAllByText("Node").length).toBeGreaterThan(0);
    expect(screen.getByText("A node of a tree.")).toBeTruthy();
    expect(
      screen.getByText(/string; at least 1 characters; at most 40 characters; matching \^\[a-z\]\+\$/),
    ).toBeTruthy();
    expect(screen.getByText(/integer; at least 0; at most 9/)).toBeTruthy();
    expect(screen.getByText(/one of leaf, branch/)).toBeTruthy();
    expect(screen.getByText(/string, date-time/)).toBeTruthy();
    expect(screen.getByText(/array; at least 0 items; at most 3 items/)).toBeTruthy();
    expect(screen.getByText("each item")).toBeTruthy();
    expect(screen.getByText("The same Node as above.")).toBeTruthy();
    expect(screen.getByText("Anything at all.")).toBeTruthy();
    expect(screen.getAllByText("required")).toHaveLength(1);
  });

  it("says when the contract gives no schema", () => {
    render(<SchemaView reference={ref} schema={null} />);
    expect(screen.getByText("The contract gives no schema.")).toBeTruthy();
  });

  it("stops drawing what is nested too deep", () => {
    let schema: Record<string, unknown> = { type: "string" };
    for (let i = 0; i < 12; i++) {
      schema = { type: "object", properties: { inner: schema } };
    }
    render(<SchemaView reference={ref} schema={schema} />);
    expect(screen.getByText("More is nested here than the explorer draws.")).toBeTruthy();
  });

  it("says a value of any type, and no schema, in words", () => {
    expect(typeWords(ref, null)).toBe("any value");
    expect(typeWords(ref, {})).toBe("any value");
  });
});

describe("the explorer's words", () => {
  it("say how recent a passkey check must be", () => {
    expect(stepUpWords(null)).toBe("None beyond the session.");
    expect(stepUpWords(60)).toBe("A passkey check within the last 1 minute.");
    expect(stepUpWords(300)).toBe("A passkey check within the last 5 minutes.");
    expect(stepUpWords(90)).toBe("A passkey check within the last 90 seconds.");
  });

  it("say who may send an operation, and name a part with a capital", () => {
    const op = (sender: Operation["sender"]) => ({ sender }) as Operation;
    expect(senderWords(op("none"))).toMatch(/no sign-in/);
    expect(senderWords(op("operator"))).toMatch(/operator/);
    expect(senderWords(op("member"))).toMatch(/Organization/);
    expect(senderWords(op(null))).toMatch(/neither/);
    expect(partTitle("audit")).toBe("Audit");
  });
});
