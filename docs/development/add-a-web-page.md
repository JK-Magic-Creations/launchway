---
title: "Add a web page"
level: how-to
status: in-development
branch: web0
question: "How do I add a page to the web application, from the core or from a module?"
---

# Add a web page

**Question.** How do I add a page to the web application, from the core or from a module?

**Up:** [Web application](../architecture/web/index.md)

A page is a component, an address, a title, an access rule and, if it belongs there, a place in the navigation. It reads only what the server answers, through the generated client. `web/src/pages/About.tsx` is a complete example.

## Steps

1. **Make sure the operation exists.** A page reads through an operation of the contract. If none answers what the page needs, [add an API operation](add-an-api-operation.md) first. The client is generated from the contract by every web gate, so the new operation can be called by its id.
2. **Write the component.** Start it with `PageHeader`: the title, one line that says what the page is for, and `help`, the text a person opens under "About this page". Read with `useRead` and `call`:

   ```tsx
   const read = useRead((signal) => call("getContract", {}, signal));
   ```

   Show `Loading` while the state is `loading`, `ErrorState` with the error when it is `failed`, and the answer when it is `done`. Show `EmptyState` when the answer is an empty list, with the reason.
3. **Use the kit.** `Button`, `Link`, `TextField`, `Table`, `Notice`, `EmptyState`, `ErrorState`, `Loading`, `PageHeader` and `Icon` are in `web/src/kit`. Colors, spacing and type come from the tokens of `web/src/kit/tokens.css`; a page has no colors of its own and no inline style. If a part the page needs is missing, add it to the kit with its tests.
4. **Register the page.**
   - In the core, add it to `web/src/pages/core.ts`.
   - In a module, export the module's pages from `modules/NAME/web/index.ts`:

   ```ts
   import { defineModule } from "../../../web/src/app/define.ts";
   import { Audit } from "./Audit.tsx";

   export default defineModule({
     name: "audit",
     pages: [
       {
         path: "/audit",
         title: "Audit",
         access: { permission: "audit.read" },
         component: Audit,
         nav: { label: "Audit", icon: "info", order: 40 },
       },
     ],
   });
   ```

   The build finds the file; nothing else is changed. An address that another page already has stops the application when it starts.
5. **Choose the access rule.** `"public"` is for a page anyone may open. `{ permission: "NAME" }` shows the page only to a caller the server says holds that permission. Until the API reports permissions, such a page is not shown to anyone.
6. **Write the tests** beside the component, with the fetch replaced in the test. Cover the loading, done and failed states, and each branch: `web-test` holds every file to the coverage floor.
7. **Run the gates.** `make web-format web-lint web-types web-unused web-test web-build web-e2e`. The browser gate visits every page a link reaches, in four views, and fails on any accessibility violation it finds.

## Rules

- No invented data: a page shows only what the server answered, and the bundle holds no example data.
- No page that is not finished, and no flag that hides one.
- Every control has a visible label or an accessible name; every page has one heading of level 1.

## Known limits

- The format, lint and coverage checks read only `web/`. They must be extended when the first module adds a web package.
- No operation reports a caller's permissions yet.
