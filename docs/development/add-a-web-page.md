---
title: "Add a web page"
level: how-to
status: exists
question: "How do I add a page to the web application?"
---

# Add a web page

**Question.** How do I add a page to the web application?

**Up:** [Web application](../architecture/web/index.md)

A page is a component, an address, a title and, if it belongs there, a place in the navigation. It reads only what the server answers, through the generated client. `web/src/pages/About.tsx` is a complete example.

## Steps

1. **Make sure the operation exists.** A page reads through an operation of the contract. If none answers what the page needs, [add an API operation](add-an-api-operation.md) first. The client is generated from the contract by every web gate, so the new operation can be called by its id.
2. **Write the component.** Start it with `PageHeader`: the title, one line that says what the page is for, and `help`, the text a person opens under "About this page". Read with `useRead` and `call`:

   ```tsx
   const read = useRead((signal) => call("getContract", {}, signal));
   ```

   Show `Loading` while the state is `loading`, `ErrorState` with the error when it is `failed`, and the answer when it is `done`. Show `EmptyState` when the answer is an empty list, with the reason.
3. **Use the kit.** `Button`, `Link`, `SearchField`, `TextField`, `SelectField`, `SecretField` (for a code or anything secret: never controlled, so never in the markup), `ShowMore`, `Pill`, `Table`, `Notice`, `Dialog`, `Time`, `EmptyState`, `ErrorState`, `Loading`, `PageHeader` and `Icon` are in `web/src/kit`. Colors, spacing and type come from the tokens of `web/src/kit/tokens.css`; a page has no colors of its own and no inline style. If a part the page needs is missing, add it to the kit with its tests.
4. **Register the page.** Add it to `web/src/pages/core.ts`, with its address, title and component, and `nav` if it belongs in the navigation. An address may hold parts that change, written `:name`, as `/o/:slug/members`; the page reads one with `useParam("slug")`, and such a page is not in the navigation. An address that another page already has stops the application when it starts. Pages of modules will be compiled in the same way; they arrive with the first module that has pages.
5. **Decide who may open it.** A page is open to whoever is signed in unless its definition says `access: "operator"` or `access: "member"`; a visitor who is not signed in is sent to sign in, unless the definition says `visitor: true`. An operator's page is drawn only for a signed-in operator, and reads and changes with `operatorCall` instead of `call`; a person's page, only for a person signed in to an Organization, with `memberCall`. Either way, so that a session that ended goes back to sign-in and a step-up is asked when the server wants one. A change sends the header the contract requires:

   ```tsx
   await operatorCall("revokeOperatorSession", { path: { session: id }, headers: csrf }, signal);
   ```

   Put the page in the operator's part of the navigation with `nav: { section: "operator", ... }`, or a person's page in the Organization's part with `nav: { section: "organization", ... }`; a page there that is open to others stops the application when it starts. A list the server pages reads with `useKeyset` and shows `ShowMore` under its rows; a change runs with `useAction`. Show a refusal with `Failure`, and give it a `Wording` for the error codes that mean something particular on this page. A passkey ceremony uses the functions of `web/src/access/ceremony.ts` (built on `web/src/webauthn/ceremony.ts`) and shows its step with `CeremonyProgress`.
6. **Write the tests** beside the component, with the fetch replaced by `fakeServer` (`web/src/api/testing.server.ts`) and, for a ceremony, the browser's credentials by `fakeAuthenticator` (`web/src/webauthn/testing.passkeys.ts`). Find elements by role and name, not by class. Cover the loading, done and failed states, and each branch: `web-test` holds every file to the coverage floor.
7. **Run the gates.** `make web-format web-lint web-types web-unused web-test web-build` and `make check-browser`. The browser gate visits every page a link reaches, in four views, and fails on any accessibility violation it finds.

## Rules

- No invented data: a page shows only what the server answered, and the bundle holds no example data.
- No page that is not finished, and no flag that hides one.
- Every control has a visible label or an accessible name; every page has one heading of level 1.

## Known limits

- No module has pages yet.
- No operation reports a caller's permissions yet; the operator's pages are the only ones behind sign-in.
