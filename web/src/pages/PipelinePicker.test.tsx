import { render, screen } from "@testing-library/react";
import { describe, expect, it } from "vitest";
import { PipelineChoices } from "./PipelinePicker";
import type { PipelineInfo } from "../pipelineFiles";

const file = (key: string, problem?: string): PipelineInfo => ({ key, path: key ? `.launchway/pipelines/${key}.yaml` : ".launchway/pipeline.yaml", name: key || "app", triggers: [], problem });
const href = (key: string) => `/projects/app/pipeline${key ? `?file=${key}` : ""}`;

describe("the picker of a repository's pipeline files", () => {
  it("draws nothing for one file", () => {
    const { container } = render(<PipelineChoices name="app" list={[file("")]} current="" hrefFor={href} />);
    expect(container.textContent).toBe("");
  });
  it("links to each file, marks the one shown and the ones with a problem", () => {
    render(<PipelineChoices name="app" list={[file(""), file("release"), file("broken", "bad step")]} current="release" hrefFor={href} />);
    expect(screen.getByRole("link", { name: "default" }).getAttribute("href")).toBe("/projects/app/pipeline");
    expect(screen.getByRole("link", { name: "release" }).getAttribute("aria-current")).toBe("page");
    expect(screen.getByRole("link", { name: "default" }).getAttribute("aria-current")).toBeNull();
    expect(screen.getByRole("link", { name: /broken \(has a problem\)/ }).getAttribute("href")).toBe("/projects/app/pipeline?file=broken");
  });
});
