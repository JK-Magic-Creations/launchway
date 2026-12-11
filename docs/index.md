---
layout: home
hero:
  name: Launchway
  text: One platform for Git hosting, pipelines and delivery
  tagline: "This is an early rebuild. Nothing here is usable yet."
  image:
    src: /logo.svg
    alt: Launchway
  actions:
    - theme: brand
      text: What exists today
      link: /status
    - theme: alt
      text: Roadmap
      link: /roadmap/
    - theme: alt
      text: Principles
      link: /principles
features:
  - title: One platform
    details: Git hosting, pipelines, shared libraries and templates, modules and extensions, and artifact and container storage, in one product.
  - title: Yours to run
    details: Self-hosted on Kubernetes, or used as a service. Every feature is free to everyone. The paid part is support.
  - title: Honest about its state
    details: The status page says exactly which parts are merged, which are in review and which are only planned. Nothing is described as built before it is.
---

## What Launchway is

Launchway is one platform for Git hosting, pipelines, shared libraries and templates, modules and extensions, and artifact and container storage. You can run it yourself on Kubernetes or use it as a service. Every feature is free to everyone, and the project earns its keep from paid support.

## Where it stands

<div class="early-box">

**This is an early rebuild. Nothing here is usable yet.**

What exists is the foundation: quality gates, a data layer on PostgreSQL, and a small amount of the core that other parts will stand on. There is no Git hosting, no pipeline, no web interface and nothing to install. The [status page](status.md) lists every part and where it is.

</div>

An earlier version of Launchway had many of the features on the [roadmap](roadmap/index.md). The rule of the rebuild is that none of them is lost: each is rebuilt on the new foundation, better, before the rebuild is called complete. Until a feature is built here, this site does not say that it is.

## Where to go next

- [Status](status.md): every part, and whether it is merged, in review or planned.
- [Principles](principles.md): the rules the design follows.
- [Architecture](architecture.md): the kernel, modules, extensions and cells.
- [Roadmap](roadmap/index.md): what you will be able to do, stage by stage.
- [Development](development.md): how to build and check the repository.
- [Contributing](contributing.md) and [Security policy](security.md).
