---
title: "First run of an installation"
level: how-to
status: in-development
branch: access1
question: "How does the first operator of a new installation sign in?"
---

# First run of an installation

**Question.** How does the first operator of a new installation sign in?

**Up:** [Operator access](../concepts/operator-access.md)

The server refuses every request that needs authentication until the first operator has registered a passkey. The steps run on the server's host, then in a browser.

## Steps

1. Start the server with its public origin, the `https` address browsers reach it at: add `-public-origin https://launchway.example.com` to the flags of [Configuration](../reference/configuration.md). The origin's host is the passkey's RP ID; a passkey made for one origin does not work for another. The host must be a DNS name, not an IP address, and the port is left out for 443. For local development, use `https://localhost:PORT` with a certificate the browser trusts.
2. On the host, print a code with the same database, keyring and origin files as the server: `server setup-code -database-url-file FILE -keyring-file FILE -key-ref REF -public-origin https://launchway.example.com`. It prints one line that starts with `lwc_`, and nothing else. The code lives 10 minutes (`CodeLife`), works once, and a new `setup-code` replaces it. Wrong tries do not void it: each address gets 5, then one every 10 seconds, so someone guessing from another address does not lock you out. The address is the connection's peer; behind a reverse proxy, every client shares the proxy's address unless the proxy's network is given to `-trusted-proxies`, and a forwarded header from any other peer is ignored. Run the command in a shell on the host that you watch yourself, not in a job whose output a log keeps, and carry the code to the browser yourself: whoever reads it within its 10 minutes can use it.
3. In a browser, open `/setup` at the origin (the sign-in page links to it), paste the code and choose **Register a passkey**. The page calls `POST /v1/access/setup/start` and `/finish` with the browser's passkey, and the browser keeps the session cookie `__Host-lw_operator`. Without the web application, call those two operations directly.
4. Check the sign-in: the page lands on **Your account**, which shows the operator, and `operators: 1` from `GET /v1/access/installation`.
5. Add a second passkey on another device with **Add a passkey** on the account (`POST /v1/access/passkeys/start` and `/finish`): with one passkey, losing it needs the recovery command. See [The operator's first run and account](operator-account.md).

If every passkey is lost, run `server recovery-code -operator ID -reason "..."` with the same flags as step 2. The reason is kept in the installation's trail; the code registers a new passkey for that operator, ends every session they had and removes every passkey they had, so a stolen one signs in no more. Add a second passkey again afterwards.

Next: [Create an Organization](create-an-organization.md).

## What the gates check

| Gate | Rule or test | Refuses |
|---|---|---|
| `test` | `TestTheProgramRefusesAConfigurationThatLacksWhatItNeeds` | A server started without `-public-origin` |
| `test` | `TestTheFirstOperatorSignsUpWithTheHostsCodeOnTheRealServer` | A first run that lets anyone in before the code, or prints more than the code |
| `arch` | `directory-door` | Any part but the identity part and the wiring reaching the operators' tables |

## Done when

`GET /v1/access/me` answers 200 with the operator, `setup-code` now exits with an error because an operator exists, and the operator has at least two passkeys.
