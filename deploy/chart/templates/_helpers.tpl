{{/* Names and labels. Component names are the full name and a suffix, so each fits the 63 characters a name may have. */}}
{{- define "launchway.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 40 | trimSuffix "-" -}}
{{- end -}}

{{- define "launchway.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride | trunc 40 | trimSuffix "-" -}}
{{- else -}}
{{- $name := default .Chart.Name .Values.nameOverride -}}
{{- if contains $name .Release.Name -}}
{{- .Release.Name | trunc 40 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name $name | trunc 40 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{- define "launchway.selectorLabels" -}}
app.kubernetes.io/name: {{ include "launchway.name" .root }}
app.kubernetes.io/instance: {{ .root.Release.Name }}
app.kubernetes.io/component: {{ .component }}
{{- end -}}

{{- define "launchway.labels" -}}
{{ include "launchway.selectorLabels" . }}
app.kubernetes.io/managed-by: {{ .root.Release.Service }}
app.kubernetes.io/part-of: launchway
helm.sh/chart: {{ printf "%s-%s" .root.Chart.Name .root.Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end -}}

{{/* An image reference, refused unless it names a digest: registry/repository[:tag]@sha256:<64 hex>. Never a bare tag, never latest. */}}
{{- define "launchway.image" -}}
{{- $ref := . -}}
{{- if not (kindIs "string" $ref) -}}{{- fail "an image is a string: registry/repository[:tag]@sha256:<digest>" -}}{{- end -}}
{{- if not (regexMatch "^[a-z0-9]+([._-][a-z0-9]+)*(:[0-9]+)?(/[a-z0-9]+([._-][a-z0-9]+)*)+(:[A-Za-z0-9_][A-Za-z0-9._-]{0,127})?@sha256:[0-9a-f]{64}$" $ref) -}}
{{- fail (printf "the image %q is not named by digest: use registry/repository[:tag]@sha256:<64 hex digits> (no bare tag, no default)" $ref) -}}
{{- end -}}
{{- if regexMatch ":latest@" $ref -}}{{- fail (printf "the image %q uses the tag latest, which names nothing in particular: name a version" $ref) -}}{{- end -}}
{{- $ref -}}
{{- end -}}

{{/* A reference to a key of a Secret that exists already. The chart makes no secret and takes no secret value. */}}
{{- define "launchway.secretRef" -}}
{{- $r := .ref -}}
{{- if or (not (kindIs "map" $r)) (not $r.name) (not $r.key) -}}
{{- fail (printf "%s: name the Secret you made, as {name: ..., key: ...}; the chart makes no secret and takes none as a value" .what) -}}
{{- end -}}
{{- end -}}

{{/* One projected volume source: one key of one Secret, as a file named path. */}}
{{- define "launchway.secretSource" -}}
- secret:
    name: {{ .ref.name | quote }}
    items:
      - key: {{ .ref.key | quote }}
        path: {{ .path | quote }}
{{- end -}}

{{/* The security context of every container: no privilege, no capability, nothing written to the image. */}}
{{- define "launchway.containerSecurityContext" -}}
privileged: false
allowPrivilegeEscalation: false
readOnlyRootFilesystem: true
runAsNonRoot: true
capabilities:
  drop: ["ALL"]
{{- end -}}

{{/* The security context of every pod. fsGroup gives the program its volumes. With OnRootMismatch Kubernetes changes the group and the
     modes of the whole volume only when the volume's root directory does not already have the group and mode: at the first mount of an
     empty volume (nothing to widen), and later only after a restore or a copy that left the root different, or a change of group,
     which podSecurity's ids being fixed at install (the volume claims carry them) prevents. Never on an ordinary restart. */}}
{{- define "launchway.podSecurityContext" -}}
runAsNonRoot: true
runAsUser: {{ .Values.podSecurity.runAsUser }}
runAsGroup: {{ .Values.podSecurity.runAsGroup }}
fsGroup: {{ .Values.podSecurity.runAsGroup }}
fsGroupChangePolicy: OnRootMismatch
seccompProfile:
  type: RuntimeDefault
{{- end -}}

{{- define "launchway.imagePullSecrets" -}}
{{- with .Values.imagePullSecrets }}
imagePullSecrets:
  {{- range . }}
  - name: {{ . | quote }}
  {{- end }}
{{- end }}
{{- end -}}

{{/* True ("true") when the blob store can be seen by more than one pod: a bucket, or a volume that is ReadWriteMany. */}}
{{- define "launchway.blobsShared" -}}
{{- if eq .Values.blobs.type "s3" -}}true{{- else if has "ReadWriteMany" .Values.blobs.pvc.accessModes -}}true{{- end -}}
{{- end -}}

{{- define "launchway.blobClaim" -}}
{{- default (printf "%s-blobs" (include "launchway.fullname" .)) .Values.blobs.pvc.existingClaim -}}
{{- end -}}

{{/* The host of the public origin. */}}
{{- define "launchway.host" -}}
{{- regexReplaceAll "^https://" .Values.publicOrigin "" -}}
{{- end -}}

{{/* The flags of the server program: the same for the API and for the Git role, which adds its own. */}}
{{- define "launchway.serverArgs" -}}
{{- $v := .root.Values -}}
- {{ printf "-listen=0.0.0.0:%d" (int $v.ports.http) | quote }}
- {{ printf "-probe-listen=0.0.0.0:%d" (int $v.ports.probe) | quote }}
- {{ printf "-cell=%s" $v.cell | quote }}
- "-database-url-file=/run/keys/database-url"
- "-erase-database-url-file=/run/keys/erase-database-url"
- {{ printf "-erase-login=%s" $v.database.logins.erase | quote }}
- "-cursor-key-file=/run/keys/cursor-key"
- "-keyring-file=/run/keys/keyring"
- {{ printf "-key-ref=%s" $v.keyRef | quote }}
- {{ printf "-public-origin=%s" $v.publicOrigin | quote }}
{{- if $v.git.publicURL }}
- {{ printf "-git-public-url=%s" $v.git.publicURL | quote }}
{{- end }}
- "-web-dir=/srv/web"
- "-web-headers-file=/srv/headers/security-headers.json"
{{- if eq $v.blobs.type "pvc" }}
- "-blob-dir=/var/lib/launchway/blobs"
{{- else }}
- {{ printf "-blob-s3-endpoint=%s" $v.blobs.s3.endpoint | quote }}
- {{ printf "-blob-s3-bucket=%s" $v.blobs.s3.bucket | quote }}
- {{ printf "-blob-s3-region=%s" $v.blobs.s3.region | quote }}
- "-blob-s3-credentials-file=/run/keys/blob-credentials"
{{- with $v.blobs.s3.prefix }}
- {{ printf "-blob-s3-prefix=%s" . | quote }}
{{- end }}
{{- with $v.blobs.s3.allowNetworks }}
- {{ printf "-blob-s3-allow-networks=%s" (join "," .) | quote }}
{{- end }}
{{- end }}
{{- with $v.blobs.region }}
- {{ printf "-blob-region=%s" . | quote }}
{{- end }}
{{- with $v.server.trustedProxies }}
- {{ printf "-trusted-proxies=%s" (join "," .) | quote }}
{{- end }}
{{- with $v.server.identityProviders }}
{{- $hosts := list }}
{{- range . }}
{{- $host := printf "%s:%d=%s" .host (int (default 443 .port)) .cidr }}
{{- with .organizations }}{{ $host = printf "%s@%s" $host (join "+" .) }}{{ end }}
{{- $hosts = append $hosts $host }}
{{- end }}
- {{ printf "-identity-provider-networks=%s" (join "," $hosts) | quote }}
{{- end }}
{{- range $key, $value := $v.server.settings }}
- {{ printf "-setting=%s=%s" $key (toString $value) | quote }}
{{- end }}
{{- with $v.server.projects }}
{{- if .depthCeiling }}
- {{ printf "-project-depth-ceiling=%d" (int .depthCeiling) | quote }}
{{- end }}
{{- if .depth }}
- {{ printf "-project-depth=%d" (int .depth) | quote }}
{{- end }}
{{- if .limit }}
- {{ printf "-project-limit=%d" (int .limit) | quote }}
{{- end }}
{{- if .aliasLimit }}
- {{ printf "-project-alias-limit=%d" (int .aliasLimit) | quote }}
{{- end }}
{{- if .subtreeLimit }}
- {{ printf "-project-subtree-limit=%d" (int .subtreeLimit) | quote }}
{{- end }}
{{- end }}
{{- if .git }}
- {{ printf "-git-listen=0.0.0.0:%d" (int $v.ports.git) | quote }}
- "-git-root=/var/lib/launchway/git/root"
- {{ printf "-git-binary=%s" $v.git.binary | quote }}
- {{ printf "-git-address-prefix=%s" $v.git.pathPrefix | quote }}
{{- if $v.git.ssh.enabled }}
- {{ printf "-git-ssh-listen=0.0.0.0:%d" (int $v.git.ssh.containerPort) | quote }}
- "-git-ssh-host-key-file=/run/keys/ssh-host-key"
{{- end }}
{{- end }}
{{- end -}}

{{/* The pod of a program that is the server: the API and the Git role. It is told which by .component ("server" or "git"). The
     secrets are mounted only into the step that copies them owner-only into memory; the program mounts that memory, never the
     secret. The migrate login is not here. */}}
{{- define "launchway.serverPod" -}}
{{- $root := .root -}}
{{- $v := $root.Values -}}
{{- $git := eq .component "git" -}}
{{- $resources := ternary $v.git.resources $v.server.resources $git -}}
{{- $grace := ternary $v.git.terminationGracePeriodSeconds $v.server.terminationGracePeriodSeconds $git -}}
automountServiceAccountToken: false
enableServiceLinks: false
serviceAccountName: {{ include "launchway.fullname" $root }}
terminationGracePeriodSeconds: {{ $grace }}
securityContext:
  {{- include "launchway.podSecurityContext" $root | nindent 2 }}
{{- include "launchway.imagePullSecrets" $root }}
{{- if $git }}
{{- with $v.git.priorityClassName }}
priorityClassName: {{ . | quote }}
{{- end }}
{{- with $v.git.nodeSelector }}
nodeSelector:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- with $v.git.tolerations }}
tolerations:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- with $v.git.affinity }}
affinity:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- else }}
{{- with $v.server.priorityClassName }}
priorityClassName: {{ . | quote }}
{{- end }}
{{- with $v.server.nodeSelector }}
nodeSelector:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- with $v.server.tolerations }}
tolerations:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- with $v.server.affinity }}
affinity:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- if $v.server.topologySpread }}
topologySpreadConstraints:
  - maxSkew: 1
    topologyKey: kubernetes.io/hostname
    whenUnsatisfiable: ScheduleAnyway
    labelSelector:
      matchLabels:
        {{- include "launchway.selectorLabels" (dict "root" $root "component" "server") | nindent 8 }}
  - maxSkew: 1
    topologyKey: topology.kubernetes.io/zone
    whenUnsatisfiable: ScheduleAnyway
    labelSelector:
      matchLabels:
        {{- include "launchway.selectorLabels" (dict "root" $root "component" "server") | nindent 8 }}
{{- end }}
{{- end }}
initContainers:
  # The server refuses a secret file its group can read, and a secret volume a user that is not root can read is readable by its
  # group: this copies the files the server needs, owner-only, into memory. The server never mounts the secret.
  - name: secrets
    image: {{ include "launchway.image" $v.images.helper | quote }}
    imagePullPolicy: IfNotPresent
    command:
      - install
      - -m
      - "0600"
      - /run/secrets/launchway/database-url
      - /run/secrets/launchway/erase-database-url
      - /run/secrets/launchway/cursor-key
      - /run/secrets/launchway/keyring
      {{- if and $git $v.git.ssh.enabled }}
      - /run/secrets/launchway/ssh-host-key
      {{- end }}
      {{- if eq $v.blobs.type "s3" }}
      - /run/secrets/launchway/blob-credentials
      {{- end }}
      - /run/keys/
    securityContext:
      {{- include "launchway.containerSecurityContext" $root | nindent 6 }}
    resources:
      {{- toYaml $v.helper.resources | nindent 6 }}
    volumeMounts:
      - name: secrets
        mountPath: /run/secrets/launchway
        readOnly: true
      - name: keys
        mountPath: /run/keys
