import { fireEvent, render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";
import { ApiError } from "../api/http.ts";
import { UploadFile } from "./UploadFile.tsx";

it("the limit is said before a file is chosen, a larger file is not sent and one that fits is committed", async () => {
  const upload = vi.fn(async () => undefined);
  const done = vi.fn();
  render(<UploadFile upload={upload} branch="main" folder="docs" most={1024} done={done} />);
  expect(screen.getByText(/At most 1\.0 KiB/)).toBeTruthy();
  const choose = (file: File) =>
    fireEvent.change(screen.getByLabelText("Upload a file to this folder"), { target: { files: [file] } });
  const commit = () => fireEvent.click(screen.getByRole("button", { name: "Commit to main" }));
  choose(new File(["x".repeat(2000)], "big.bin"));
  commit();
  expect(screen.getByRole("alert").textContent).toContain("more than the server takes");
  expect(upload).not.toHaveBeenCalled();
  choose(new File(["hi"], "a.txt"));
  commit();
  expect(await screen.findByRole("status")).toBeTruthy();
  expect(upload).toHaveBeenCalledWith("main", "docs/a.txt", expect.anything(), false);
  expect(done).toHaveBeenCalled();
});

it("a file of the same name is replaced only when asked, at the top of the repository, and a refusal is shown", async () => {
  const refusal = new ApiError({
    kind: "conflict",
    status: 409,
    code: "conflict",
    detail: "a.txt is there already.",
    requestId: null,
    violations: [],
    retryAfter: null,
  });
  const upload = vi.fn().mockRejectedValueOnce(refusal).mockResolvedValue(undefined);
  render(<UploadFile upload={upload} branch="main" folder="" most={1024} done={() => undefined} />);
  const choose = (files: File[]) =>
    fireEvent.change(screen.getByLabelText("Upload a file to this folder"), { target: { files } });
  const commit = () => fireEvent.click(screen.getByRole("button", { name: "Commit to main" }));
  choose([]);
  fireEvent.submit(screen.getByRole("form", { name: "Upload a file" }));
  expect(upload).not.toHaveBeenCalled();
  choose([new File(["hi"], "a.txt")]);
  commit();
  expect((await screen.findByRole("alert")).textContent).toContain("a.txt is there already.");
  fireEvent.click(screen.getByLabelText("Replace a file of the same name"));
  commit();
  expect(await screen.findByRole("status")).toBeTruthy();
  expect(upload).toHaveBeenLastCalledWith("main", "a.txt", expect.anything(), true);
});
