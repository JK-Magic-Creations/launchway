---
title: "Guides"
level: how-to
status: exists
question: "How do I do one task with Launchway, step by step?"
---

# Guides

A guide walks through one task from start to finish: the goal, what you need first, numbered steps with a real file or command, what you should see, and what can go wrong.

Most of the product's tasks belong to parts that are planned. Their guides are written now, in the future tense and marked **Planned**, because the product is built to match them: each one is the worked example its part is designed against. A planned guide never describes working software.

## Run the platform

| Guide | Task | Status |
|---|---|---|
| [Run the server](../reference/run-the-server.md) | Prepare PostgreSQL and the secrets, run the migrations and start the server on Kubernetes. | Built |
| [Install on Kubernetes](install-on-kubernetes.md) | Install the server, its Git role and a Station with the Helm chart: four database logins, the migrate hook, traffic rules, and TLS on the public address. | Building |
| [Back up and restore](backup-and-restore.md) | Keep an encrypted nightly backup of the database and the blob store, prove it can be read with a weekly restore drill, and restore a set. | Built |
| [Open an installation through Cloudflare](cloudflare.md) | Let the public reach an installation through Cloudflare, with your own client certificate, the edge proxy and the settings on both sides. | Built |

## Use the platform from a terminal

| Guide | Task | Status |
|---|---|---|
| [Using the command line](command-line.md) | Build the `launchway` program, sign in with a token, list the commands of a server, run one and read its answer in a table, JSON or YAML. | Built |

## Build and deliver

| Guide | Task | Status |
|---|---|---|
| [Using pipelines](pipelines.md) | Connect a Station, add a pipeline that clones, runs a script in a container image and uploads the result, then watch, approve and re-run it. | Planned |
| [Using the shared library](library.md) | Write a template with typed inputs, publish it by tag, pin it from a pipeline and take an upgrade. | Planned |
| [Using Git hosting](git-hosting.md) | Create or connect a repository, push, open a pull request, review and merge. | Planned |
| [Run a Station](run-a-station.md) | Join the Station program to a pool, run it on your machine, rotate its key and stop it. It runs no work yet. | Building |
| [Using the registry](registry.md) | Push and pull container images and Helm charts with standard clients. | Building |
| [Invite and remove members](manage-members.md) | Let a person into your Organization by a link, give roles, and shut someone out at once. | Building |
| [Connect an identity provider](connect-an-identity-provider.md) | Let members sign in through your own OpenID Connect provider, with Authentik as the example. | Building |
| [Roll out an image to a fleet](fleet-rollout.md) | Build an image-based operating system image, boot-test it and roll it out to six servers, canary first, then roll back. | Planned |

## Manage devices

| Guide | Task | Status |
|---|---|---|
| [Set up devices for a small office](small-office-devices.md) | Apply the small medical office profile, enroll laptops and phones, override one control with a reason, handle a lost laptop and export evidence. | Planned |

## Read in this order

Start with [Using pipelines](pipelines.md): it is the first ability the platform delivers. Then [Using the shared library](library.md), which reuses the same pipeline file. [Using Git hosting](git-hosting.md) is independent: a pipeline works with a repository on the platform or on an outside Git host.

Each guide links up to the concepts page of its part and down to its design pages. The words used here (Flight, Station, Clearance, Launch) are defined in the [glossary](../glossary.md).
