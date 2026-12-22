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
The server does everything below. The settings pages are not built, so each step names the API operation it uses.
:::

## Goal

Members sign in with the account they already have at your OpenID Connect provider. This guide uses Authentik as the example. Any provider that signs its ID tokens with a public key works the same way.

## Before you start

- The Owner role, and a passkey used in the last five minutes.
- An administrator's account at the provider.
- The provider reachable from the server over https, with a certificate a public authority signed.
- For a provider inside your network: the operator of the installation allows it first. See [A provider inside your network](#a-provider-inside-your-network).

## Steps

1. **Find your return address.** Each Organization has its own. `listIdentityConnections` gives it, also before you have a connection: `https://launchway.example.com/sign-in/return/` and your Organization's id.
2. **Make the application at the provider.** In Authentik, make a provider of the type OAuth2/OpenID with an application, and set:

   | Setting | Value |
   |---|---|
   | Client type | Confidential |
   | Redirect URI | The return address of step 1, matched strictly |
   | Signing key | Any certificate with a key pair. With none, Authentik signs with the client secret, and Launchway refuses that |
   | Subject mode | One that never changes for a person, such as the hashed user id. Not the e-mail address or the user name |
   | Scopes | `openid` |

3. **Connect it.** `addIdentityConnection` takes a name your members will read on the sign-in page, the issuer, the client id and the client secret. The issuer is exactly what the provider calls itself. For Authentik that is `https://id.example.com/application/o/launchway/`, with the slash at the end. The secret is never shown again.
4. **Turn it on.** `turnOnIdentityConnection` reads the provider's documents and keys first. If something is missing it stays off and the answer says what.
5. **Link your own account.** `startIdentityLink` sends you to the provider and back. Each member does this once. Being known at the provider lets nobody in: an account with no link is refused.

## Check that it works

Sign out, and sign in with the provider from the sign-in page. The Organization's audit trail shows the connection, the link and the sign-in.

## Keep in mind

- **Someone disabled at the provider** cannot sign in again, but a session they have open can last up to 8 hours. To end it at once, turn the connection off, which ends every session that began there.
- **Keep a passkey.** It works when the provider is down. Launchway refuses a change that would leave you, or the Organization's Owners, with no way in.
- **To replace the secret,** use `replaceIdentityConnectionCredentials`. The links stay.
- **To move to another issuer,** connect it as a new one and let members link again.

## A provider inside your network

The server refuses to talk to an address inside your network unless the operator named its host. In the Helm chart:

```yaml
server:
  identityProviders:
    - {host: id.example.internal, cidr: 192.0.2.7/32, port: 443}
```

This gives the server `-identity-provider-networks` and opens the network policy to that address. For a provider on a public address, list where the server may connect in `networkPolicy.egress.identityProviders` instead. With neither, the network policy lets the server reach no provider.
