---
title: "Open an installation through Cloudflare"
level: how-to
status: exists
question: "What exactly do I set so that the public reaches my installation through Cloudflare, and nobody gets round it?"
---

# Open an installation through Cloudflare

**Question.** What exactly do I set so that the public reaches my installation through Cloudflare, and nobody gets round it?

**Up:** [Guides](index.md)

A request goes from the visitor to Cloudflare, then to your public port, through a gateway that passes TLS on unread, to the **edge proxy**, which takes it only with your own client certificate, then to the server. `edgeProxy` is off by default. In the steps, `launchway.example.com` stands for your public name, the host of `publicOrigin`.

**Two ways.** The numbered steps below are the edge proxy: Cloudflare proves to your installation that a request came through **your** zone. It needs a client certificate of your own uploaded at Cloudflare. If you cannot do that, the simpler way below works with a gateway alone and no change to the certificate settings, and leaves something open.

## The simpler way: a gateway that ends TLS

The request goes from the visitor to Cloudflare, to your gateway, which ends TLS with its own certificate for the public name (from a public authority), and then to the server, as the [installation guide](install-on-kubernetes.md) routes it. There are two hops that add to `X-Forwarded-For`, so name both, the gateway first:

```yaml
server:
  trustedProxies:
    - ["<pod network of the gateway>"]
    - ["<each of Cloudflare's networks, from deploy/chart/files/cloudflare-networks.txt>"]
```

Admit the public port from Cloudflare's networks only, do steps 4 (leaving out the two Authenticated Origin Pulls rows), 5 and 6, and add the rate rule below. Then check the forwarded addresses as [Behind a public proxy](../reference/configuration.md#behind-a-public-proxy) says, with a made-up header too.

**What this leaves open.**

- **Anybody with a Cloudflare account can reach your gateway without passing your zone.** They point a name or a program of their own at your address; it arrives from Cloudflare's networks, and your firewall cannot tell it from yours. Your zone's firewall, rate rules and bot settings do not apply to it. The server's own sign-in, permissions and limits still do.
- The certificate Cloudflare shares among all its customers (the ordinary Authenticated Origin Pulls) does not close this: it proves Cloudflare, not your account.
- A caller on that road writes part of `X-Forwarded-For` themselves. The check with a made-up header shows that the server still reads their real address; do it again when the gateway or its rules change.
- Slow and unfinished requests reach the gateway and the server: the gateway's own limits are what stands before the server's.

## 1. Make your own client certificate

Cloudflare shows this certificate when it calls you. Make your own authority: the certificate Cloudflare shares among all its customers proves only that a request came from Cloudflare, not from your account, and the edge proxy refuses it. Keep `authority.key` off the servers.

```sh
openssl req -x509 -newkey rsa:4096 -nodes -sha256 -days 1826 -subj "/CN=launchway.example.com authority" \
  -keyout authority.key -out authority.crt
openssl req -new -newkey rsa:4096 -nodes -subj "/CN=launchway.example.com" -keyout client.key -out client.csr
printf 'basicConstraints=CA:FALSE\nextendedKeyUsage=clientAuth\nsubjectAltName=DNS:launchway.example.com\n' >client.ext
openssl x509 -req -sha256 -days 730 -in client.csr -CA authority.crt -CAkey authority.key -CAcreateserial \
  -extfile client.ext -out client.crt
```

The `subjectAltName` must be your public name (or `edgeProxy.clientName`): a certificate without it is refused.

## 2. Install the edge proxy

Build the image with `make edge-image` (`deploy/images/edge`), scan it, push it to your registry and name it by digest; do the same whenever a digest in its file moves or your scanner names a fix. Make two Secrets in the installation's namespace: `launchway-edge-tls`, a TLS Secret with the certificate shown for your public name (from a public authority, or a Cloudflare Origin CA certificate), and `launchway-edge-clients`, with `authority.crt` as `ca.crt`:

