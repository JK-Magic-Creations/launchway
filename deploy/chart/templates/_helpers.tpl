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
{{- if and $v.git.enabled $v.git.ssh.enabled $v.git.ssh.publicAddress }}
- {{ printf "-git-ssh-public-address=%s" $v.git.ssh.publicAddress | quote }}
{{- end }}
- "-web-dir=/srv/web"
- "-web-headers-file=/srv/headers/security-headers.json"
{{- if eq $v.blobs.type "pvc" }}
- "-blob-dir=/var/lib/launchway/blobs"
{{- else }}
- {{ printf "-blob-s3-endpoint=%s" $v.blobs.s3.endpoint | quote }}
- {{ printf "-blob-s3-bucket=%s" $v.blobs.s3.bucket | quote }}
- {{ printf "-blob-s3-region=%s" $v.blobs.s3.region | quote }}
{{- if $v.blobs.s3.useRole }}
- "-blob-s3-role"
{{- if $v.blobs.s3.instanceProfile }}
- "-blob-s3-instance-profile"
{{- end }}
{{- else }}
- "-blob-s3-credentials-file=/run/keys/blob-credentials"
{{- end }}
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
{{- if and (or $v.server.proxyHeaders.client $v.server.proxyHeaders.relayed) (lt (len $v.server.trustedProxies) 2) }}
{{- fail "server.proxyHeaders are the headers of the public proxy in front of your own: name both in server.trustedProxies, your own first, or leave proxyHeaders empty when TLS passes through" }}
{{- end }}
{{- range $v.server.trustedProxies }}
- {{ printf "-trusted-proxies=%s" (join "," .) | quote }}
{{- end }}
{{- with $v.server.proxyHeaders.client }}
- {{ printf "-proxy-client-header=%s" . | quote }}
{{- end }}
{{- with $v.server.proxyHeaders.relayed }}
- {{ printf "-proxy-relayed-header=%s" . | quote }}
{{- end }}
{{- if $v.server.uploadMemoryMiB }}
- {{ printf "-upload-memory-mib=%d" (int $v.server.uploadMemoryMiB) | quote }}
{{- end }}
{{- if $v.server.databaseMaxConnections }}
- {{ printf "-database-max-connections=%d" (int $v.server.databaseMaxConnections) | quote }}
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
{{- if not $v.server.toolsEndpoint }}
- "-mcp-closed"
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
- {{ printf "-git-peer-listen=0.0.0.0:%d" (int $v.git.peerPort) | quote }}
- {{ printf "-git-listen=0.0.0.0:%d" (int $v.ports.git) | quote }}
- "-git-root=/var/lib/launchway/git/root"
{{- if $v.backup.enabled }}
- "-git-bundle-dir=/var/lib/launchway/git-bundles"
- {{ printf "-git-bundle-every=%s" $v.backup.gitBundles.every | quote }}
{{- with $v.backup.gitBundles.timeout }}
- {{ printf "-git-bundle-timeout=%s" . | quote }}
{{- end }}
{{- end }}
- {{ printf "-git-binary=%s" $v.git.binary | quote }}
- {{ printf "-git-address-prefix=%s" $v.git.pathPrefix | quote }}
{{- with $v.git.maxArchiveMiB }}
- {{ printf "-git-max-archive-mib=%d" (int64 .) | quote }}
{{- end }}
{{- with $v.git.maxRepositoryMiB }}
- {{ printf "-git-max-repository-mib=%d" (int64 .) | quote }}
{{- end }}
{{- if $v.git.ssh.enabled }}
- {{ printf "-git-ssh-listen=0.0.0.0:%d" (int $v.git.ssh.containerPort) | quote }}
- "-git-ssh-host-key-file=/run/keys/ssh-host-key"
{{- end }}
{{- else if $v.git.enabled }}
- {{ printf "-git-role-address=%s-git-peer:%d" (include "launchway.fullname" .root) (int $v.git.peerPort) | quote }}
{{- end }}
{{- end -}}

