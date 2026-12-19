---
title: "Using the command line"
level: how-to
status: exists
question: "How do I sign in and run an operation of a Launchway server from a terminal or a script?"
---

# Using the command line

**Question.** How do I sign in and run an operation of a Launchway server from a terminal or a script?

**Up:** [Guides](index.md) · [Command-line reference](../reference/cli.md)

The `launchway` program runs the operations of a server as commands. It does not carry a list of them: it reads the [contract](../concepts/api.md) the server serves at `/v1/openapi.json` and makes one command for each operation that a bearer token can reach, so a newer or older server needs no new build. What is built today is the program, sign-in, the commands for the operations inside an Organization, and table, JSON and YAML output. Paging with `--all`, `jsonl` output, idempotency keys, `If-Match` and `--fetch-etag`, and confirmation of destructive and decision commands are built too. Streams (`--follow`), file downloads, retry keys kept across runs, operator commands and the skills are planned.

## Before you start

- An Organization on a server, and a role in it that holds the permission of the operation you want to run.
- A token for your account. The operations that issue tokens are not in the contract yet, so a token is made by the server's own tests and tools today; this guide starts from a token you already have.
- Go, to build the program from source: there is no released binary yet.

## Steps

1. Build the program.

   ```sh
   go build -o launchway ./cmd/launchway
   ```

2. Sign in. The token is read from standard input, never from an argument, so it is not in the process list or in the shell history. Put the token in a file that only you can read, then send the file in.

   ```sh
   launchway auth login --server https://launchway.example.com --org acme --token-stdin < token-file
   ```

   The program asks the server who the token is (`whoami`) before it keeps anything. It keeps the token in `credentials.json` in the `launchway` folder of your configuration folder, with mode 0600 in a folder of mode 0700. If either is open to the group or to others, the program refuses to read it and says which. The server's address must be `https`; plain `http` is accepted only for this machine (`localhost` or a loopback address) unless you add `--allow-http`.

3. See what the server offers.

   ```sh
   launchway help
   launchway git
   launchway git create-repository --help
   ```

   The first line lists the areas of the server you are signed in to. The second lists the commands of one area. The third shows the operation's summary and description, the arguments in path order, every flag with its description, and the example body from the contract.

4. Run a command. Arguments of the path come first, in order; the query parameters, the headers and the scalar properties of the body are flags of the same name in kebab case.

   ```sh
   launchway git create-repository --name payments --visibility private
   launchway git list-repositories --prefix pay --output table
   launchway git update-repository payments --archived true --if-match '*'
   ```

   A body that is more than flags comes from a file, `--body FILE`, or from standard input, `--body -`; flags given as well are laid over it. An operation that needs an `Idempotency-Key` gets a fresh one, printed to standard error, and `--idempotency-key KEY` sends it again after a lost answer.

5. Read the answer. On a terminal the default is a table, with the required scalar properties of the answer as columns (at most six; `--columns name,created_at` chooses). Anywhere else the default is the answer as JSON. `--output yaml` writes YAML. When a page has a next page, the program says so and names `--cursor`.
6. To read every page of a list, add `--all`: the program follows the cursors, writes the items as one answer, and stops at `--max-pages` (100 unless you say; at most 10000), saying so on standard error with the `--cursor` that continues. `--output jsonl` writes one item on a line, for `jq` and other tools that read a line at a time; it is for lists only.
7. A change that a retry could repeat takes an idempotency key. If you give none to an operation that requires one, the program makes one and prints it on standard error, so you can send the same call again with `--idempotency-key <key>` and have it made once. An operation that takes no key refuses `--idempotency-key`.
8. An operation that changes a thing the server versions needs the ETag you last read: `--if-match '"abc"'` sends it as given, and `--fetch-etag` reads the thing first, says so, and uses what it read. The two cannot go together, and `--fetch-etag` is for updates only. `--fetch-etag` overwrites whatever is current: it reads the thing and then changes it, so a change made by someone else in between is replaced and the lost-update protection of `--if-match` is given up. Pass `--if-match` with an ETag you read earlier when you want that protection.
9. A command that is destructive, or that settles a decision, asks before it runs. It asks only when both standard input and standard error are terminals: you type the name of the command (for example `git delete-repository`), and anything else stops it with exit 2. Anywhere else (a script, or an answer piped in) it does not ask and does not run unless you add `--yes`. A read, and a change that is neither, never ask.