```sh
kubectl -n <namespace> create secret tls launchway-edge-tls --cert=server.crt --key=server.key
kubectl -n <namespace> create secret generic launchway-edge-clients --from-file=ca.crt=authority.crt
```

```yaml
server:
  # The one proxy whose X-Forwarded-For is believed: the edge proxy's network, and the gateway's for other names it serves.
  # Never name Cloudflare's networks here.
  trustedProxies: [["<pod network of the edge proxy>"]]
edgeProxy:
  enabled: true
  image: registry.example.com/launchway/edge@sha256:<digest>
  serverCertificate: {name: launchway-edge-tls}
  clientAuthority: {name: launchway-edge-clients}
  from: [{namespace: <namespace of the gateway>}]
  tlsRoute:
    parentRefs: [{name: <gateway>, namespace: <namespace of the gateway>, sectionName: <passthrough listener>}]
```

Give the gateway a listener in TLS passthrough mode for the public name **alone**, and give no `HTTPRoute` or Ingress for that name, or requests go round the proxy: the chart refuses `ingress.enabled` and `gateway.enabled` beside `edgeProxy.enabled`.

**Behind Cilium's own gateway** its traffic does not carry a namespace: it has the identity `ingress`. With `global.networkPolicy.provider: cilium`, name it as the caller:

```yaml
edgeProxy:
  from: [{entity: ingress}]
```

The refused lines of the proxy's log then show the gateway's address, not the caller's.

This proxy was proven on a test cluster with its own Service taking the connections, not through a real gateway's passthrough listener: check yours with both requests of *Check it* below.

The chart renders no edge proxy without the network policy (`global.networkPolicy.enabled`), without `edgeProxy.from` (unless the proxy holds the public port itself), and without `server.trustedProxies`. It also refuses a trusted network that holds any of Cloudflare's addresses. A port in `publicOrigin` is not part of the public name: the client certificate carries the name alone.

The proxy is sized for a pod of 1.5 GiB (`edgeProxy.resources`, `edgeProxy.maxHeapBytes`): close to that it ends the requests that hold the most memory and takes no new ones, rather than being killed. If you lower the limit, lower `maxHeapBytes` with it.

**Its log.** `kubectl logs` of the proxy's pods has one line for each connection refused at TLS (the caller's address and why) and one for each request answered 400 or more (the forwarded address, method, path without its query, status). No header, query or body is written.

## 3. Let only Cloudflare's networks reach the public port

- **A firewall or gateway holds the public port.** Admit the port from the networks in `deploy/chart/files/cloudflare-networks.txt` only. A firewall that reads lists from an address (a URL table) can read `https://www.cloudflare.com/ips-v4/` and `https://www.cloudflare.com/ips-v6/` itself.
- **The edge proxy holds the public port.** Set `edgeProxy.publicService.enabled: true`: it becomes a LoadBalancer Service that takes connections from the networks of that file only.

The file is the one list in the repository; `scripts/ci/cloudflare-networks.sh --check` says when it differs from what Cloudflare publishes, and without `--check` the script writes the new one.

## 4. Set these in Cloudflare

| Where | Setting | Value |
|---|---|---|
| DNS | The record of the public name | **Proxied** |
| SSL/TLS, Overview | Encryption mode | **Full (strict)** |
| SSL/TLS, Edge Certificates | Always Use HTTPS; Minimum TLS Version | On; TLS 1.2 |
| SSL/TLS, Origin Server, Authenticated Origin Pulls, **Per-hostname** | Upload certificate | `client.crt` and `client.key` |
| Same place | Associate and enable the hostname | the public name |
| Caching, Cache Rules | Rule for the public name | **Bypass cache** |
| Security, Bots | Bot Fight Mode (it is for the whole zone and cannot be skipped for one name) | **Off** |
| Security and Rules | Challenges, JavaScript detections, Browser Integrity Check, for the public name | **Off** |
| Speed | Rocket Loader | **Off** |
| Scrape Shield | Email Address Obfuscation | **Off** |
| Analytics, Web Analytics | Automatic script injection | **Off** |
| Rules, Transform Rules, Managed Transforms | Remove visitor IP headers | **Off** (the server reads `X-Forwarded-For`) |
| Zero Trust, Access | An application covering the public name | **None** |