{{/* 85 parts in 100 of a container's memory limit, as GOMEMLIMIT reads it; nothing when there is no limit, or one not written in
     Mi or Gi. */}}
{{- define "launchway.goMemoryLimit" -}}
{{- $limit := toString (dig "limits" "memory" "" (. | default dict)) -}}
{{- $mib := 0 -}}
{{- if regexMatch "^[0-9]+Mi$" $limit -}}
{{- $mib = int (trimSuffix "Mi" $limit) -}}
{{- else if regexMatch "^[0-9]+Gi$" $limit -}}
{{- $mib = mul (int (trimSuffix "Gi" $limit)) 1024 -}}
{{- end -}}
{{- if gt (int $mib) 0 -}}
{{- printf "%dMiB" (div (mul (int $mib) 85) 100) -}}
{{- end -}}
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
      {{- if and (eq $v.blobs.type "s3") (not $v.blobs.s3.useRole) }}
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
      - name: peer
        containerPort: {{ $v.git.peerPort }}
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
    {{- with include "launchway.goMemoryLimit" $resources }}
    env:
      # The Go runtime collects before the container's limit is reached, instead of being killed at it.
      - {name: GOMEMLIMIT, value: {{ . | quote }}}
    {{- end }}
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
      {{- if $v.backup.enabled }}
      - name: git-bundles
        mountPath: /var/lib/launchway/git-bundles
      {{- end }}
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
        {{- if and (eq $v.blobs.type "s3") (not $v.blobs.s3.useRole) }}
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
  {{- if and $git $v.backup.enabled }}
  - name: git-bundles
    persistentVolumeClaim:
      claimName: {{ include "launchway.bundleClaim" $root | quote }}
  {{- end }}
{{- end -}}

{{/* The volume the Git role writes its bundles to, which the backup job reads. */}}
{{- define "launchway.bundleClaim" -}}
{{- default (printf "%s-git-bundles" (include "launchway.fullname" .)) .Values.backup.gitBundles.existingClaim -}}
{{- end -}}

{{/* The volume the backup sets are kept on. */}}
{{- define "launchway.backupClaim" -}}
{{- default (printf "%s-backup" (include "launchway.fullname" .)) .Values.backup.persistence.existingClaim -}}
{{- end -}}

