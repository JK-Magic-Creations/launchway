---
title: "Open an installation through Cloudflare"
level: how-to
status: exists
question: "What exactly do I set so that the public reaches my installation through Cloudflare, and nobody gets round it?"
---

# Open an installation through Cloudflare

**Question.** What exactly do I set so that the public reaches my installation through Cloudflare, and nobody gets round it?

**Up:** [Guides](index.md)

A request goes from the visitor to Cloudflare, then to your public port, through a gateway that passes TLS on unread, to the **edge proxy**, which takes it only with your own client certificate, then to the server. An installation without such a proxy in front needs none of this: `edgeProxy` is off by default. In the steps, `launchway.example.com` stands for your public name, the host of `publicOrigin`.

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

Build the image of `deploy/images/edge`, scan it, push it to your registry and name it by digest. Make two Secrets in the installation's namespace: `launchway-edge-tls`, a TLS Secret with the certificate shown for your public name (from a public authority, or a Cloudflare Origin CA certificate), and `launchway-edge-clients`, with `authority.crt` as `ca.crt`.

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

Give the gateway a listener in TLS passthrough mode for the public name **alone**, and give no `HTTPRoute` or Ingress for that name, or requests go round the proxy.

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

## 5. Check it

1. From outside, `curl https://launchway.example.com/v1/health` answers.
2. From a machine that can reach the edge proxy's address directly, `curl --resolve launchway.example.com:443:<address> https://launchway.example.com/v1/health` **fails** during the TLS handshake.
3. Sign in as the operator from outside your network, open *Your account*, *Account details*, and press **Check the forwarded addresses**.
4. Clone and push over HTTPS.

## What to expect

- Cloudflare limits one request to 100 MB on its Free and Pro plans (200 MB on Business) and a Git push is one request: push something larger from inside. An answer must begin within 125 seconds.
- Git over SSH does not pass the proxy.
- A request body is read whole at the edge proxy before the server sees it, up to 1 MiB (8 MiB for a commit made through the API). Git pushes and uploads by Stations are passed on as they arrive.

## Renew the certificates

- **The certificate for the public name:** replace the Secret. The proxy takes it up with no restart, and requests under way go on.
- **The client certificate:** put the old and the new authority in one `ca.crt`, upload the new certificate at Cloudflare and associate the name with it, then remove the old authority. Cloudflare can send a notice 30 and 14 days before the certificate ends; turn it on.
- **An upgrade of the proxy:** a pod that is to stop goes on serving what it carries for `edgeProxy.drainSeconds` (120). A push longer than that is cut and must be run again.
