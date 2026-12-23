{{- define "launchway.validate" -}}
{{- $v := .Values -}}
{{- /* The images: each named by digest. */ -}}
{{- $_ := include "launchway.image" $v.images.server -}}
{{- $_ = include "launchway.image" $v.images.helper -}}
{{- if $v.git.enabled -}}{{- $_ = include "launchway.image" $v.images.git -}}{{- end -}}
{{- /* The public address: https only. */ -}}
{{- if not (regexMatch "^https://[A-Za-z0-9.-]+(:[0-9]+)?$" ($v.publicOrigin | default "")) -}}
{{- fail "publicOrigin must be https://host[:port], the address browsers and Stations reach the installation at (the server refuses any other)" -}}
{{- end -}}
{{- /* The secrets: references to what exists, never values. */ -}}
{{- include "launchway.secretRef" (dict "ref" $v.secrets.appDatabaseUrl "what" "secrets.appDatabaseUrl") -}}
{{- include "launchway.secretRef" (dict "ref" $v.secrets.eraseDatabaseUrl "what" "secrets.eraseDatabaseUrl") -}}
{{- include "launchway.secretRef" (dict "ref" $v.secrets.cursorKey "what" "secrets.cursorKey") -}}
{{- include "launchway.secretRef" (dict "ref" $v.secrets.keyring "what" "secrets.keyring") -}}
{{- if $v.migrate.enabled -}}{{- include "launchway.secretRef" (dict "ref" $v.secrets.ownerDatabaseUrl "what" "secrets.ownerDatabaseUrl (the migrate Job's login)") -}}{{- end -}}
{{- if eq $v.blobs.type "s3" -}}
{{- if not $v.blobs.s3.useRole -}}{{- include "launchway.secretRef" (dict "ref" $v.secrets.blobCredentials "what" "secrets.blobCredentials") -}}{{- end -}}
{{- if not (regexMatch "^https://" ($v.blobs.s3.endpoint | default "")) -}}{{- fail "blobs.s3.endpoint must be an https:// address" -}}{{- end -}}
{{- if or (not $v.blobs.s3.bucket) (not $v.blobs.s3.region) -}}{{- fail "blobs.s3 needs a bucket and a region" -}}{{- end -}}
{{- end -}}
{{- /* The backup: its image by digest, and the two secrets it holds. */ -}}
{{- if $v.backup.enabled -}}
{{- $_ = include "launchway.image" $v.images.backup -}}
{{- include "launchway.secretRef" (dict "ref" $v.secrets.backupKey "what" "secrets.backupKey (the passphrase of the backups)") -}}
{{- include "launchway.secretRef" (dict "ref" $v.secrets.backupDatabase "what" "secrets.backupDatabase (the backup job's database login, a libpq service file)") -}}
{{- if and $v.backup.drill.enabled (lt (int $v.backup.drill.maxAgeHours) 24) -}}{{- fail "backup.drill.maxAgeHours is at least 24: the nightly backup is a day apart" -}}{{- end -}}
{{- end -}}
{{- /* Four different logins; the owner is the migrate Job's alone. */ -}}
{{- $l := $v.database.logins -}}
{{- if ne (len (uniq (list $l.owner $l.app $l.read $l.erase))) 4 -}}
{{- fail "database.logins: the owner, application, read and erase logins are four different logins" -}}
{{- end -}}
{{- /* What may be scaled. The Git role is one process on one volume. */ -}}
{{- if ne (int $v.git.replicas) 1 -}}{{- fail "git.replicas must be 1: the Git storage root belongs to one process on one volume, so the role is never scaled out" -}}{{- end -}}
{{- $shared := include "launchway.blobsShared" . -}}
{{- if and (or (gt (int $v.server.replicas) 1) $v.server.autoscaling.enabled) (not $shared) -}}
{{- fail "more than one server pod needs a blob store every pod sees: blobs.type s3, or a ReadWriteMany volume (blobs.pvc.accessModes)" -}}
{{- end -}}
{{- if and $v.git.enabled (not $shared) -}}
{{- fail "git.enabled needs a blob store the API pods and the Git pod both see: blobs.type s3, or a ReadWriteMany volume (blobs.pvc.accessModes)" -}}
{{- end -}}
{{- if and $v.git.ssh.enabled (not $v.git.enabled) -}}{{- fail "git.ssh.enabled needs git.enabled" -}}{{- end -}}
{{- if $v.git.ssh.enabled -}}
{{- if and $v.git.ssh.publicAddress (not (regexMatch "^([A-Za-z0-9][A-Za-z0-9.-]*|\\[[0-9a-fA-F:.]+\\])(:[0-9]{1,5})?$" $v.git.ssh.publicAddress)) -}}{{- fail "git.ssh.publicAddress must be a host, with a port when it is not 22: git.example.com or git.example.com:2222" -}}{{- end -}}
{{- if and $v.git.ssh.publicAddress (ne (int $v.git.ssh.servicePort) 22) (not (regexMatch ":[0-9]+$" $v.git.ssh.publicAddress)) -}}{{- fail "git.ssh.publicAddress names no port, so clients would be told port 22, but git.ssh.servicePort is another: end it with the port people connect to" -}}{{- end -}}
{{- include "launchway.secretRef" (dict "ref" $v.git.ssh.hostKey.secret "what" "git.ssh.hostKey.secret (the server's SSH host key, which stays the same across restarts so no client is told it changed)") -}}
{{- if and (ne $v.git.ssh.service.type "LoadBalancer") (or $v.git.ssh.service.loadBalancerIP $v.git.ssh.service.loadBalancerClass (ne (toString $v.git.ssh.service.allocateLoadBalancerNodePorts) "") $v.git.ssh.service.loadBalancerSourceRanges) -}}
{{- fail "git.ssh.service.loadBalancerIP, loadBalancerClass, allocateLoadBalancerNodePorts and loadBalancerSourceRanges are for a Service of type LoadBalancer" -}}
{{- end -}}
{{- if and (eq $v.git.ssh.service.type "ClusterIP") $v.git.ssh.service.externalTrafficPolicy -}}
{{- fail "git.ssh.service.externalTrafficPolicy is for a Service of type LoadBalancer or NodePort" -}}
{{- end -}}
{{- end -}}
{{- if and $v.git.enabled (not $v.git.publicURL) -}}{{- fail "git.enabled needs git.publicURL (https://host[/prefix], the address clients reach the hosted Git at): without it no repository has an address and every pipeline linked to one is treated as unlinked" -}}{{- end -}}
{{- if and $v.git.publicURL (not (regexMatch "^https://[A-Za-z0-9.-]+(:[0-9]+)?(/[A-Za-z0-9_-][A-Za-z0-9._-]*)*$" $v.git.publicURL)) -}}{{- fail "git.publicURL must be https://host[:port][/prefix], the prefix of clean segments with no dot segment and no slash at its end" -}}{{- end -}}
{{- /* The server's stop: the wait before the signal, then the drain, the requests, the jobs and the closing (69 s). */ -}}
{{- if le (int $v.server.terminationGracePeriodSeconds) (add (int $v.server.preStopSeconds) 69) -}}
{{- fail (printf "server.terminationGracePeriodSeconds (%d) must exceed server.preStopSeconds plus the server's 69 second stop" (int $v.server.terminationGracePeriodSeconds)) -}}
{{- end -}}
{{- if le (int $v.git.terminationGracePeriodSeconds) (add (int $v.server.preStopSeconds) 69) -}}
{{- fail "git.terminationGracePeriodSeconds must exceed server.preStopSeconds plus the server's 69 second stop" -}}
{{- end -}}
{{- /* The run of the migrations that remove is the operator's word. */ -}}
{{- if and $v.migrate.removing.run (not $v.migrate.removing.olderBuildsStopped) -}}
{{- fail "migrate.removing.run applies migrations that remove: set migrate.removing.olderBuildsStopped to say no server of an older build is left" -}}
{{- end -}}
{{- if and $v.migrate.removing.run (not $v.migrate.enabled) -}}{{- fail "migrate.removing.run needs migrate.enabled" -}}{{- end -}}
{{- /* The run names the image that is fully rolled out, so it cannot stay set from an earlier upgrade and run while pods of a build
       that does not match roll. The chart cannot see the cluster: this is the operator's word, and the real guard (the server
       refusing while an older build is alive) is planned. */ -}}
{{- if and $v.migrate.removing.run (ne $v.migrate.removing.rolledOutImage $v.images.server) -}}
{{- fail (printf "migrate.removing.rolledOutImage must equal images.server (%q) for migrate.removing.run: name the server image that is fully rolled out, in the values file of this one upgrade" $v.images.server) -}}
{{- end -}}
{{- if and $v.git.enabled (not (regexMatch "^/[A-Za-z0-9_-][A-Za-z0-9._-]*$" $v.git.pathPrefix)) -}}
{{- fail "git.pathPrefix must be one word after a slash (such as /git): the Git role takes it as -git-address-prefix" -}}
{{- end -}}
{{- /* The Git volume is for one pod. */ -}}
{{- if or (ne (len $v.git.persistence.accessModes) 1) (not (has (first $v.git.persistence.accessModes) (list "ReadWriteOnce" "ReadWriteOncePod"))) -}}
{{- fail "git.persistence.accessModes is ReadWriteOncePod or ReadWriteOnce: the Git storage root belongs to one pod, never ReadWriteMany" -}}
{{- end -}}
{{- /* The readiness probe sees the server not ready within the drain, with the 2 seconds an answer is kept. */ -}}
{{- if ge (add (mul (int $v.server.readiness.periodSeconds) (int $v.server.readiness.failureThreshold)) (int $v.server.readiness.timeoutSeconds) 2) 10 -}}
{{- fail "server.readiness: the period times the failure threshold, plus the timeout, plus the 2 seconds an answer is kept must stay under the server's 10 second drain, or the pod takes requests it can no longer serve" -}}
{{- end -}}
{{- /* A public address needs TLS. */ -}}
{{- if and $v.ingress.enabled $v.gateway.enabled -}}{{- fail "ingress.enabled and gateway.enabled: choose one way in" -}}{{- end -}}
{{- if and $v.ingress.enabled (not $v.ingress.tls.secretName) (not $v.insecureDevelopment) -}}
{{- fail "ingress.tls.secretName is required: the public address is HTTPS only. For a throw-away installation set insecureDevelopment: true" -}}
{{- end -}}
{{- if $v.gateway.enabled -}}
{{- if not $v.gateway.parentRefs -}}{{- fail "gateway.parentRefs is required with gateway.enabled" -}}{{- end -}}
{{- if and (not $v.gateway.listenerIsHttps) (not $v.insecureDevelopment) -}}
{{- fail "gateway.listenerIsHttps must be true: the parent listener has to terminate TLS. For a throw-away installation set insecureDevelopment: true" -}}
{{- end -}}
{{- end -}}
{{- /* Traffic rules. */ -}}
{{- $np := $.Values.global.networkPolicy -}}
{{- if $np.enabled -}}
{{- if not (has $np.provider (list "kubernetes" "cilium")) -}}{{- fail "global.networkPolicy.provider is kubernetes or cilium" -}}{{- end -}}
{{- if not $v.networkPolicy.egress.database -}}{{- fail "networkPolicy.egress.database is required: the peers (a CIDR or a namespace and pod labels) the programs may reach the database at" -}}{{- end -}}
{{- range $v.networkPolicy.egress.database -}}
{{- if and .cidr (hasSuffix "/0" .cidr) -}}{{- fail (printf "networkPolicy.egress.database: the peer %s is every address; name the database's address" .cidr) -}}{{- end -}}
{{- end -}}
{{- if and (eq $v.blobs.type "s3") (not $v.networkPolicy.egress.objectStore) -}}{{- fail "networkPolicy.egress.objectStore is required with blobs.type s3" -}}{{- end -}}
{{- if and (or $v.ingress.enabled $v.gateway.enabled $v.git.ssh.enabled) (not $v.networkPolicy.ingressFrom) -}}
{{- fail "networkPolicy.ingressFrom is required with an ingress, a gateway or ssh: the peers (the ingress controller's namespace, or a CIDR) that may reach the listeners" -}}
{{- end -}}
{{- end -}}
{{- end -}}
