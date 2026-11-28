import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen } from "@testing-library/react";
import { InputsForm } from "./InputsForm";
import type { FormState, RunInput } from "../triggers";

const inputs: RunInput[] = [
  { name: "service", type: "choice", options: ["api", "web"] },
  { name: "version", type: "choice", label: "Version", options_from: { source: "depot.tags" } },
  { name: "ticket", type: "string", when: 'inputs.service == "api"' },
  { name: "day", type: "date" },
];

const form = (service: string): FormState => ({
  fields: [
    { name: "service", visible: true, required: false, value: service, given: true },
    { name: "version", visible: true, required: false, value: "", given: false,
      options: { status: "ready", total: 2, options: [{ value: "v1.10.0", description: "newest" }, { value: "v1.2.0" }] } },
    { name: "ticket", visible: service === "api", required: false, value: "", given: false },
    { name: "day", visible: true, required: false, value: "", given: false },
  ],
  missing: [], valid: true,
  plan: [{ id: "build", will: "run" }, { id: "ship", will: "skip", why: "service is web" }],
});

function show(service: string, onChange = vi.fn()) {
  render(<InputsForm inputs={inputs} values={{ service, version: "", ticket: "", day: "" }} onChange={onChange}
    touched={{}} onTouch={() => undefined} form={form(service)} />);
  return onChange;
}

describe("InputsForm with a server-worked form", () => {
  it("shows a looked-up choice as a list to pick from, and picking sets the value", () => {
    const onChange = show("api");
    fireEvent.click(screen.getByRole("button", { name: /v1\.10\.0/ }));
    expect(onChange).toHaveBeenCalledWith("version", "v1.10.0");
    expect(screen.getByText("Version")).toBeInTheDocument();
  });

  it("hides a field the condition hides, and says what will run", () => {
    show("web");
    expect(screen.queryByText("ticket")).toBeNull();
    expect(screen.getByLabelText("What will run")).toHaveTextContent("ship: is skipped (service is web)");
  });

  it("shows a date as a date field", () => {
    show("api");
    expect(document.querySelector('input[type="date"]')).not.toBeNull();
  });
});
