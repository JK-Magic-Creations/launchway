---
title: "The operator's first run and account"
level: how-to
status: exists
question: "How does the operator set up the installation in the browser, and look after their passkeys and sessions?"
---

# The operator's first run and account

**Question.** How does the operator set up the installation in the browser, and look after their passkeys and sessions?

**Up:** [Operator access](../concepts/operator-access.md)  
**Down:** [First run of an installation](first-run.md) · [Web application](../architecture/web/index.md)

The operator runs the installation: they create its Organizations and look after the server, and belong to none of them. They sign in with a passkey, never a password. The steps below are in the web application; [First run of an installation](first-run.md) covers the server's side.

## Steps

1. **Print a code on the host.** Run `server setup-code` with the flags the server runs with. It prints one line that starts with `lwc_`. The code works once, for ten minutes.
2. **Open the first-run page.** In a browser at the installation's address, open **Sign in**, then **Set up with a host code** (`/setup`).
3. **Paste the code** into **Code from the host** and choose **Register a passkey**. Dashes, spaces and capital letters do not matter. The browser asks for a passkey: this device's lock, a phone or a security key. The page says which step it is at, and lands on **Your account**, signed in.
4. **Add a second passkey.** On **Your account**, under **Passkeys**, choose **Add a passkey** and use another device or a security key. With one passkey, losing it means asking someone with access to the host for a recovery code.
5. **Sign in later.** Open **Sign in** and choose **Sign in with a passkey**. A page that needed sign-in opens again afterwards.
6. **Confirm it is you.** Removing a passkey, adding one and some other changes may ask for the passkey again in a dialog, **Confirm it is you**, when the last check is more than five minutes old. **Cancel** changes nothing.
7. **Remove a passkey** with **Remove**, then **Remove this passkey**. The only passkey cannot be removed; add another first.
8. **End sessions.** Under **Sessions**, **This browser** is marked; **End** ends another one, and **End all other sessions** ends every one but this. **Sign out** at the foot of the navigation ends this one.
9. **If every passkey is lost**, run `server recovery-code -operator ID -reason "lost every passkey"` on the host (the account page shows the command with the operator's id), then paste the code on the first-run page. It removes every old passkey and ends every session.

| The page says | What it means | What to do |
|---|---|---|
| The code was not accepted | The code is wrong, used, expired or replaced, or the first operator exists already. | Check it, or print a new one on the host. |
| Tries from this address are being slowed | Too many wrong codes from this address. The code still works. | Wait the time shown, then try again. |
| The passkey request was closed or refused | The browser's prompt was closed, or the device refused. | Try again. Nothing was changed. |
| This authenticator already holds a passkey here | The device has a passkey for this operator. | Use another device or a security key. |
| This browser cannot use passkeys here | The browser has no passkey support, or the address is not secure. | Use a current browser at the installation's `https` address. |
| Your session ended, so you were signed out | An hour without use, twelve hours in all, or ended from another browser. | Sign in again; the page opens again afterwards. |

## What the gates check

| Gate | Rule or test | Refuses |
|---|---|---|
| `web-test` | `web/src/pages/signin.test.tsx` | A host code kept in the address or the browser's storage; a path back to another site |
| `web-test` | `web/src/pages/operator/account.test.tsx` | A change without the step-up the server asked for; removing the only passkey from the page |
| `web-e2e` | the ceremonies with a virtual authenticator | A first run, sign-in, step-up or removal that does not finish in a real browser; a change sent without the header against cross-site requests |
| `test` | `TestTheFirstOperatorSignsUpWithTheHostsCodeOnTheRealServer` | A first run that lets anyone in before the code |

## Done when

**Your account** lists at least two passkeys, and **Sessions** marks this browser.
