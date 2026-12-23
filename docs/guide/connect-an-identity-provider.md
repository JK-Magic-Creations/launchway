---
title: "Connect an identity provider"
level: how-to
status: in-development
question: "How do I let the members of my Organization sign in through our own sign-in system, such as Authentik?"
---

# Connect an identity provider

**Question.** How do I let the members of my Organization sign in through our own sign-in system, such as Authentik?

**Up:** [Guides](index.md)  
**Down:** [Signing in through an identity provider](../architecture/access/identity-providers.md)

::: warning In development
This works, and has not been tried with every provider. Each step names the page and the API operation it uses.
:::

## Goal

Members sign in with the account they already have at your OpenID Connect provider. This guide uses Authentik as the example. Any provider that signs its ID tokens with a public key works the same way.

## Before you start

- The Owner role, and a passkey used in the last five minutes.
- An administrator's account at the provider.
- The provider reachable from the server over https, with a certificate a public authority signed.
- For a provider inside your network: the operator of the installation allows it first. See [A provider inside your network](#a-provider-inside-your-network).

## Steps

1. **Make the application at the provider.** In Authentik, make a provider of the type OAuth2/OpenID with an application, and set:

   | Setting | Value |
   |---|---|
   | Client type | Confidential |
   | Redirect URI | Known after step 2. If the provider wants one now, enter a placeholder on your own address, `https://launchway.example.com/sign-in/return/`, and correct it in step 3 |
   | Signing key | Any certificate with a key pair. With none, Authentik signs with the client secret, and Launchway refuses that |
   | Subject mode | One that never changes for a person, such as the hashed user id. Not the e-mail address or the user name |
   | Scopes | `openid` |

2. **Connect it.** Open **Settings**, then **Identity providers** (`addIdentityConnection`). It takes a name your members will read on the sign-in page, the issuer, the client id and the client secret. The issuer is exactly what the provider calls itself. For Authentik that is `https://id.example.com/application/o/launchway/`, with the slash at the end. The secret is never shown again. Connecting, turning on and replacing the credentials need your passkey, since they decide who gets in; if you signed in another way and have none, add one first under **Your account**.
3. **Give the provider your return address.** The new entry shows it (`return_address`), and it is this connection's alone: `https://launchway.example.com/sign-in/return/`, your Organization's id and the connection's. Put it in the provider as the only redirect URI, matched strictly.
4. **Turn it on.** **Check and turn on** (`turnOnIdentityConnection`) reads the provider's documents and keys first. If something is missing it stays off and the answer says what.
5. **Link your own account.** In **Your account**, under **Linked accounts** (`startIdentityLink`). It sends you to the provider, which asks you to sign in there again, and back. It needs your passkey. Each member does this once. Being known at the provider lets nobody in: an account with no link is refused.

## Check that it works

Sign out. On the sign-in page, name your Organization, choose **Use an identity provider**, then yours. The Organization's audit trail shows the connection, the link and the sign-in.

## Keep in mind

- **Someone disabled at the provider** cannot sign in again, but a session they have open can last up to 8 hours, and an API token they made in it until it expires. To end both at once, turn the connection off: it ends every session that began there and every token made on the provider's word, for all members. You can turn it on again; the links stay, the tokens do not come back.
- **What turning it off does not end:** a passkey the person registered, an SSH key they added, and what they made after using it. To end all of it, [remove the member](manage-members.md#remove-someone). A member who had none can register their first after signing in through the provider, if yours is the only Organization they belong to.
- **What lasts needs a passkey.** A sign-in through the provider is not enough to add or remove a passkey or an SSH key, to add a deploy key, to issue a join code for a Station or a server, or to confirm a server. Nor is it enough for what decides where a secret goes: an entry of the vault, a grant, the credential of a pipeline or the refs it is used on, a push mirror, another default branch, who may push to the default one, and the rules of refs. The page asks for your passkey then; if you have none, add one first under **Your account**. A person's passkeys work in every Organization they belong to, and your provider speaks for yours only.
- **A provider that does not say when someone signed in** (it sends no `auth_time` in the ID token) cannot be used to link an account or to confirm that it is you. Launchway asks for the time whenever it needs one (`max_age`), and a provider that follows the standard then sends it.
- **Keep a passkey.** It works when the provider is down. Launchway refuses a change that would leave you, or the Organization's Owners, with no way in.
- **To replace the secret,** open **Replace the credentials** on its entry (`replaceIdentityConnectionCredentials`). The links stay.
- **To move to another issuer,** connect it as a new one and let members link again.

## What to review after a compromise

If someone else had an account at the provider, or the provider itself, turn the connection off first. That ends the sessions and the tokens made on its word. Then read the Organization's audit trail from the day it began, and look at what stays:

- **Service accounts** and the roles of members: remove or correct those nobody on your side made.
- **Join codes:** void those of servers that are still open. One of a Station cannot be voided: it ends by itself, after 7 days at the latest, so look for Stations that joined since.
- **Stations** and their **pools**: revoke each Station you do not know.
- **Passkeys, SSH keys and deploy keys:** each member checks their own under **Your account**, and an Owner the deploy keys.
- **Linked accounts:** an account linked while the provider was in the wrong hands signs in again when you turn the connection on. Remove the connection and connect it anew if you are not sure.

## A provider inside your network

The server refuses to talk to an address inside your network unless the operator named its host and port. In the Helm chart:

```yaml
server:
  identityProviders:
    - host: id.example.internal
      cidr: 192.0.2.7/32
      port: 443
      # Only these Organizations may connect it. Without this line, every one may.
      organizations: [0190a1b2-c3d4-7e5f-8a9b-0c1d2e3f4a91]
```

This gives the server `-identity-provider-networks` and opens the network policy to that address. Every address the provider names in its own documents must be on that host and port, or public. For a provider on a public address, list where the server may connect in `networkPolicy.egress.identityProviders` instead. With neither, the network policy lets the server reach no provider.