containers:
  - name: server
    image: {{ include "launchway.image" (ternary $v.images.git $v.images.server $git) | quote }}
    imagePullPolicy: IfNotPresent
    args:
      {{- include "launchway.serverArgs" (dict "root" $root "git" $git) | nindent 6 }}
    lifecycle:
      # Before the signal, the pod keeps serving while the endpoints that still name it are updated.
      preStop:
        sleep:
          seconds: {{ $v.server.preStopSeconds }}
    ports:
      - name: http
        containerPort: {{ $v.ports.http }}
        protocol: TCP
      - name: probe
        containerPort: {{ $v.ports.probe }}
        protocol: TCP
      {{- if $git }}
      - name: git
        containerPort: {{ $v.ports.git }}
        protocol: TCP
      {{- if $v.git.ssh.enabled }}
      - name: ssh
        containerPort: {{ $v.git.ssh.containerPort }}
        protocol: TCP
      {{- end }}
      {{- end }}
    startupProbe:
      httpGet:
        path: /v1/ready
        port: http
      periodSeconds: 2
      failureThreshold: 60
    readinessProbe:
      httpGet:
        path: /v1/ready
        port: http
      periodSeconds: {{ $v.server.readiness.periodSeconds }}
      timeoutSeconds: {{ $v.server.readiness.timeoutSeconds }}
      failureThreshold: {{ $v.server.readiness.failureThreshold }}
    livenessProbe:
      httpGet:
        path: /v1/health
        port: http
      periodSeconds: 10
      failureThreshold: 3
    securityContext:
      {{- include "launchway.containerSecurityContext" $root | nindent 6 }}
    resources:
      {{- toYaml $resources | nindent 6 }}
    volumeMounts:
      - name: keys
        mountPath: /run/keys
        readOnly: true
      - name: tmp
        mountPath: /tmp
      {{- if eq $v.blobs.type "pvc" }}
      - name: blobs
        mountPath: /var/lib/launchway/blobs
      {{- end }}
      {{- if $git }}
      - name: git-data
        mountPath: /var/lib/launchway/git
      {{- end }}
