# Changes {#changes}

A Launch to a protected Environment is a **change**. Launchway keeps a record of it as it happens, so that nobody files anything by hand: what was launched, why, who made it and who cleared it, the evidence, and how it went. This page says how an Environment decides whether a Launch makes a change record, and what the record holds.

You do not have to set anything up. A small install makes a receipt for every Launch to production and does not wait.

## What an Environment says {#environment}

Each Environment in the server's configuration has three optional settings (see [the server's configuration](../reference/server-config.md)):

```yaml
environments:
  - name: production
    target: cluster-a
    projects: ["*"]
    tier: production        # dev, test, staging or production; read from the name when left out
    change: required        # none, record or required
    window: { days: [mon, tue, wed, thu, fri], from: "09:00", to: "16:00", zone: America/Chicago, outside: wait }
```

| Setting | Meaning |
|---|---|
| `tier` | What kind of place it is. A name such as `prod`, `staging` or `qa` is read as the tier it says; any other name is `dev`. |
| `change` | `none` makes no record. `record` makes a record and does not wait. `required` makes a record and waits for the Clearance its risk asks for. The default is `record` in the production tier and `none` below it. |
| `window` | When Launches here are allowed. Outside it a Launch waits until the window opens (`outside: wait`, the default) or is refused (`outside: refuse`). |

A Repository in a Project marked for card-data rules (PCI scope) always has `required` in the production tier, whatever the Environment says. A rule can only be made stricter, never looser, by what a Project is.

`GET /api/v1/environments` and the `get_deployments` tool show the tier and the change setting that apply.
