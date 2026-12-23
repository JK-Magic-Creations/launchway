import { cleanup, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { afterEach, describe, expect, it } from "vitest";
import { problem } from "../api/testing.server.ts";
import { memberMe } from "../pages/testing.member.ts";
import { Owners } from "./PullOwners.tsx";
import { dismissedWords, notCountedWords, personWords, ruleSentences, standingSentence } from "./reviewWords.ts";
import { base, branch, changes, files, ok, one, open, press, pull, sha, type } from "./testing.pulls.tsx";

afterEach(() => {
  cleanup();
  window.history.replaceState(null, "", "/");
});

const at = "/repositories/payments?tab=pulls&pull=4";
const page = (address = at) => address;
const threadsAt = `GET ${base}/pulls/4/threads?limit=20`;
const reviewsAt = `GET ${base}/pulls/4/reviews?limit=50`;
const standingAt = `GET ${base}/pulls/4/review-standing`;
const when = "2026-03-02T10:00:00Z";
const comment = (extra: object = {}) => ({
  id: "c1",
  seq: 1,
  body: "Name this better.",
  writer: memberMe.member,
  writer_kind: "person",
  created_at: when,
  ...extra,
});
const thread = (extra: object = {}) => ({
  id: "t1",
  seq: 1,
  revision: 1,
  commit: sha("b"),
  resolved: false,
  created_at: when,
  comments: [comment()],
  ...extra,
});
const onLine = (extra: object = {}) =>
  thread({
    path: "src/a.go",
    side: "new",
    line: 2,
    lines: "return nil",
    now: { commit: sha("b"), state: "current", line: 2 },
    ...extra,
  });
const review = (extra: object = {}) => ({
  id: "r1",
  seq: 1,
  revision: 1,
  head: sha("b"),
  for_head: true,
  verdict: "approve",
  body: "",
  reviewer: "other",
  reviewer_kind: "person",
  created_at: when,
  ...extra,
});
const standing = (extra: object = {}) => ({
  head: sha("b"),
  approvals: 0,
  changes_requested: 0,
  rule: { required: 2, fresh_only: true, not_by_author: true, not_by_pusher: true },
  standing: [],
  asked: [],
  ...extra,
});
const talk = (threads: unknown[] = [], reviews: unknown[] = []) => ({
  [threadsAt]: ok({ items: threads }),
  [reviewsAt]: ok({ items: reviews }),
  [standingAt]: ok(standing()),
});
const patch = {
  [`GET ${base}/pulls/4/diff?path=src%2Fa.go`]: ok({
    path: "src/a.go",
    binary: false,
    truncated: false,
    text: "@@ -1,2 +1,3 @@\n package a\n-var x\n+var y\n+return nil\n",
  }),
};
const body = (sent: { route: string; body: unknown }[], route: string) => sent.find((s) => s.route === route)?.body;

describe("the conversation", () => {
  it("shows threads and reviews oldest first and takes a comment on the whole", async () => {
    const sent = await open(page(), {
      ...talk(
        [thread()],
        [
          review({ body: "Looks right." }),
          review({ id: "r2", verdict: "comment" }),
          review({ id: "r3", dismissed: { by: memberMe.member, at: when, reason: "old" }, for_head: false }),
        ],
      ),
      [`POST ${base}/pulls/4/threads`]: ok(thread(), 201),
    });
    expect(await screen.findByText("Name this better.")).toBeTruthy();
    expect(screen.getByText("Looks right.")).toBeTruthy();
    expect(screen.getByText("Dismissed by you: old")).toBeTruthy();
    expect(screen.getAllByRole("article", { name: "Review" })).toHaveLength(2);
    type("Add to the conversation", "Thanks");
    await press("Add comment");
    expect(await screen.findByText("Your comment is in.")).toBeTruthy();
    expect(body(sent, `POST ${base}/pulls/4/threads`)).toEqual({ head: sha("b"), body: "Thanks" });
  });

  it("replies, resolves, edits and deletes, and keeps a resolved thread folded", async () => {
    const sent = await open(page(), {
      ...talk([
        thread(),
        thread({ id: "t2", resolved: true, comments: [comment({ id: "c2", body: "Done already" })] }),
      ]),
      [`POST ${base}/pulls/4/threads/t1/comments`]: ok(comment(), 201),
      [`PUT ${base}/pulls/4/threads/t1/resolved`]: ok(thread()),
      [`PATCH ${base}/pulls/4/threads/t1/comments/c1`]: ok(comment()),
      [`DELETE ${base}/pulls/4/threads/t1/comments/c1`]: ok(comment()),
    });
    await screen.findByText("Name this better.");
    expect(screen.queryByText("Done already")).toBeNull();
    await press("Show");
    expect(await screen.findByText("Done already")).toBeTruthy();
    fireEvent.change(screen.getAllByLabelText("Reply")[0] as HTMLElement, { target: { value: "Will do" } });
    fireEvent.click(screen.getAllByRole("button", { name: "Send reply" })[0] as HTMLElement);
    expect(await screen.findByText("Replied.")).toBeTruthy();
    fireEvent.click((await screen.findAllByRole("button", { name: "Resolve" }))[0] as HTMLElement);
    expect(await screen.findByText("Resolved.")).toBeTruthy();
    expect(body(sent, `PUT ${base}/pulls/4/threads/t1/resolved`)).toEqual({ resolved: true });
    fireEvent.click((await screen.findAllByRole("button", { name: "Edit" }))[0] as HTMLElement);
    type("Change your comment", "Name it retry.");
    await press("Save comment");
    expect(await screen.findByText("Saved.")).toBeTruthy();
    fireEvent.click((await screen.findAllByRole("button", { name: "Delete" }))[0] as HTMLElement);
    await press("Delete for good");
    expect(await screen.findByText("Deleted.")).toBeTruthy();
  });

  it("says what was deleted, what is outdated and why a change was refused", async () => {
    await open(page(), {
      ...talk([onLine({ now: { commit: sha("b"), state: "outdated" }, comments: [comment({ deleted_at: when })] })]),
      [`PUT ${base}/pulls/4/threads/t1/resolved`]: problem(403, "forbidden"),
    });
    expect(await screen.findByText("This comment was deleted.")).toBeTruthy();
    expect(screen.getByText("Outdated: the lines changed")).toBeTruthy();
    await press("Resolve");
    expect(await screen.findByRole("alert")).toBeTruthy();
  });

  it("reads further pages, and says when there is more than it reads", async () => {
    const sent = await open(page(), {
      ...talk(),
      [threadsAt]: ok({ items: [thread()], next_cursor: "n" }),
      [`${threadsAt}&cursor=n`]: ok({ items: [], next_cursor: "n" }),
    });
    expect(await screen.findByText(/There is more than is shown here/)).toBeTruthy();
    expect(sent.filter((s) => s.route === `${threadsAt}&cursor=n`)).toHaveLength(4);
  });

  it("says when it cannot be read", async () => {
    await open(page(), { ...talk(), [threadsAt]: problem(403, "forbidden") });
    expect(await screen.findByText("Your role does not let you read this")).toBeTruthy();
  });
});

describe("reviews", () => {
  it("says what the reviews come to and what the rule asks, in words", async () => {
    await open(page(), {
      ...talk(),
      [standingAt]: ok(
        standing({
          approvals: 1,
          changes_requested: 1,
          standing: [
            {
              review: "a",
              reviewer: memberMe.member,
              reviewer_kind: "person",
              verdict: "approve",
              head: sha("a"),
              for_head: false,
              counts: false,
              not_counted: "stale",
              created_at: when,
            },
            {
              review: "b",
              reviewer: "x",
              reviewer_kind: "person",
              verdict: "request_changes",
              head: sha("b"),
              for_head: true,
              counts: true,
              created_at: when,
            },
          ],
          asked: [{ reviewer: memberMe.member, asked_by: "x", asked_at: when }],
        }),
      ),
    });
    expect(await screen.findByText("1 approval counts, and 1 reviewer asks for changes.")).toBeTruthy();
    expect(screen.getByText(/You: approved \(it is of an older commit\)/)).toBeTruthy();
    expect(screen.getByText("Your review is asked for.")).toBeTruthy();
    expect(screen.getByText("The author's own approval does not count.")).toBeTruthy();
  });

  it("sends an approval of the commit on the screen, and asks words of a request for changes", async () => {
    const sent = await open(page(), { ...talk(), [`POST ${base}/pulls/4/reviews`]: ok(review(), 201) });
    await press("Ask for changes");
    expect((screen.getByRole("button", { name: "Send review" }) as HTMLButtonElement).disabled).toBe(true);
    await press("Approve");
    expect(screen.getByRole("note").textContent).toContain("your approval may not count");
    await press("Send review");
    expect(await screen.findByText("Your approval is in.")).toBeTruthy();
    expect(body(sent, `POST ${base}/pulls/4/reviews`)).toEqual({ head: sha("b"), verdict: "approve", body: "" });
  });

  it("keeps the words when the code moved under the reader", async () => {
    await open(page(), { ...talk(), [`POST ${base}/pulls/4/reviews`]: problem(422, "unprocessable") });
    await screen.findByLabelText("What you say");
    type("What you say", "No.");
    await press("Send review");
    expect(await screen.findByRole("alert")).toBeTruthy();
    expect((screen.getByLabelText("What you say") as HTMLTextAreaElement).value).toBe("No.");
  });

  it("takes only comments on a closed one, and nothing from a Viewer", async () => {
    await open(page(), { ...talk(), [one]: ok(pull({ state: "closed" }), 200, '"v1"') });
    expect(await screen.findByText("It is no longer decided on; a comment is still welcome.")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Approve" })).toBeNull();
    cleanup();
    await open(page(), talk([thread()]), "viewer");
    await screen.findByText("Name this better.");
    expect(screen.queryByRole("button", { name: "Send review" })).toBeNull();
    expect(screen.queryByRole("button", { name: "Send reply" })).toBeNull();
    expect(screen.queryByLabelText("Add to the conversation")).toBeNull();
  });
});

describe("files", () => {
  const filesAt = `${at}&show=files`;
  const viewedChanges = (viewed: string) => ({
    [files]: ok(changes({ files: [{ ...changes().files[0], viewed, change: "x1" }] })),
  });

  it("shows a thread beside its line and takes a comment with a suggestion on a line", async () => {
    const sent = await open(page(filesAt), {
      ...talk([onLine()]),
      ...patch,
      ...viewedChanges("no"),
      [`POST ${base}/pulls/4/threads`]: ok(onLine(), 201),
    });
    expect(await screen.findByText("Name this better.")).toBeTruthy();
    await press("Comment on line 2 of the new file");
    await press("Suggest a change");
    await press("Add comment");
    expect(await screen.findByText("Your comment is in.")).toBeTruthy();
    expect(body(sent, `POST ${base}/pulls/4/threads`)).toEqual({
      head: sha("b"),
      body: "```suggestion\nvar y\n```\n",
      path: "src/a.go",
      side: "new",
      line: 2,
    });
  });

  it("draws side by side, speaks of a removed line and leaves a box", async () => {
    await open(page(filesAt), { ...talk(), ...patch, ...viewedChanges("no") });
    await press("Side by side");
    await press("Comment on line 2 of the old file");
    expect(screen.getByLabelText("Comment on line 2 of src/a.go")).toBeTruthy();
    expect(screen.queryByRole("button", { name: "Suggest a change" })).toBeNull();
    await press("Cancel");
    expect(screen.queryByLabelText("Comment on line 2 of src/a.go")).toBeNull();
  });

  it("applies a suggestion as a commit on the head that was read", async () => {
    const sent = await open(page(filesAt), {
      ...talk([onLine({ comments: [comment({ body: "```suggestion\nx\n```" })] })]),
      ...patch,
      ...viewedChanges("no"),
      [`PUT ${base}/pulls/4/suggestions`]: ok({
        branch: "retry",
        commit: sha("d"),
        base_moved: false,
        repeated: false,
      }),
    });
    await press("Apply suggestion");
    expect(await screen.findByText("Applied: it is a new commit on the branch.")).toBeTruthy();
    expect(body(sent, `PUT ${base}/pulls/4/suggestions`)).toEqual({ head: sha("b"), comments: ["c1"] });
  });

  it("marks a file viewed and says a viewed one has changed", async () => {
    const sent = await open(page(filesAt), {
      ...talk(),
      ...patch,
      ...viewedChanges("changed"),
      [`PUT ${base}/pulls/4/viewed`]: ok({ path: "src/a.go", viewed: "yes" }),
    });
    expect(await screen.findByText("Changed since you viewed it")).toBeTruthy();
    fireEvent.click(screen.getByRole("checkbox", { name: /Viewed src\/a.go/ }));
    await waitFor(() =>
      expect(body(sent, `PUT ${base}/pulls/4/viewed`)).toEqual({ path: "src/a.go", viewed: true, change: "x1" }),
    );
    expect(screen.queryByText("Changed since you viewed it")).toBeNull();
  });

  it("counts what was viewed, says when a mark is refused and offers none to a Viewer", async () => {
    await open(page(filesAt), {
      ...talk(),
      ...patch,
      ...viewedChanges("yes"),
      [`PUT ${base}/pulls/4/viewed`]: problem(403, "forbidden"),
    });
    expect(await screen.findByText("You have viewed 1 of 1 file.")).toBeTruthy();
    fireEvent.click(screen.getByRole("checkbox", { name: /Viewed src\/a.go/ }));
    expect(await screen.findByRole("alert")).toBeTruthy();
    cleanup();
    await open(page(filesAt), { ...talk(), ...patch, ...viewedChanges("no") }, "viewer");
    await screen.findByRole("heading", { name: /a.go/ });
    expect(screen.queryByRole("checkbox")).toBeNull();
    expect(screen.queryByRole("button", { name: /Comment on line/ })).toBeNull();
  });
});

describe("a pushed branch", () => {
  it("offers to open a pull request from a branch that is ahead", async () => {
    await open("/repositories/payments?tab=branches", {
      [`GET ${base}/refs?kind=branch&limit=50`]: ok({ items: [branch("main"), { ...branch("retry"), ahead: 2 }] }),
    });
    const link = await screen.findByRole("link", { name: "Open pull request from retry" });
    expect(link.getAttribute("href")).toContain("head=retry");
    expect(screen.queryByRole("link", { name: "Open pull request from main" })).toBeNull();
  });
});

describe("merging on the server", () => {
  const mergeabilityAt = `GET ${base}/pulls/4/mergeability`;
  const answer = {
    head: sha("b"),
    base: sha("a"),
    state: "ready",
    can_merge: true,
    blockers: [],
    conflicts: [],
    conflicts_more: false,
    checks_judged: false,
    checks_text: "Results of pipelines are not looked at yet.",
    methods: ["merge", "squash", "rebase"],
    default_method: "merge",
  };
  const made = {
    commit: sha("d"),
    branch_deleted: false,
    checks_judged: false,
    checks_text: answer.checks_text,
    pull_request: pull({ state: "merged" }),
  };

  it("merges the head the answer is for and says why the branch was kept", async () => {
    const sent = await open(page(), {
      ...talk(),
      [mergeabilityAt]: ok(answer),
      [`PUT ${base}/pulls/4/merge`]: ok({ ...made, branch_kept: "it is protected." }),
    });
    await press("Merge pull request");
    expect(await screen.findByText("Merged. The branch was kept: it is protected.")).toBeTruthy();
    expect(body(sent, `PUT ${base}/pulls/4/merge`)).toEqual({
      head: sha("b"),
      method: "merge",
      delete_branch: false,
      title: "Retry twice",
    });
  });

  it("says a refusal and reads again on request, and says plainly when it cannot be asked", async () => {
    await open(page(), {
      ...talk(),
      [mergeabilityAt]: ok(answer),
      [`PUT ${base}/pulls/4/merge`]: problem(409, "conflict"),
    });
    await press("Merge pull request");
    expect(await screen.findByText("It was not merged")).toBeTruthy();
    await press("Look again");
    expect(await screen.findByRole("button", { name: "Merge pull request" })).toBeTruthy();
    cleanup();
    await open(page(), { ...talk(), [mergeabilityAt]: problem(403, "forbidden") });
    expect(await screen.findByText("Your role does not let you read this")).toBeTruthy();
  });

  it("asks nothing of a merged one and shows how it was merged", async () => {
    const merged = pull({
      state: "merged",
      merge_commit: sha("d"),
      merge_method: "squash",
      merged_by: memberMe.member,
      merged_at: when,
    });
    const sent = await open(page(), { ...talk(), [one]: ok(merged, 200, '"v2"') });
    expect((await screen.findByRole("heading", { name: "Merged" })).closest("section")?.textContent).toContain(
      "by you",
    );
    expect(sent.some((s) => s.route === mergeabilityAt)).toBe(false);
  });
});

describe("the words of a review", () => {
  const standingOf = {
    head: sha("b"),
    approvals: 2,
    changes_requested: 0,
    rule: { required: 0, fresh_only: false, not_by_author: false, not_by_pusher: false },
    standing: [],
    asked: [],
  };

  it("counts many, names no rule that does not hold, and says why a review does not count", () => {
    expect(standingSentence(standingOf)).toBe("2 approvals count.");
    expect(standingSentence({ ...standingOf, approvals: 0, changes_requested: 2 })).toBe(
      "No approval counts yet, and 2 reviewers ask for changes.",
    );
    expect(standingSentence({ ...standingOf, approvals: 1 })).toBe("1 approval counts.");
    expect(ruleSentences(standingOf.rule)).toEqual([]);
    expect(ruleSentences({ required: 1, fresh_only: true, not_by_author: true, not_by_pusher: true })).toHaveLength(4);
    expect(ruleSentences({ ...standingOf.rule, required: 2 })).toEqual(["2 approvals are needed before it is merged."]);
    expect(notCountedWords(undefined)).toBe("it does not count");
    expect(notCountedWords("")).toBe("it does not count");
    expect(notCountedWords("something new")).toBe("it does not count");
    expect(notCountedWords("author")).toContain("own review");
    expect(personWords("x", "agent", "me")).toBe("An agent");
    expect(personWords("x", "person", "me")).toBe("Another person");
    expect(personWords("me", "person", "me")).toBe("You");
    expect(dismissedWords({ by: "x", at: when, reason: "r" }, "me")).toBe("Dismissed by another person: r");
  });

  it("says what is missing or wrong with the owners file", () => {
    const owners = { file: "OWNERS", present: true, complete: false, reason: "It was cut.", all: [] };
    render(
      <Owners
        owners={{
          ...owners,
          problems: [
            { line: 0, message: "cannot be read" },
            { line: 3, message: "no owner" },
          ],
        }}
      />,
    );
    expect(screen.getByText("No line of OWNERS names an owner of these files.")).toBeTruthy();
    expect(screen.getByText(/It was cut\./)).toBeTruthy();
    expect(screen.getByText("OWNERS: cannot be read")).toBeTruthy();
    expect(screen.getByText("OWNERS, line 3: no owner")).toBeTruthy();
    cleanup();
    render(<Owners owners={{ ...owners, present: false, problems: [] }} />);
    expect(screen.queryByRole("region")).toBeNull();
  });
});
