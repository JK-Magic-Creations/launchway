---
title: "Invite and remove members"
level: how-to
status: in-development
question: "How do I let a person into my Organization, and how do I shut them out again?"
---

# Invite and remove members

**Question.** How do I let a person into my Organization, and how do I shut them out again?

**Up:** [Guides](index.md)  
**Down:** [Members: inviting and removing](../architecture/access/members.md)

::: warning In development
Each step names the page and the API operation it uses. The command line lists members and invitations; it does not change them yet.
:::

## Before you start

You need the Owner role. Each change asks for your passkey if you have not used it in the last five minutes. A sign-in through an identity provider is not enough.

## Invite someone

1. Open **Settings**, then **Members**, and choose **Invite someone** (`inviteMember`). Enter the name the other members will see and choose a role. The roles are:
   - **Owner:** manages everything, members and secrets included.
   - **Maintainer:** pushes to every branch, the default one included, and manages repositories and their deploy keys.
   - **Developer:** pushes branches and opens pull requests. The default branch asks for a Maintainer.
   - **Viewer:** reads.
2. Copy the link. It is shown once. Give it to the person in a way only they read, because whoever opens it first can join. It works once, for 72 hours.
3. The person opens the link and joins with a new passkey, a passkey they already have here, or an account at your [identity provider](connect-an-identity-provider.md). They can change their name in **Your account**.

If the link is lost, choose **New link**: the old one stops working. If you change your mind, choose **Withdraw**.

## Remove someone

1. In **Members**, choose **Remove** beside the person (`removeMember`).
2. Read the question. It lists the service accounts and their tokens, deploy keys, Station pools and identity providers they made, and the Stations that joined with their codes. Those stay and go on working. Choose **Revoke** beside a Station that should not (`revokeStation`, or `access revoke-station` on the command line). The button waits until the list is there; if it cannot be read, choose **Go on without the list** and look afterward.
3. Confirm. To change nothing, choose **No, keep them**.

What happens then:

- **At once,** within two seconds: their sessions, API tokens and Git access to this Organization end, over HTTPS and SSH. A clone that is running stops. The invitations they made and the join codes they issued end.
- **Not by itself:** a join code whose maker was not recorded. The question says when one is still open. It runs out within 7 days, so check each new Station until then.
- **After a day,** if they are in no other Organization: their passkeys and SSH keys are deleted. In another Organization they keep everything.
- **To come back** they need a new invitation, and are a new member.

**Afterward,** replace every secret the person knew, such as the token of a service account. Whatever they cloned, they still have.

## Who cannot be removed

- **The last Owner,** and an Owner without whom no Owner could sign in. Make another member an Owner first, one who has a passkey.
- **An Owner made by the host's command** (`create-organization`). The list says so. They can do everything else an Owner does, so invite a second Owner early.

## Upgrade to roles that push

Before this version only an Owner could push. From it on, the roles **developer** and **maintainer** push as well, so an upgrade changes what credentials that exist already may do:

1. **Tokens, service accounts and agents with the role developer** may push branches and open pull requests.
2. **Those with the role maintainer** may push the default branch too, and so reach the secrets of the runs of that branch.
3. **Deploy keys that may write** lose the default branch. They push every other branch. A tool that writes to the default branch needs an Owner to open that branch, or a service account with the role maintainer.
4. **Refs that a pipeline names for its secrets** (`secret_refs`) are made and moved by maintainers and Owners only. A deploy key or a developer's token that pushes such a ref today is refused.
5. **Pipelines whose address changed after their credential was named** keep it. From this version on, a new address takes the credential off, and a person names it again.
6. **What decides where a secret or a repository goes needs a passkey**: a push mirror, the credential of a pipeline, a grant, an entry of the vault, another default branch, who may push to the default one, the rules of refs, and the choice of an identity provider. A token and a sign-in through an identity provider are not enough. Whoever signs in only through a provider adds a passkey first. An administrator should review the existing push mirrors once.

To see whom and what this touches, run the report of the new version on the server, before the upgrade. It only reads:

```sh
server branch-rights-report -database-url-file /run/secrets/database-url
```

It prints one line for each: `gains-push`, `gains-default-branch`, `loses-default-branch`, `needs-maintainer` or `credential-kept-after-move`, with the ids. Revoke or lower what should not push. For each `needs-maintainer` line, check who pushes that ref, and what is on it now: the secrets go to that. For each `credential-kept-after-move` line, look at the address the pipeline reads from: the credential is sent there. If it is not the place you named it for, take the credential off and replace its value.

## Names of those who left

The audit trail names people by a member id, never by name. **Former members** on the same page says who an id was. A name is kept for 365 days. If the person asks to be forgotten, choose **Forget** (`forgetFormerMember`): the name is deleted for good, and the trail keeps what the id did.
