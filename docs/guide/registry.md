---
title: "Using the registry"
level: how-to
status: in-development
question: "How do I push a container image or a Helm chart to the server's registry and pull it again?"
---

# Using the registry

The server serves a container registry at `/v2/`, on the same address as the API. An image or chart is named `<server>/<organization>/<repository>`, and docker, podman, crane and helm use it as they use any registry.

::: warning Limits of this version
- **Rights are Organization-wide.** `registry.read` pulls every repository of the Organization, `registry.push` pushes to every one, and `registry.delete` deletes from every one. They cannot be given for one Project or one repository yet.
- **No anonymous pull**, public repositories included.
- Sign-in is an access token sent as the password on each request. There is no token endpoint, catalog or referrers list, so a client or signing tool that needs one of them cannot use the registry yet.
- The first push makes the repository, in the default Project, visible to the Organization.
- Behind Cloudflare's Free and Pro plans one request holds at most 100 MB, and a client sends each layer of an image in one request: **a layer over 100 MB cannot be pushed through Cloudflare.** Push from inside your network, to the server's own address over HTTPS; [Open an installation through Cloudflare](cloudflare.md) says how the two addresses stand side by side.
- A manifest being pushed takes memory on the server, which is bounded: with many large ones at once the server answers 429 and the client tries again. One credential has at most half of that memory of its Organization.
- No retention, scanning, web pages or package formats other than OCI.

The [container registry design](../architecture/registry/index.md#the-first-slice-as-built) lists each part of what is built.
:::

## Before you start

- An access token of an account that holds `registry.push` to push, or `registry.read` to pull.
- The server reached over HTTPS with a certificate your client trusts. A sign-in sent over plain HTTP is refused. Behind a proxy that ends TLS, the operator names the proxy with `-trusted-proxies`, so the server reads the protocol the proxy forwards.

## Push and pull an image

Keep the token in a file that only you can read. The user name may be any text; `token` is used here.

```sh
docker login --username token --password-stdin registry.example.com < token-file
docker tag my-app:latest registry.example.com/acme/my-app:v1
docker push registry.example.com/acme/my-app:v1
docker pull registry.example.com/acme/my-app:v1
```

`podman` takes the same commands.

## Push and pull a Helm chart

```sh
helm registry login --username token --password-stdin registry.example.com < token-file
helm package my-chart
helm push my-chart-1.0.0.tgz oci://registry.example.com/acme/charts
helm pull oci://registry.example.com/acme/charts/my-chart --version 1.0.0
```

## See and delete what is there

The API, the command line and MCP list repositories, their tags and their manifests with sizes and who pushed each when, and delete a manifest or a repository. Deleting a repository asks for its name and a passkey used in the last five minutes, and cannot be undone.
