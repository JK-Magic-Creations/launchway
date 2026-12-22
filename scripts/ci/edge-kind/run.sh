#!/bin/sh
# The edge proxy in a real cluster (kind): the chart's own objects in front of a stand-in server, with its network policies.
# No certificate, another authority (as another customer's certificate from the same public proxy would be) and an expired one
# are refused and ours is taken; only the named namespace reaches the proxy; and the certificate and the authority are changed
# while a push is under way, with no restart and no dropped push. Needs docker, kind, kubectl, helm and openssl. It makes a
# cluster of its own with a kubeconfig of its own, and deletes it.
set -eu

here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../../.." && pwd)
cluster=${CLUSTER:-launchway-edge-test}
backend=${BACKEND_IMAGE:-docker.io/library/node:26.15.0-bookworm@sha256:b355f0cc26c413eda7a4e04be3d14a992b5aa37ee2a5d772f626f01f77c47255}
work=$(mktemp -d)
export KUBECONFIG="$work/kubeconfig"
cleanup() {
	[ -n "${KEEP:-}" ] || { kind delete cluster --name "$cluster" >/dev/null 2>&1 || true; rm -rf "$work"; }
}
trap cleanup EXIT INT TERM
say() { printf 'edge-kind: %s\n' "$*"; }
die() { say "FAIL $*"; exit 1; }

kind create cluster --name "$cluster" ${KIND_IMAGE:+--image "$KIND_IMAGE"} --wait 120s >/dev/null
docker update --memory 6g --memory-swap 6g "$cluster-control-plane" >/dev/null
node="$cluster-control-plane"

# load NAME: puts the local image NAME into the node and names it by the digest the node holds it under, as the chart asks.
load() {
	docker save "$1" | docker exec -i "$node" ctr -n k8s.io images import - >/dev/null
	digest=$(docker exec "$node" ctr -n k8s.io images ls "name==docker.io/library/$1" | awk 'NR==2{print $3}')
	docker exec "$node" ctr -n k8s.io images tag "docker.io/library/$1" "docker.io/library/${1%:*}@$digest" >/dev/null
	printf 'docker.io/library/%s@%s' "${1%:*}" "$digest"
}
docker build -q -f "$root/deploy/images/edge/Containerfile" -t launchway-edge:test "$work" >/dev/null
docker image inspect launchway-backend:test >/dev/null 2>&1 || { docker pull -q "$backend" >/dev/null && docker tag "$backend" launchway-backend:test; }
edge_image=$(load launchway-edge:test)
backend_image=$(load launchway-backend:test)

# The certificates: ours (the authority we upload a client certificate of), another's, and the server's.
pki="$work/pki"
mkdir -p "$pki"
cd "$pki"
request() { openssl req -newkey ec -pkeyopt ec_paramgen_curve:P-256 -nodes "$@" 2>/dev/null; }
authority() { request -x509 -keyout "$1.key" -out "$1.crt" -days 30 -subj "/CN=$2"; }
client() { # name authority validity
	request -keyout "$1.key" -out "$1.csr" -subj "/CN=$1"
	printf 'basicConstraints=CA:FALSE\nextendedKeyUsage=clientAuth\n' >ext
	# shellcheck disable=SC2086
	openssl x509 -req -in "$1.csr" -CA "$2.crt" -CAkey "$2.key" -CAcreateserial -out "$1.crt" -extfile ext $3 2>/dev/null
}
server() {
	request -x509 -keyout "$1.key" -out "$1.crt" -days 30 -subj /CN=launchway.example.com \
		-addext subjectAltName=DNS:launchway.example.com
}
authority ours ours
authority ours2 ours-next
authority other origin-pull.cloudflare.net
client good ours "-days 10"
client good2 ours2 "-days 10"
client stranger other "-days 10"
client expired ours "-not_before 20200101000000Z -not_after 20200102000000Z"
server server
server server2
cat server.crt server2.crt >servers.crt

kubectl create namespace launchway >/dev/null
kubectl create namespace gateways >/dev/null
kubectl create namespace elsewhere >/dev/null
k() { kubectl -n launchway "$@"; }
k create secret tls edge-tls --cert=server.crt --key=server.key >/dev/null
k create secret generic edge-clients --from-file=ca.crt=ours.crt >/dev/null

cat >"$work/values.yaml" <<VALUES
edgeProxy:
  enabled: true
  image: $edge_image
  serverCertificate: {name: edge-tls}
  clientAuthority: {name: edge-clients}
  from: [{namespace: gateways}]
VALUES
helm template lw "$root/deploy/chart" --namespace launchway -f "$root/deploy/chart-tests/ci/minimal.yaml" -f "$work/values.yaml" \
	-s templates/edge-proxy.yaml -s templates/networkpolicy.yaml >"$work/render.yaml"
k apply -f "$work/render.yaml" >/dev/null

k create configmap backend --from-file=backend.py="$here/backend.py" >/dev/null
k apply -f - >/dev/null <<POD
apiVersion: v1
kind: Pod
metadata:
  name: backend
  labels: {app.kubernetes.io/name: launchway, app.kubernetes.io/instance: lw, app.kubernetes.io/component: server}
spec:
  containers:
    - name: backend
      image: $backend_image
      command: [sh, -c]
      args: ["git init -q --bare /srv/repo.git && git -C /srv/repo.git config http.receivepack true && printf '#!/bin/sh\nsleep 150\n' >/srv/repo.git/hooks/pre-receive && chmod +x /srv/repo.git/hooks/pre-receive && exec python3 -I /opt/backend.py"]
      ports: [{name: http, containerPort: 8080}]
      readinessProbe: {tcpSocket: {port: 8080}}
      volumeMounts: [{name: code, mountPath: /opt}]
  volumes: [{name: code, configMap: {name: backend}}]