Programs call this address (Git, the command line, Stations): none of them can answer a challenge or run an injected script. A managed firewall rule may refuse a push or an upload by its content; if one does, the firewall's event log names the rule, and you skip that rule for that path only.

**Delete `client.key`**: once Cloudflare holds it, no copy is needed. Make a new one when you renew.

**A rate rule for sign-in.** Under *Security, WAF, Rate limiting rules*, make one for `(http.host eq "launchway.example.com" and starts_with(http.request.uri.path, "/v1/access/"))`, counted by address, action *Block*. Twenty requests in ten seconds is a start; raise it if many people come from one address. The server slows attempts itself; this rule stops a flood before it reaches you.

**Another port.** If port 443 of your public address is taken, visitors still use 443: under *Rules, Origin Rules*, make a rule for the public name that sets *Destination Port* to your port, and admit that port from Cloudflare's networks only. `publicOrigin` stays without a port.

## 5. Give programs the public address

A Station clones from the address stored in the pipeline, and that address must be the one the server writes from `git.publicURL`. When you change the public name, a Station outside your network cannot clone until you have done both:

1. Set `git.publicURL` to the public address (`https://launchway.example.com/git`) and upgrade the installation.
2. Change the repository address of **each** linked pipeline to the new address of its repository. A pipeline left with the old address counts as unlinked.

A push through the proxy is one request, so Cloudflare's size limit applies to it: 100 MB on the small plans.

## 6. Check it

1. From outside, `curl https://launchway.example.com/v1/health` answers. This is the request **with** the certificate: Cloudflare shows it.
2. The request **without** the certificate: from a machine that can reach the edge proxy's address directly, `curl --resolve launchway.example.com:443:<address> https://launchway.example.com/v1/health` **fails** during the TLS handshake. Run it where the port is reachable: a firewall that blocks you looks like success too, so first see that the connection opens (`curl -v` shows `Connected to` before it fails).
3. Sign in as the operator from outside your network, open *Your account*, *Account details*, and press **Check the forwarded addresses**.
4. Clone and push over HTTPS.

## What to expect

- Cloudflare limits one request to 100 MB on its Free and Pro plans (200 MB on Business) and a Git push is one request: push something larger from inside. The same limit holds for the container registry, where a client sends each layer of an image in one request: a layer over 100 MB cannot be pushed through Cloudflare on those plans. Push it from inside your network, to the server's own address ([Using the registry](registry.md)). An answer must begin within 125 seconds.
- Git over SSH does not pass the proxy.
- The edge proxy holds no request body: each is passed on as it arrives, and the server ends one that is too large, too slow or never finishes. Git speaks HTTP/1.1 to it. With the proxy as the public port itself its buffers are larger and it takes fewer connections (`edgeProxy.socketBuffer`, `edgeProxy.maxConnections`).

## Renew the certificates

- **The certificate for the public name:** replace the Secret. The proxy takes it up with no restart, and requests under way go on. Neither the server nor the proxy warns you before this certificate ends: have your certificate issuer or your monitoring do it (`openssl s_client` shows the date).
- **The client certificate:** put the old and the new authority in one `ca.crt`, upload the new certificate at Cloudflare and associate the name with it, then remove the old authority. Cloudflare can send a notice 30 and 14 days before the certificate ends; turn it on.
- **An upgrade of the proxy:** a pod that is to stop goes on serving what it carries for `edgeProxy.drainSeconds` (120). A push longer than that is cut and must be run again.