{{/* The pod of the backup and of the restore drill (.component is "backup" or "backup-drill"). Both run the image of the backup
     scripts as that image's PostgreSQL user, with nothing written to the image: the secrets are copied owner-only into memory by the
     helper step and the program mounts that memory; the scratch space is an emptyDir. The backup holds the database login that reads
     and the passphrase; the drill holds the passphrase alone and has no route to the database (see networkpolicy.yaml). */}}
{{- define "launchway.backupPod" -}}
{{- $root := .root -}}
{{- $v := $root.Values -}}
{{- $drill := eq .component "backup-drill" -}}
{{- $b := $v.backup -}}
restartPolicy: Never
automountServiceAccountToken: false
enableServiceLinks: false
serviceAccountName: {{ include "launchway.fullname" $root }}
# The image's PostgreSQL user (the drill's scratch server needs a user the image knows), in the server's group: the store writes its
# objects readable by that group, and a group of the job's own would have Kubernetes give the live volumes to it.
securityContext:
  runAsNonRoot: true
  runAsUser: {{ $b.runAsUser }}
  runAsGroup: {{ $v.podSecurity.runAsGroup }}
  fsGroup: {{ $v.podSecurity.runAsGroup }}
  fsGroupChangePolicy: OnRootMismatch
  seccompProfile:
    type: RuntimeDefault
{{- include "launchway.imagePullSecrets" $root }}
{{- with $b.nodeSelector }}
nodeSelector:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- with $b.tolerations }}
tolerations:
  {{- toYaml . | nindent 2 }}
{{- end }}
{{- $bundles := and (not $drill) $v.git.enabled }}
{{- /* A volume only one node can mount is read where the pod that has it runs. The Git role needs a blob store both its pod and the
       API's see, so at most one of the two is needed. */}}
{{- $beside := "" }}
{{- if and $bundles (not (has "ReadWriteMany" $v.backup.gitBundles.accessModes)) }}
{{- $beside = "git" }}
{{- else if and (not $drill) (eq $v.blobs.type "pvc") (not (include "launchway.blobsShared" $root)) }}
{{- $beside = "server" }}
{{- end }}
{{- with $beside }}
affinity:
  podAffinity:
    requiredDuringSchedulingIgnoredDuringExecution:
      - topologyKey: kubernetes.io/hostname
        labelSelector:
          matchLabels:
            {{- include "launchway.selectorLabels" (dict "root" $root "component" .) | nindent 12 }}
{{- end }}
initContainers:
  - name: secrets
    image: {{ include "launchway.image" $v.images.helper | quote }}
    imagePullPolicy: IfNotPresent
    command:
      - install
      - -m
      - "0600"
      - /run/secrets/launchway/backup-key
      {{- if not $drill }}
      - /run/secrets/launchway/pg_service.conf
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
  - name: {{ ternary "drill" "backup" $drill }}
    image: {{ include "launchway.image" $v.images.backup | quote }}
    imagePullPolicy: IfNotPresent
    command: ["sh", {{ ternary "/opt/backup/restore-drill.sh" "/opt/backup/backup.sh" $drill | quote }}]
    env:
      - {name: BACKUP_DIR, value: /backup}
      - {name: BACKUP_KEY_FILE, value: /run/keys/backup-key}
      - {name: TMPDIR, value: /tmp}
      # What restore needs to name the logins of the database it brings back (it makes them, without a login).
      - {name: RESTORE_OWNER_LOGIN, value: {{ $v.database.logins.owner | quote }}}
      - {name: RESTORE_APP_LOGIN, value: {{ $v.database.logins.app | quote }}}
      - {name: RESTORE_READ_LOGIN, value: {{ $v.database.logins.read | quote }}}
      - {name: RESTORE_ERASE_LOGIN, value: {{ $v.database.logins.erase | quote }}}
      {{- if $drill }}
      - {name: BACKUP_MAX_AGE_HOURS, value: {{ $b.drill.maxAgeHours | quote }}}
      # The drill only reads the volume of the sets, so its record is kept in its own memory-backed scratch space.
      - {name: BACKUP_DRILL_RECORD, value: /tmp/drill}
      {{- else }}
      - {name: PGSERVICEFILE, value: /run/keys/pg_service.conf}
      - {name: PGSERVICE, value: launchway}
      - {name: BACKUP_KEEP_DAILY, value: {{ $b.keepDaily | quote }}}
      - {name: BACKUP_KEEP_WEEKLY, value: {{ $b.keepWeekly | quote }}}
      - {name: BACKUP_WEEKLY_DAY, value: {{ $b.weeklyDay | quote }}}
      - {name: BACKUP_MIN_FREE_MB, value: {{ $b.minFreeMB | quote }}}
      {{- if eq $v.blobs.type "pvc" }}
      - {name: BACKUP_BLOB_DIR, value: /var/lib/launchway/blobs}
      {{- end }}
      {{- if $bundles }}
      - {name: BACKUP_GIT_BUNDLE_DIR, value: /var/lib/launchway/git-bundles}
      {{- else }}
      - {name: BACKUP_GIT, value: "off"}
      {{- end }}
      {{- end }}
    securityContext:
      {{- include "launchway.containerSecurityContext" $root | nindent 6 }}
    resources:
      {{- toYaml (ternary $b.drill.resources $b.resources $drill) | nindent 6 }}
    volumeMounts:
      - name: keys
        mountPath: /run/keys
        readOnly: true
      - name: tmp
        mountPath: /tmp
      - name: backup
        mountPath: /backup
        {{- if $drill }}
        readOnly: true
        {{- end }}
      {{- if and (not $drill) (eq $v.blobs.type "pvc") }}
      - name: blobs
        mountPath: /var/lib/launchway/blobs
        readOnly: true
      {{- end }}
      {{- if $bundles }}
      - name: git-bundles
        mountPath: /var/lib/launchway/git-bundles
        readOnly: true
      {{- end }}
volumes:
  - name: secrets
    projected:
      defaultMode: 0440
      sources:
        {{- include "launchway.secretSource" (dict "ref" $v.secrets.backupKey "path" "backup-key") | nindent 8 }}
        {{- if not $drill }}
        {{- include "launchway.secretSource" (dict "ref" $v.secrets.backupDatabase "path" "pg_service.conf") | nindent 8 }}
        {{- end }}
  - name: keys
    emptyDir:
      medium: Memory
      sizeLimit: 1Mi
  - name: tmp
    emptyDir:
      sizeLimit: {{ ternary $b.drill.scratchSize "256Mi" $drill | quote }}
  - name: backup
    persistentVolumeClaim:
      claimName: {{ include "launchway.backupClaim" $root | quote }}
      {{- if $drill }}
      readOnly: true
      {{- end }}
  {{- if and (not $drill) (eq $v.blobs.type "pvc") }}
  - name: blobs
    persistentVolumeClaim:
      claimName: {{ include "launchway.blobClaim" $root | quote }}
      readOnly: true
  {{- end }}
  {{- if $bundles }}
  - name: git-bundles
    persistentVolumeClaim:
      claimName: {{ include "launchway.bundleClaim" $root | quote }}
      readOnly: true
  {{- end }}
{{- end -}}
