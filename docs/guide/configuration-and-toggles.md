# Configuration and feature toggles {#configuration-and-toggles}

One place to see and change what an application reads while it runs, whatever it runs on: **feature toggles**
(a value that turns something on, off or to a share of users), **configuration** (typed settings per application
and environment), and **secrets** (kept apart, as references). This page is about configuration and how an
application reads it and the toggles; [Switches (feature toggles)](feature-toggles.md) has the toggle model and its rules.

Configuration is on an **application's page**, in the **Configuration** tab (the values, a comparison of two
environments, the history with its differences, and how the settings are delivered and whether they drifted), and
the **Feature toggles** tab has the *Connect your app* panel. The same things are in the API, in the command line
(`launchway config app ...`) and as tools for an agent (MCP).

## Settings

A **setting** belongs to one application (one service of a Repository) and has a name, a **type**, a **mode**, rules
and, if you like, a **safe value**.

| Type | A value is | Rules you can add |
|---|---|---|
| `string` | text | a pattern (`regex`), `min_length`, `max_length`, a list it must be one of (`enum`) |
| `number` | a number | `min`, `max` |
| `bool` | true or false | none |
| `json` | any JSON value | a JSON Schema (`schema`) |
| `duration` | such as `30s` or `5m` | `min_duration`, `max_duration` |
| `secret` | **a reference** to a secret, such as `vault://team/app#key` | none: a value that is not a reference is refused |

A secret setting never holds a secret. Launchway keeps the reference (which store, which key); the application, or
the operator that mounts it, reads the value where it lives. When you import a file, a name that looks like a
password, a token or a key is not imported as a value: the plan lists it so you can make a reference for it.

**Mode** says how the application gets the value:

- **Static**: the value is delivered to the runtime (below) and read when the application starts or reloads.
- **Live**: the value is also served over OpenFeature as a flag named `config.NAME`, so a running application reads
  a change without a restart. A secret reference is never live.

A **value** is set for an **environment** (and, where it matters, a **zone**) and is owned by the application or,
as a default for all of them, by the Repository. Every value is checked against the setting's type and rules
before it is kept, and a value that no longer fits when a rule is tightened is refused until it is changed.

### Which value wins

For one place (an environment, and perhaps a zone) the value that wins is decided by one rule, which
`launchway config app explain` and the page both say in a sentence:

1. A value owned by the application beats one owned by its Repository.
2. Within an owner, a value for an environment **and** a zone beats one for an environment or a zone, which beats
   one for every place.
3. A value for an environment only and a value for a zone only never beat each other. If both apply to a place with
   different values, **the change that made the second is refused** and the message names the place and asks for a
   value for that environment and zone. There is no silent tie-break.
4. A value replaces the other whole: nothing is merged.

## Changing a value