10. Use it in a script. Keep the token in a file of mode 0600 and name it with the server, so no profile is needed:

   ```sh
   launchway git list-repositories --server https://launchway.example.com --org acme --token-file ./token --output json
   ```

   The exit code tells the script what happened: 0 success, 1 the server refused, 2 the command line did not fit, 3 the server or the network failed, 4 not found. A refusal prints the problem's code, its title and its request id on standard error, which is what support asks for.

   A token file is accepted in two shapes. A plain file must belong to you and be closed to the group and to others (mode 0600). A symbolic link is followed, because that is how a Kubernetes Secret volume holds its files; the file it leads to must be a plain file that belongs to you or to root and that the group and others cannot write. It may be readable by them, because a Secret volume is mounted with mode 0644 unless told otherwise, so mount it with `defaultMode: 0400` to keep other users of the pod from reading it. A file that anyone but its owner can write is always refused. The credentials file made by `auth login` is stricter: it must be a plain file of mode 0600 that you own, in a folder of mode 0700 that you own, inside a folder that the group and others cannot write.

11. Switch or leave. `launchway auth status` lists the profiles (one for each server and Organization) and marks the current one, `auth switch NAME` changes it, and `auth logout` forgets one. Logging out removes the saved token from the machine; it does not revoke it at the server.

## What the program refuses to do

- It sends the token only to the server you named. The address of each request is built from that server and the path of the operation, and the request is dropped, with nothing sent, when the result would have another scheme, host or port, a user, a query or a fragment. An operation whose path is not a plain `/v1/` path (no `@`, backslash, `?`, `#`, `//` or `..`) gets no command.
- It follows no redirect, so a redirect to another port of the same host cannot carry the token.
- It writes no control character to your terminal. Escape sequences, the one-character escapes of U+0080 to U+009F, DEL and the characters that turn text around are replaced by spaces in help, tables and messages, and written as `\uXXXX` escapes in JSON output, whoever wrote the text.
- It gives a command name to nobody when two operations would take it, so a name never changes meaning when a server grows. Areas named `auth`, `help` and `version` are the program's own, and an operation in such an area has no command. The reference lists these under "Operations with no command".

## What the gates check

| Rule | What it refuses | Where |
|---|---|---|
| `http-client`, `http-transport` | A hand-made HTTP client: every request goes through `kernel/httpclient`, which sets the time limits and checks the server's certificate against the system's roots. Nothing turns verification off. | `quality/rules.json` |
| `environment` | A read of the process environment, so the program takes its folders from `main` and has no `LAUNCHWAY_TOKEN` variable: a token comes from standard input or a 0600 file. | `quality/rules.json` |
| `TestATokenIsNeverAcceptedAsAnArgument` | An argument that has the shape of a credential: it is refused before any request is made. | `kernel/api/faces/cli/cli_test.go` |
| `TestTheCredentialsFileMustBePrivate` | A credentials file or folder that others can read. | `kernel/api/faces/cli/cli_test.go` |
| `TestNoTokenInDebugOutput` | A token in `--debug` lines, in errors or in answers: all output passes through the scrubber the server's logs use. | `kernel/api/faces/cli/cli_test.go` |
| `TestAPathThatChangesTheHostIsRefusedBeforeAnythingIsSent`, `TestNoRedirectIsFollowed` | A request to another host or port than the server named, and a followed redirect. | `kernel/api/faces/cli/conn_internal_test.go`, `kernel/api/faces/cli/cli_test.go` |
| `TestEscapesFromTheContractAndFromAnswersNeverReachTheTerminal` | An escape sequence or turn-around character in help, a table, a message or a JSON answer. | `kernel/api/faces/cli/cli_test.go` |
| `TestEveryEligibleOperationHasExactlyOneCommand` | An operation a token can reach that has no command, or two operations with one command name. | `kernel/api/faces/faces_test.go` |
| `TestTheCLIReferenceIsWrittenFromTheContract` | A command table that differs from the contract. | `kernel/api/faces/reference_test.go` |

## Done when

- `launchway auth status` lists the profile and prints no token.
- `launchway git list-repositories` answers with the repositories of the Organization.
- A command with a wrong flag exits with 2 and prints no value you typed.
