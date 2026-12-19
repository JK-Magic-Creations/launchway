---
title: "Using the command line"
level: how-to
status: exists
question: "How do I sign in and run an operation of a Launchway server from a terminal or a script?"
---

# Using the command line

**Question.** How do I sign in and run an operation of a Launchway server from a terminal or a script?

**Up:** [Guides](index.md) · [Command-line reference](../reference/cli.md)

The `launchway` program runs the operations of a server as commands. It does not carry a list of them: it reads the [contract](../concepts/api.md) the server serves at `/v1/openapi.json` and makes one command for each operation that a bearer token can reach, so a newer or older server needs no new build. What is built today is the program, sign-in, the commands for the operations inside an Organization, and table, JSON and YAML output. Paging with `--all`, streams, file downloads, retry keys kept across runs, operator commands, the MCP server and the skills are planned.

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

6. Use it in a script. Keep the token in a file of mode 0600 and name it with the server, so no profile is needed:

   ```sh
   launchway git list-repositories --server https://launchway.example.com --org acme --token-file ./token --output json
   ```

   The exit code tells the script what happened: 0 success, 1 the server refused, 2 the command line did not fit, 3 the server or the network failed, 4 not found. A refusal prints the problem's code, its title and its request id on standard error, which is what support asks for.

7. Switch or leave. `launchway auth status` lists the profiles (one for each server and Organization) and marks the current one, `auth switch NAME` changes it, and `auth logout` forgets one. Logging out removes the saved token from the machine; it does not revoke it at the server.

## What the gates check

| Rule | What it refuses | Where |
|---|---|---|
| `http-client`, `http-transport` | A hand-made HTTP client: every request goes through `kernel/httpclient`, which sets the time limits and checks the server's certificate against the system's roots. Nothing turns verification off. | `quality/rules.json` |
| `environment` | A read of the process environment, so the program takes its folders from `main` and has no `LAUNCHWAY_TOKEN` variable: a token comes from standard input or a 0600 file. | `quality/rules.json` |
| `TestATokenIsNeverAcceptedAsAnArgument` | An argument that has the shape of a credential: it is refused before any request is made. | `kernel/api/faces/cli/cli_test.go` |
| `TestTheCredentialsFileMustBePrivate` | A credentials file or folder that others can read. | `kernel/api/faces/cli/cli_test.go` |
| `TestNoTokenInDebugOutput` | A token in `--debug` lines, in errors or in answers: all output passes through the scrubber the server's logs use. | `kernel/api/faces/cli/cli_test.go` |
| `TestEveryEligibleOperationHasExactlyOneCommand` | An operation a token can reach that has no command, or two operations with one command name. | `kernel/api/faces/faces_test.go` |
| `TestTheCLIReferenceIsWrittenFromTheContract` | A command table that differs from the contract. | `kernel/api/faces/reference_test.go` |

## Done when

- `launchway auth status` lists the profile and prints no token.
- `launchway git list-repositories` answers with the repositories of the Organization.
- A command with a wrong flag exits with 2 and prints no value you typed.