volumes:
  - name: secrets
    projected:
      defaultMode: 0440
      sources:
        {{- include "launchway.secretSource" (dict "ref" $v.secrets.appDatabaseUrl "path" "database-url") | nindent 8 }}
        {{- include "launchway.secretSource" (dict "ref" $v.secrets.eraseDatabaseUrl "path" "erase-database-url") | nindent 8 }}
        {{- include "launchway.secretSource" (dict "ref" $v.secrets.cursorKey "path" "cursor-key") | nindent 8 }}
        {{- include "launchway.secretSource" (dict "ref" $v.secrets.keyring "path" "keyring") | nindent 8 }}
        {{- if and $git $v.git.ssh.enabled }}
        {{- include "launchway.secretSource" (dict "ref" $v.git.ssh.hostKey.secret "path" "ssh-host-key") | nindent 8 }}
        {{- end }}
        {{- if eq $v.blobs.type "s3" }}
        {{- include "launchway.secretSource" (dict "ref" $v.secrets.blobCredentials "path" "blob-credentials") | nindent 8 }}
        {{- end }}
  - name: keys
    emptyDir:
      medium: Memory
      sizeLimit: 1Mi
  - name: tmp
    emptyDir:
      sizeLimit: 64Mi
  {{- if eq $v.blobs.type "pvc" }}
  - name: blobs
    persistentVolumeClaim:
      claimName: {{ include "launchway.blobClaim" $root | quote }}
  {{- end }}
{{- end -}}
