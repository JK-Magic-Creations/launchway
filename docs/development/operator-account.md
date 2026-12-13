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
2. **Open the first-run page.** In a browser at the installation's address, open **Sign in**, then **Use a code from the server's host** (`/setup`). **Where do I get a code?** opens the command of step 1.
3. **Paste the code** into **Code from the host** and choose **Register a passkey**. Dashes, spaces and capital letters do not matter. The page never writes the code into its markup, and empties the box once the code is spent. The browser asks for a passkey: this device's lock, a phone or a security key. The page says which step it is at, and lands on **Your account**, signed in.
4. **Add a second passkey.** On **Your account**, under **Passkeys**, choose **Add a passkey** and use another device or a security key. With one passkey, losing it means asking someone with access to the host for a recovery code.
5. **Sign in later.** Open **Sign in** and choose **Sign in with a passkey**. A page that needed sign-in opens again afterwards.
6. **Confirm it is you.** Removing a passkey, adding one and some other changes may ask for the passkey again in a dialog, **Confirm it is you**, when the last check is more than five minutes old. **Cancel** changes nothing.
7. **Remove a passkey** with **Remove**, then **Remove this passkey**. The only passkey cannot be removed; add another first.
8. **End sessions.** Under **Sessions**, each row is a browser, with when it was last active; **You are here** marks this one. **End** ends another one, and **End all other sessions** ends every one but this. **Sign out** at the foot of the navigation ends this one, and the installation's other open pages in this browser notice.
9. **If every passkey is lost**, run `server recovery-code -operator ID -reason "lost every passkey"` on the host (**Lost every passkey?** on the account page shows the command with the operator's id), then paste the code on the first-run page. It removes every old passkey and ends every session.

Each passkey is a row too, with when it was added and last used, and a pill: **Synced** (copied to the operator's other devices), **Not synced yet**, or **This device only**. A time reads as "5 minutes ago"; pointing at it, or reaching it with the keyboard, shows the exact time. **Details** under a row opens the exact times, the model of the device or key when it states one, and the id. **Account details** holds the operator's id and how many operators the installation has.

| The page says | What it means | What to do |
|---|---|---|
| The code was not accepted | The code is wrong, used, expired or replaced, or the first operator exists already. | Check it, or print a new one on the host. |
| Tries from this address are being slowed | Too many wrong codes from this address. Waiting does not void the code. | Wait the time shown, then try again. |
| The passkey request was closed or refused | The browser's prompt was closed, or the device refused. | Try again. Nothing was changed. |
| This device or key already holds a passkey here | The device has a passkey for this operator. | Use another device or a security key. |
| This security key did not say whose passkey it holds | The key answered without the account its passkey belongs to, which the server needs. | Use another passkey, or register this key again. |
| Not signed out: the sign-out was refused from this address | The session is still live; the server takes a sign-out only from the installation's own address. | Open the installation at that address and sign out there. |
| This change was refused from this address | The session is good, but the server takes changes only from the address the installation was set up with. | Open the installation at that address. |
| Your confirmation did not count for this change | The server asked again after the passkey check. | Try the change again. |
| This browser cannot use passkeys here | The browser has no passkey support, or the address is not secure. | Use a current browser at the installation's `https` address. |
| Your session ended, so you were signed out | An hour without use, twelve hours in all, or ended from another browser. | Sign in again; the page opens again afterwards. |

## What the gates check

| Gate | Rule or test | Refuses |
|---|---|---|
| `web-test` | `web/src/pages/signin.test.tsx` | A host code kept in the page's markup, the address or the browser's storage; a path back to another site |
| `web-test` | `web/src/pages/operator/account.test.tsx` | A change without the step-up the server asked for; removing the only passkey from the page |
| `web-test` | `web/src/access/access.test.ts` | A refused change that sends the browser round through sign-in; a sign-out in another page that goes unnoticed |
| `web-e2e` | the ceremonies with a virtual authenticator | A first run, sign-in, step-up or removal that does not finish in a real browser; a host code in the page's markup; a change sent without the header against cross-site requests or from another origin; a body the contract does not allow |
| `test` | `TestTheFirstOperatorSignsUpWithTheHostsCodeOnTheRealServer` | A first run that lets anyone in before the code |

## Done when

**Your account** lists at least two passkeys, and **Sessions** marks this browser.
