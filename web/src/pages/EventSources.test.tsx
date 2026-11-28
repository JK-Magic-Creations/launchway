import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { describe, expect, it, vi } from "vitest";
import type { Me } from "../api";
import { MeContext } from "../auth";

const call = vi.fn();
vi.mock("../api", async (orig) => ({ ...(await orig<typeof import("../api")>()), call: (...a: unknown[]) => call(...a),
  api: { projects: () => Promise.resolve([{ name: "shop" }]) } }));

import { EventSourcesPage } from "./EventSources";

const hook = { id: "evs_1", project: "shop", name: "deploy", kind: "webhook", url: "https://x/api/v1/projects/shop/sources/deploy", has_secret: true, enabled: true,
  mapping: { version: "body.release.version" }, filter: 'body.action == "released"', debounce_seconds: 0, batch_seconds: 0, max_body: 65536, rate_per_minute: 60, last_received_at: 0 };
const queue = { ...hook, id: "evs_2", name: "orders", kind: "sqs", url: "", mapping: {}, filter: "", settings: { queue_url: "https://sqs/q", region: "us-east-1" },
  health: { state: "retrying", last_error: "access denied", received: 5, delivered: 3, duplicates: 1, failed: 1, updated_at: 1 } };
const kinds = [{ kind: "sqs", summary: "an AWS queue", fields: [{ name: "queue_url", help: "the queue's address", required: true }, { name: "access_key", help: "access key ID", required: true, secret: true }] }];
const me = (admin: boolean) => ({ user: "u", admin, roles: {}, groups: [] }) as unknown as Me;
const wrap = (admin: boolean) => render(<MeContext.Provider value={me(admin)}><EventSourcesPage /></MeContext.Provider>);

function serve(list: unknown[]) {
  call.mockImplementation((method: string, path: string) => {
    if (method === "GET" && path.endsWith("/event-source-kinds")) return Promise.resolve({ kinds });
    if (method === "GET") return Promise.resolve(list);
    if (method === "POST" && path.endsWith("/test")) return Promise.resolve({ status: "ready", reason: "this body would be accepted", inputs: { version: "v9" } });
    return Promise.resolve({ source: hook, secret: "lwes_abc" });
  });
}

describe("event sources", () => {
  it("lists each source with its kind and health, and makes a webhook whose secret is shown once", async () => {
    serve([hook, queue]);
    wrap(true);
    expect(await screen.findByText("deploy")).toBeInTheDocument();
    expect(screen.getByText("retrying")).toBeInTheDocument();
    expect(screen.getByText("access denied")).toBeInTheDocument();
    expect(screen.getByText("5 / 3 / 1")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "New source" }));
    await userEvent.type(await screen.findByLabelText("Name"), "second");
    await userEvent.type(screen.getByLabelText(/Inputs, one per line/), "version=body.v");
    await userEvent.click(screen.getByRole("button", { name: "Make the source" }));
    expect(await screen.findByText("lwes_abc")).toBeInTheDocument();
    expect(call).toHaveBeenCalledWith("POST", "/api/v1/projects/shop/event-sources", expect.objectContaining({ name: "second", mapping: { version: "body.v" } }));
    await userEvent.click(screen.getByRole("button", { name: "I have saved it" }));
    expect(screen.queryByText("lwes_abc")).toBeNull();
    fireEvent.change(screen.getByLabelText("A JSON body to try on deploy"), { target: { value: '{"release":{"version":"v9"}}' } });
    await userEvent.click(screen.getByRole("button", { name: "Try the body on deploy" }));
    expect(await screen.findByText(/this body would be accepted/)).toBeInTheDocument();
    expect(screen.getByText("version = v9")).toBeInTheDocument();
  });

  it("makes a queue source from the adapter's own fields, with its credential as a secret", async () => {
    serve([]);
    wrap(true);
    await userEvent.click(await screen.findByRole("button", { name: "New source" }));
    await userEvent.type(await screen.findByLabelText("Name"), "orders");
    await userEvent.selectOptions(screen.getByLabelText("Kind"), "sqs");
    await userEvent.type(screen.getByLabelText(/queue_url/), "https://sqs/q");
    const key = screen.getByLabelText(/access_key/) as HTMLInputElement;
    expect(key.type).toBe("password");
    await userEvent.type(key, "AKIA");
    await userEvent.click(screen.getByRole("button", { name: "Make the source" }));
    await waitFor(() => expect(call).toHaveBeenCalledWith("POST", "/api/v1/projects/shop/event-sources",
      expect.objectContaining({ kind: "sqs", settings: { queue_url: "https://sqs/q" }, secrets: { access_key: "AKIA" } })));
  });

  it("offers the broker kinds to administrators only, as the server enforces", async () => {
    serve([]);
    wrap(false);
    await userEvent.click(await screen.findByRole("button", { name: "New source" }));
    const opt = (await screen.findByRole("option", { name: /sqs: an AWS queue/ })) as HTMLOptionElement;
    expect(opt.disabled).toBe(true);
    expect(screen.getByText(/Only an administrator may feed a source/)).toBeInTheDocument();
  });

  it("says when the body to try is not JSON, and when a project has no sources", async () => {
    serve([]);
    wrap(true);
    expect(await screen.findByText(/has no event sources/)).toBeInTheDocument();
    serve([hook]);
    const again = wrap(true);
    await waitFor(() => expect(again.getAllByText("deploy").length).toBeGreaterThan(0));
    await userEvent.type(again.getAllByLabelText("A JSON body to try on deploy")[0], "not json");
    await userEvent.click(again.getAllByRole("button", { name: "Try the body on deploy" })[0]);
    expect(await screen.findByText(/must be JSON/)).toBeInTheDocument();
  });
});