---
apiVersion: v1
kind: Service
metadata: {name: lw-launchway-server}
spec:
  selector: {app.kubernetes.io/name: launchway, app.kubernetes.io/instance: lw, app.kubernetes.io/component: server}
  ports: [{port: 80, targetPort: http}]
POD
for ns in gateways elsewhere; do
	kubectl -n "$ns" run client --image="$backend_image" --restart=Never --command -- sleep 3600 >/dev/null
done
k rollout status deployment/lw-launchway-edge --timeout=180s >/dev/null
k wait pod/backend --for=condition=Ready --timeout=120s >/dev/null
for ns in gateways elsewhere; do
	kubectl -n "$ns" wait pod/client --for=condition=Ready --timeout=120s >/dev/null
	kubectl -n "$ns" cp "$pki" client:/tmp/pki
done
pods=$(k get pods -l app.kubernetes.io/component=edge -o name | sort)
[ "$(printf '%s\n' "$pods" | wc -l)" = 2 ] || die "two replicas"
ip=$(k get service lw-launchway-edge -o jsonpath='{.spec.clusterIP}')

# ask NAMESPACE CLIENT SERVERCERT: the status of GET / through the proxy, or "refused".
ask() {
	cert=""
	[ "$2" = none ] || cert="--cert /tmp/pki/$2.crt --key /tmp/pki/$2.key"
	kubectl -n "$1" exec client -- sh -c "curl -s -o /dev/null -w '%{http_code}' --max-time 10 --cacert /tmp/pki/$3.crt $cert \
		--resolve launchway.example.com:443:$ip https://launchway.example.com/ || echo refused" | sed 's/.*refused/refused/'
}
expect() { # what namespace client servercert wanted
	got=$(ask "$2" "$3" "$4")
	[ "$got" = "$5" ] || die "$1: $got, not $5"
	say "ok $1: $got"
}
expect "no certificate" gateways none server refused
expect "another authority" gateways stranger server refused
expect "an expired certificate" gateways expired server refused
expect "our certificate" gateways good server 200
expect "our certificate, from a namespace not named" elsewhere good server refused
kubectl -n gateways exec client -- sh -c "curl -s --max-time 5 http://$ip:8089/ready" && die "the readiness port is served by the Service"
for pod in $pods; do
	address=$(k get "$pod" -o jsonpath='{.status.podIP}')
	for port in 8089 9901; do
		kubectl -n gateways exec client -- sh -c "curl -s --max-time 5 http://$address:$port/ready" && die "port $port of $pod is reachable"
	done
done
say "ok neither the readiness port nor an admin port is reachable"

# A push that is under way while the certificate and the authority change.
kubectl -n gateways exec client -- sh -c "
	cd /tmp && git init -q work && cd work && head -c 20000000 /dev/urandom >blob && git add blob &&
	git -c user.name=t -c user.email=t@example.com commit -qm one &&
	cat /tmp/pki/servers.crt >/tmp/pki/trust.crt &&
	git config http.sslCAInfo /tmp/pki/trust.crt && git config http.sslCert /tmp/pki/good.crt && git config http.sslKey /tmp/pki/good.key &&
	git config http.curloptResolve launchway.example.com:443:$ip &&
	(git push -q https://launchway.example.com/repo.git HEAD:refs/heads/main >/tmp/push.log 2>&1; echo \$? >/tmp/push.exit) >/dev/null 2>&1 &
"
sleep 10
cat ours.crt ours2.crt >both.crt
k create secret tls edge-tls --cert=server2.crt --key=server2.key --dry-run=client -o yaml | k apply -f - >/dev/null 2>&1
k create secret generic edge-clients --from-file=ca.crt=both.crt --dry-run=client -o yaml | k apply -f - >/dev/null 2>&1
until_is() { # what client servercert wanted
	for _ in $(seq 1 60); do
		# A connection may reach either replica: ask several times over.
		all=yes
		for _ in 1 2 3 4 5 6; do [ "$(ask gateways "$2" "$3")" = "$4" ] || all=no; done
		[ $all = yes ] && { say "ok $1"; return; }
		sleep 3
	done
	die "$1 did not come about"
}
until_is "the new server certificate and the next authority are taken up" good2 server2 200
expect "the old client certificate while both authorities are named" gateways good server2 200
under_way=$(kubectl -n gateways exec client -- sh -c 'test -e /tmp/push.exit && echo no || echo yes')
[ "$under_way" = yes ] || die "the push ended before the certificates had changed: it proves nothing"
k create secret generic edge-clients --from-file=ca.crt=ours2.crt --dry-run=client -o yaml | k apply -f - >/dev/null 2>&1
until_is "the old authority is dropped" good server2 refused
for _ in $(seq 1 80); do
	kubectl -n gateways exec client -- test -e /tmp/push.exit && break
	sleep 3
done
status=$(kubectl -n gateways exec client -- cat /tmp/push.exit)
[ "$status" = 0 ] || die "the push failed: $(kubectl -n gateways exec client -- cat /tmp/push.log)"
k exec backend -- git -C /srv/repo.git rev-parse --verify -q refs/heads/main >/dev/null || die "the push is not in the repository"
say "ok the push under way over the change finished"
[ "$(k get pods -l app.kubernetes.io/component=edge -o name | sort)" = "$pods" ] || die "a proxy pod was replaced"
restarts=$(k get pods -l app.kubernetes.io/component=edge -o jsonpath='{.items[*].status.containerStatuses[0].restartCount}')
[ "$restarts" = "0 0" ] || die "a proxy restarted: $restarts"
say "passed: no pod was replaced or restarted"
