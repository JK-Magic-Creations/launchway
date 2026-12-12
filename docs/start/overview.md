# What Launchway is

<Status s="built" />

Launchway is meant to be one platform for Git hosting, pipelines, shared libraries and templates, modules and extensions, and artifact and container storage. The aim is that you can self-host it on Kubernetes or use it as a service. Every feature will be free to everyone, and the paid part is support. Only the foundation exists today.

**This is an early rebuild. Nothing here is usable yet.** There is no Git hosting, no pipeline and no sign-in page, and there is nothing to install. What exists is the foundation: the checks that keep the code honest, the data layer, and the first parts of the kernel. The [status page](status.md) lists every part and where it is.

## What this site covers

This site describes what exists in the repository and what is being built now. It does not describe anything further away. When a part lands, its page is added, and the [roadmap](../roadmap.md) grows with it.

- [Status](status.md): every part, and whether it is built, in review or only designed.
- [Principles](principles.md): the few rules that the existing code already demonstrates.
- [Learn](../learn/index.md): how the parts work, with diagrams.
- [Reference](../reference/index.md): the gates, the data conventions and the interfaces of the parts, generated from the code where possible.
- [Development](../development/index.md) and [contributing](../contributing/index.md).

## The earlier version

An earlier version of Launchway had many more features. They are being rebuilt on this foundation, better, and none is meant to be lost. This site says a feature is built only when it is built here.

## The shape of the code

```mermaid
%% alt: Three layers: commands use modules, modules use the kernel, and the kernel uses PostgreSQL. Nothing uses a command, and a module never uses another module.
flowchart TB
  C["Commands<br/>programs that start the kernel with its modules"] --> M["Modules<br/>one folder per feature"]
  M --> K["Kernel<br/>the few things every feature needs"]
  K --> P[("PostgreSQL")]
```

There is one command today, a placeholder that prints a line and exits, and there are no modules yet. [How the kernel fits together](../learn/architecture.md) explains the rest.