Every change asks **why**. Changing a setting's *definition* (its safe value, rules, type or mode) when a protected environment has a value of it is held like an advance, because a retreat goes back to the safe value; and a declared safe value only counts for a retreat if it was not changed after the current value was set. Only the latest change of a value can be reverted, and a retreat cannot be reverted or undone as a retreat: going forward again is a change that asks for approval. In a **protected** environment, a change that moves a value away from where it was
(an **advance**) waits for an approval from someone other than the person who asked, with the operator role in that
environment (the same rule as feature toggles: `approvals.allow_self` lets a person approve their own, and the
environment's reviewers, if it names some, decide who). A waiting change has not happened. A value set for every
environment is held to the strictest environment, and needs the reviewers of every protected environment it reaches.

**Going back is never held.** A **retreat** is a change to the setting's declared safe value, or back to the value
it had before its last change (`launchway config app retreat`, the *Go back* button, or reverting a change from
the history). It needs no approval, it is not queued behind anything, and it is always recorded as a retreat. Declare
a safe value for any setting you may need to take back in a hurry.

Each applied change, and each waiting one, is in the history with who, when, why, how (page, command line, agent,
import), the value before and after (the page shows the difference), whether it was a retreat, and who approved it.
A change applied in a protected environment is also offered to the change records of the Environment through a hook
(`configstore.Deps.Recorder`); where change records are not switched on, nothing is made and the history and the
audit log still hold the change.

## Importing what you already have

`launchway config app import REPOSITORY SERVICE --env E --format env -f app.env` reads an environment file
(`NAME=value`, comments, `export`, quotes), and `--format configmap` reads a Kubernetes ConfigMap. Without `--apply`
it only plans: the type it infers for each entry (bool, number, duration, JSON, else text) and what would happen.
With `--apply` it defines the settings that are missing and sets the values, through the same safeguards as any
change. A Kubernetes Secret is refused.

## How a runtime gets the static settings

Say how an environment (and zone) receives them with `launchway config app delivery-set` or the API. Whatever the
runtime, the settings are rendered the same way and compared with what is there.

| Runtime | How it is delivered | Reload | Drift |
|---|---|---|---|
| **Kubernetes** | The **deploy runner**, which only calls out to Launchway, writes a ConfigMap Launchway owns (labelled `app.kubernetes.io/managed-by: launchway` and `launchway.dev/config`; one it did not make is never taken over) in a namespace the runner's target lists under `config_namespaces`. | `file`: mount the ConfigMap, and the application re-reads the file; `restart`: the settings' hash is put on the pod template of a Deployment, StatefulSet, DaemonSet or Argo Rollout, and its own rolling strategy replaces the pods; `none`: only the ConfigMap is written. | The runner looks at the ConfigMap every few minutes; a key changed, missing or added by hand is shown. |
| **Virtual machine, host built from an image** | A file and a step template (**render**): `launchway config app render ... --step`. No runner reaches a machine yet, so the step is yours to run from a pipeline; it fetches the file, puts it at the path and reloads the service. | the step's `systemctl reload` | not looked at |
| **Serverless** | The same rendered values and a step template for the provider's own command. No provider adapter exists yet. | the provider's | not looked at |

With the `restart` strategy on a workload that Argo CD also manages from Git, the added annotation on the pod
template shows as a difference from Git: let Argo CD ignore `spec.template.metadata.annotations` for
`launchway.dev/config-hash`, or use the `file` strategy.

The runner's cluster rights are the point to grant deliberately: add `config_namespaces: [shop]` to the
runner's target (under `deploy.targets.<name>`) and give the runner's service account `get`, `create` and `update` on ConfigMaps (and `get` and `patch` on the
workload kinds it rolls) in those namespaces only. With none listed it delivers nothing.

## Reading live settings and toggles from an application (OpenFeature)

Launchway implements the server side of **OpenFeature**: any OpenFeature SDK reads toggles and live settings with
no Launchway library. Make a key for the application in its environment (*Connect your app* on the Feature toggles
tab, or `launchway config app keys create`). There are two kinds. A **server key** (`lwc_<id>_<secret>`) is the application's secret: it reads the Repository's toggles and the application's live settings, and a request that carries an `Origin` header (a web page) is refused with no CORS headers, so a browser cannot be made to read with it. A **client key** (`lwp_<id>_<secret>`, made with `--kind client` or the *Make a client key* button) is for a web page: it sees only toggles marked client-visible and no setting, and is answered with the page's origin. Either key is shown once, is kept only
as a hash, can be rotated (the old one works for an overlap, a day unless said) and revoked, and can only read. It
reads the toggles of the Repository in that environment and the application's live settings. A toggle SDK key of the
Repository's environment (`lwt_srv_...`, or a client key for a browser, which sees only client-visible toggles) works
the same way.

**OFREP**, the OpenFeature Remote Evaluation Protocol, for providers that ask Launchway for each value:

| Request | Answer |
|---|---|
| `POST /ofrep/v1/evaluate/flags/{key}` with `{"context": {"targetingKey": "user-1", "plan": "pro"}}` | `200 {key, value, reason, variant, metadata}`; `404 FLAG_NOT_FOUND`; `400 TARGETING_KEY_MISSING`, `INVALID_CONTEXT` or `PARSE_ERROR` |
| `POST /ofrep/v1/evaluate/flags` | every flag the key may see, in key order, with an `ETag` (and `304` for a matching `If-None-Match`) |
| `GET /ofrep/v1/configuration` | what the server supports |

`targetingKey` is the key percentage rollouts bucket by; the other attributes are what rules look at. A zone is the
context attribute `zone` (or the `X-Launchway-Zone` header) and picks which layer of a live setting applies. The
reasons are `STATIC`, `DEFAULT`, `TARGETING_MATCH`, `SPLIT`, `DISABLED` and `ERROR`. The context of an evaluation is
never logged or stored. OFREP is for applications that cannot evaluate locally: it is rate limited per key, and
Launchway's control plane is not a flag CDN.

**flagd**, for applications that evaluate locally: `GET /flagd/v1/flags` gives the toggles and live settings as flagd's
flag definitions (rules as JsonLogic, rollouts as `fractional`), with an `ETag`. Point flagd, or a provider in
file mode, at it as an HTTP source with the key as the bearer token. This is the **HTTP** sync flagd supports
(it polls and sends `If-None-Match`); Launchway does **not** serve flagd's gRPC sync stream, which would bring a gRPC
server and its dependencies for what the HTTP source already does. Two things differ from OFREP: flagd hashes a
rollout with its own function, so a person's share is stable but may differ from the share OFREP gives; and a rule
that names a list attribute matches when any element does in Launchway, which flagd does not express (the toggle
rules that use it are best read over OFREP). Type checks are written into the definitions (strict equality, and guards that a value is text or a number before comparing), so flagd's JsonLogic does not coerce a text `"5"` into a number the way it would otherwise, as Launchway's rules never do. A toggle's attribute names may not contain a dot (JsonLogic reads one as a path); an old rule that has one is never true for flagd. A flag whose prerequisites, written inline, grow past a fixed size is served to flagd as its off value with a `launchwayUnsupported` note: read it over OFREP.

The code that points an SDK at Launchway, for each language (the page shows the same with your host):

```js
// Node
import { OpenFeature } from "@openfeature/server-sdk";
import { OFREPProvider } from "@openfeature/ofrep-provider";
await OpenFeature.setProviderAndWait(new OFREPProvider({
  baseUrl: "https://launchway.example.com",
  headers: [["Authorization", `Bearer ${process.env.LAUNCHWAY_KEY}`]],
}));
const on = await OpenFeature.getClient().getBooleanValue("checkout-v2", false, { targetingKey: "user-1" });
const rate = await OpenFeature.getClient().getNumberValue("config.rate_limit", 100); // a live setting
```

```go
// Go
provider := ofrep.NewProvider("https://launchway.example.com",
    ofrep.WithHeaderProvider(func() (string, string) { return "Authorization", "Bearer " + os.Getenv("LAUNCHWAY_KEY") }))
_ = openfeature.SetProviderAndWait(provider)
on, _ := openfeature.NewClient("my-app").BooleanValue(ctx, "checkout-v2", false, openfeature.NewEvaluationContext("user-1", nil))
```

Java, Python and .NET follow the same shape (the page's *Connect your app* panel has the code; the code there is a minimal example, and the Java provider takes its headers as a Guava `ImmutableMap<String, ImmutableList<String>>`). The provider
packages are the OpenFeature project's; their option names follow their own releases, so check a provider's
README if a name differs: what Launchway fixes is the address, the path and the `Authorization` header.

An application keeps serving when Launchway is down only as far as its SDK does: OFREP providers cache, and a
flagd provider holds the last definitions. Test the SDK you use with the control plane stopped.

## What is not here yet

- **No runner reaches a virtual machine, a host built from an image or a function.** They get a rendered file and a
  step template; delivery and drift detection for them wait for a host channel and a provider adapter.
- **Change records**: the hook exists; it is not wired to the change records of the Environment, so a change in a
  protected environment is in the history and the audit log but makes no change record.
- **flagd's gRPC sync** is not served (see above).
- **Owners above the Repository** (the Project, the Group, the installation) and an enforce mode are in the design and not built:
  a layer is owned by the application or its Repository.
- Cards for configuration drift and toggle changes at the application and Project level wait for the scope model of
  the Home cards.
