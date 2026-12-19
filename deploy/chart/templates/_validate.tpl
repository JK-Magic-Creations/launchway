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
{{- include "launchway.secretRef" (dict "ref" $v.secrets.blobCredentials "what" "secrets.blobCredentials") -}}
{{- if not (regexMatch "^https://" ($v.blobs.s3.endpoint | default "")) -}}{{- fail "blobs.s3.endpoint must be an https:// address" -}}{{- end -}}
{{- if or (not $v.blobs.s3.bucket) (not $v.blobs.s3.region) -}}{{- fail "blobs.s3 needs a bucket and a region" -}}{{- end -}}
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
{{- if and (eq $v.blobs.type "s3") (not $v.networkPolicy.egress.objectStore) -}}{{- fail "networkPolicy.egress.objectStore is required with blobs.type s3" -}}{{- end -}}
{{- if and (or $v.ingress.enabled $v.gateway.enabled $v.git.ssh.enabled) (not $v.networkPolicy.ingressFrom) -}}
{{- fail "networkPolicy.ingressFrom is required with an ingress, a gateway or ssh: the peers (the ingress controller's namespace, or a CIDR) that may reach the listeners" -}}
{{- end -}}
{{- end -}}
{{- end -}}
