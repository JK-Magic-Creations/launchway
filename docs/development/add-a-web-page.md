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
3. **Use the kit.** `Button`, `Link`, `SearchField`, `Table`, `Notice`, `EmptyState`, `ErrorState`, `Loading`, `PageHeader` and `Icon` are in `web/src/kit`. Colors, spacing and type come from the tokens of `web/src/kit/tokens.css`; a page has no colors of its own and no inline style. If a part the page needs is missing, add it to the kit with its tests.
4. **Register the page.** Add it to `web/src/pages/core.ts`, with its address, title and component, and `nav` if it belongs in the navigation. An address that another page already has stops the application when it starts. Pages of modules will be compiled in the same way; they arrive with the first module that has pages.
5. **Every page is public.** The platform has no sign-in yet, so a page shows nothing that needs one.
6. **Write the tests** beside the component, with the fetch replaced in the test. Cover the loading, done and failed states, and each branch: `web-test` holds every file to the coverage floor.
7. **Run the gates.** `make web-format web-lint web-types web-unused web-test web-build` and `make check-browser`. The browser gate visits every page a link reaches, in four views, and fails on any accessibility violation it finds.

## Rules

- No invented data: a page shows only what the server answered, and the bundle holds no example data.
- No page that is not finished, and no flag that hides one.
- Every control has a visible label or an accessible name; every page has one heading of level 1.

## Known limits

- No module has pages yet.
- No operation reports a caller's permissions yet, so there is no page that needs one.
