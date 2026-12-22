#!/bin/sh
# The edge proxy in a real cluster (kind): the chart's own objects in front of a stand-in server, with its network policies.
# No certificate, another authority (as another customer's certificate from the same public proxy would be) and an expired one
# are refused and ours is taken, as are certificates without our name even when their authority is trusted by mistake; only the
# named namespace or networks reach the proxy, and only the proxy reaches the server; a forwarded address is passed on as the
# proxy in front wrote it; a body over the limit is refused outside the streamed paths; and the certificate and the authority
# are changed, a proxy pod is killed and the proxies are replaced while pushes are under way. Needs docker, kind, kubectl, helm and openssl. It makes a
# cluster of its own with a kubeconfig of its own, and deletes it.
set -eu

here=$(cd "$(dirname "$0")" && pwd)
root=$(cd "$here/../../.." && pwd)
cluster=${CLUSTER:-launchway-edge-test}
backend=${BACKEND_IMAGE:-docker.io/library/node:26.15.0-bookworm@sha256:b355f0cc26c413eda7a4e04be3d14a992b5aa37ee2a5d772f626f01f77c47255}
work=$(mktemp -d)
export KUBECONFIG="$work/kubeconfig"
cleanup() {
	[ -z "${KEEP:-}" ] || return 0
	kind delete cluster --name "$cluster" >/dev/null 2>&1 || say "the cluster $cluster was not deleted: delete it by hand"
	rm -rf "$work"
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
client() { # name authority name-in-the-certificate validity-arguments...
	name=$1 issuer=$2
	request -keyout "$name.key" -out "$name.csr" -subj "/CN=$name"
	printf 'basicConstraints=CA:FALSE\nextendedKeyUsage=clientAuth\nsubjectAltName=DNS:%s\n' "$3" >ext
	shift 3
	openssl x509 -req -in "$name.csr" -CA "$issuer.crt" -CAkey "$issuer.key" -CAcreateserial -out "$name.crt" -extfile ext "$@" 2>/dev/null
}
server() {
	request -x509 -keyout "$1.key" -out "$1.crt" -days 30 -subj /CN=launchway.example.com \
		-addext subjectAltName=DNS:launchway.example.com
}
authority ours ours
authority ours2 ours-next
authority other origin-pull.cloudflare.net
ours=launchway.example.com
client good ours "$ours" -days 10
client good2 ours2 "$ours" -days 10
client stranger other "$ours" -days 10
client shared other origin-pull.cloudflare.net -days 10
client unnamed ours another.example.com -days 10
client expired ours "$ours" -not_before 20200101000000Z -not_after 20200102000000Z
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
  drainSeconds: 200
git:
  enabled: true
  publicURL: https://launchway.example.com
images:
  git: registry.internal.example/launchway/git:v0.1.0@sha256:5555555555555555555555555555555555555555555555555555555555555555
VALUES
helm template lw "$root/deploy/chart" --namespace launchway -f "$root/deploy/chart-tests/ci/minimal.yaml" -f "$work/values.yaml" \
	-s templates/edge-proxy.yaml -s templates/networkpolicy.yaml >"$work/render.yaml"
k apply -f "$work/render.yaml" >/dev/null

k create configmap backend --from-file=backend.py="$root/deploy/chart-tests/edge-kind/backend.py" >/dev/null
# stand_in NAME COMPONENT PORT: a stand-in pod and Service for a part of the installation, listening where the chart has it.
stand_in() {
	k apply -f - >/dev/null <<POD
apiVersion: v1
kind: Pod
metadata:
  name: $1
  labels: {app.kubernetes.io/name: launchway, app.kubernetes.io/instance: lw, app.kubernetes.io/component: $2}
spec:
  containers:
    - name: backend
      image: $backend_image
      command: [sh, -c]
      args: ["git init -q --bare /srv/repo.git && git -C /srv/repo.git config http.receivepack true && printf '#!/bin/sh\nread -r _ _ ref\ncase \$ref in */main) sleep 270 ;; *) sleep 150 ;; esac\n' >/srv/repo.git/hooks/pre-receive && chmod +x /srv/repo.git/hooks/pre-receive && exec python3 -I /opt/backend.py $3"]
      ports: [{name: http, containerPort: $3}]
      readinessProbe: {tcpSocket: {port: $3}}
      volumeMounts: [{name: code, mountPath: /opt}]
  volumes: [{name: code, configMap: {name: backend}}]
---
apiVersion: v1
kind: Service
metadata: {name: lw-launchway-$2}
spec:
  selector: {app.kubernetes.io/name: launchway, app.kubernetes.io/instance: lw, app.kubernetes.io/component: $2}
  ports: [{port: 80, targetPort: http}]
POD
}
stand_in backend server 8080
stand_in gitbackend git 8082
for ns in gateways elsewhere; do
	kubectl -n "$ns" run client --image="$backend_image" --restart=Never --command -- sh -c "mkdir -p /proof && sleep 3600" >/dev/null
done
k rollout status deployment/lw-launchway-edge --timeout=180s >/dev/null
k wait pod/backend pod/gitbackend --for=condition=Ready --timeout=120s >/dev/null
for ns in gateways elsewhere; do
	kubectl -n "$ns" wait pod/client --for=condition=Ready --timeout=120s >/dev/null
	kubectl -n "$ns" cp "$pki" client:/proof/pki
done
pods=$(k get pods -l app.kubernetes.io/component=edge -o name | sort)
[ "$(printf '%s\n' "$pods" | wc -l)" = 2 ] || die "two replicas"
ip=$(k get service lw-launchway-edge -o jsonpath='{.spec.clusterIP}')

# ask NAMESPACE CLIENT SERVERCERT: the status of GET / through the proxy, or "refused".
ask() {
	cert=""
	[ "$2" = none ] || cert="--cert /proof/pki/$2.crt --key /proof/pki/$2.key"
	kubectl -n "$1" exec client -- sh -c "curl -s -o /dev/null -w '%{http_code}' --max-time 10 --cacert /proof/pki/$3.crt $cert \
		--resolve launchway.example.com:443:$ip https://launchway.example.com/ || echo refused" | sed 's/.*refused/refused/'
}
expect() { # what namespace client servercert wanted
	got=$(ask "$2" "$3" "$4")
	[ "$got" = "$5" ] || die "$1: $got, not $5"
	say "ok $1: $got"
}
expect "no certificate" gateways none server refused
expect "another authority" gateways stranger server refused
expect "the shared certificate of the public proxy" gateways shared server refused
expect "our authority but not our name" gateways unnamed server refused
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

# Only the proxy reaches the server: no other pod can hand it a header of its own.
for part in backend:8080 gitbackend:8082; do
	address=$(k get pod "${part%:*}" -o jsonpath='{.status.podIP}')
	for ns in gateways elsewhere; do
		kubectl -n "$ns" exec client -- sh -c "curl -s --max-time 5 -H 'X-Forwarded-For: 198.51.100.9' http://$address:${part#*:}/" >/dev/null &&
			die "a pod in $ns reaches ${part%:*} past the proxy"
	done
done
say "ok the server takes no connection from another pod"

# through CURL-ARGUMENTS PATH: a request with our certificate from the named namespace.
through() {
	kubectl -n gateways exec client -- sh -c "curl -s --max-time 60 --cacert /proof/pki/server.crt --cert /proof/pki/good.crt \
		--key /proof/pki/good.key --resolve launchway.example.com:443:$ip $1 https://launchway.example.com$2"
}
# The visitor's address is the last entry, which the public proxy adds; the proxy of our own passes the header on as it came.
through "-H 'X-Forwarded-For: 198.51.100.9, 203.0.113.7' -H 'X-Forwarded-Proto: http'" / >"$work/headers"
grep -q '"x-forwarded-for": "198.51.100.9, 203.0.113.7"' "$work/headers" || die "the forwarded addresses changed: $(cat "$work/headers")"
grep -q '"x-forwarded-proto": "https"' "$work/headers" || die "the scheme a client wrote was passed on: $(cat "$work/headers")"
say "ok forwarded addresses pass as written, the scheme is the proxy's own"

kubectl -n gateways exec client -- sh -c 'cd /proof && head -c 2000000 /dev/zero >two && head -c 9000000 /dev/zero >nine'
sent() { # what path file wanted
	# HTTP/1.1, and the status whatever curl makes of an answer that comes before all of the body is sent.
	got=$(through "--http1.1 -o /dev/null -w '%{http_code}' -X PUT --data-binary @/proof/$3" "$2") || say "$1: curl ended with an error; the status decides"
	[ "$got" = "$4" ] || die "$1: $got, not $4"
	say "ok $1: $got"
}
sent "a large body of an ordinary request" /v1/organizations/acme/echo two 413
sent "a commit of several files" /v1/organizations/acme/git/repositories/r/commits two 200
sent "a commit over the limit" /v1/organizations/acme/git/repositories/r/commits nine 413
sent "an uploaded part" /v1/organizations/acme/station-items/i/objects/o/parts/1 nine 200

# push BRANCH: starts a push that the server holds: main for 270 seconds, long enough for a changed Secret to reach the pods
# (the kubelet looks now and then), another branch for 150, less than the time a pod that is to stop is given.
push() {
	kubectl -n gateways exec client -- sh -c "
	rm -rf /proof/work /proof/push.exit

	cd /proof && git init -q work && cd work && head -c 20000000 /dev/urandom >blob && git add blob &&
	git -c user.name=t -c user.email=t@example.com commit -qm one &&
	cat /proof/pki/servers.crt >/proof/pki/trust.crt &&
	git config http.sslCAInfo /proof/pki/trust.crt && git config http.sslCert /proof/pki/good.crt && git config http.sslKey /proof/pki/good.key &&
	git config http.curloptResolve launchway.example.com:443:$ip &&
	(git push -q https://launchway.example.com/git/repo.git HEAD:refs/heads/$1 >/proof/push.log 2>&1; echo \$? >/proof/push.exit) >/dev/null 2>&1 &
"
}
# finished BRANCH WHAT: waits for the push and holds that it arrived.
finished() {
	for _ in $(seq 1 120); do
		kubectl -n gateways exec client -- test -e /proof/push.exit && break
		sleep 3
	done
	status=$(kubectl -n gateways exec client -- cat /proof/push.exit)
	[ "$status" = 0 ] || die "$2: the push failed: $(kubectl -n gateways exec client -- cat /proof/push.log)"
	k exec gitbackend -- git -C /srv/repo.git rev-parse --verify -q "refs/heads/$1" >/dev/null || die "$2: the push is not in the repository"
	say "ok the push under way $2 finished"
}

# A push that is under way while the certificate and the authority change.
push main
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
under_way=$(kubectl -n gateways exec client -- sh -c 'test -e /proof/push.exit && echo no || echo yes')
[ "$under_way" = yes ] || die "the push ended before the certificates had changed: it proves nothing"
k create secret generic edge-clients --from-file=ca.crt=ours2.crt --dry-run=client -o yaml | k apply -f - >/dev/null 2>&1
until_is "the old authority is dropped" good server2 refused
finished main "over the change of certificates"
[ "$(k get pods -l app.kubernetes.io/component=edge -o name | sort)" = "$pods" ] || die "a proxy pod was replaced"
restarts=$(k get pods -l app.kubernetes.io/component=edge -o jsonpath='{.items[*].status.containerStatuses[0].restartCount}')
[ "$restarts" = "0 0" ] || die "a proxy restarted: $restarts"
say "ok no pod was replaced or restarted"

# Both proxies are replaced, as by an upgrade, while a push is under way: a pod that is to stop goes on with what it carries.
k create secret generic edge-clients --from-file=ca.crt=ours.crt --dry-run=client -o yaml | k apply -f - >/dev/null 2>&1
k create secret tls edge-tls --cert=server.crt --key=server.key --dry-run=client -o yaml | k apply -f - >/dev/null 2>&1
until_is "the first certificates are back" good server 200
push upgraded
sleep 10
k rollout restart deployment/lw-launchway-edge >/dev/null
finished upgraded "over the replacement of both proxies"
k rollout status deployment/lw-launchway-edge --timeout=400s >/dev/null

# One proxy is killed outright: the other answers.
# A pod of the old set may still be finishing: the one killed is one that serves.
victim=$(k get pods -l app.kubernetes.io/component=edge \
	-o go-template='{{range .items}}{{if not .metadata.deletionTimestamp}}pod/{{.metadata.name}}{{"\n"}}{{end}}{{end}}' | head -1)
k delete "$victim" --force --grace-period=0 >/dev/null 2>&1
sleep 3
for _ in $(seq 1 20); do
	[ "$(ask gateways good server)" = 200 ] || die "a request failed after one proxy was killed"
done
say "ok twenty requests in a row after one proxy was killed"

# The proxy as the public port itself: its rule admits the named networks only.
client_ip=$(kubectl -n gateways get pod client -o jsonpath='{.status.podIP}')
helm template lw "$root/deploy/chart" --namespace launchway -f "$root/deploy/chart-tests/ci/minimal.yaml" -f "$work/values.yaml" \
	--set "edgeProxy.from=null" --set edgeProxy.publicService.enabled=true --set "edgeProxy.publicService.sourceNetworks={$client_ip/32}" \
	-s templates/edge-proxy.yaml >"$work/public.yaml"
k apply -f "$work/public.yaml" >/dev/null
k rollout status deployment/lw-launchway-edge --timeout=400s >/dev/null
ip=$(k get service lw-launchway-edge -o jsonpath='{.spec.clusterIP}')
until_is "a network named reaches the public Service" good server 200
expect "a network not named" elsewhere good server refused
say "passed"
