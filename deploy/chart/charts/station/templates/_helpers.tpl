{{- define "station.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 40 | trimSuffix "-" -}}
{{- end -}}

{{- define "station.fullname" -}}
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

{{- define "station.selectorLabels" -}}
app.kubernetes.io/name: {{ include "station.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/component: station
{{- end -}}

{{- define "station.labels" -}}
{{ include "station.selectorLabels" . }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
app.kubernetes.io/part-of: launchway
helm.sh/chart: {{ printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end -}}

{{/* An image, refused unless it names a digest. */}}
{{- define "station.image" -}}
{{- $ref := . -}}
{{- if not (kindIs "string" $ref) -}}{{- fail "an image is a string: registry/repository[:tag]@sha256:<digest>" -}}{{- end -}}
{{- if not (regexMatch "^[a-z0-9]+([._-][a-z0-9]+)*(:[0-9]+)?(/[a-z0-9]+([._-][a-z0-9]+)*)+(:[A-Za-z0-9_][A-Za-z0-9._-]{0,127})?@sha256:[0-9a-f]{64}$" $ref) -}}
{{- fail (printf "the image %q is not named by digest: use registry/repository[:tag]@sha256:<64 hex digits> (no bare tag, no default)" $ref) -}}
{{- end -}}
{{- if regexMatch ":latest@" $ref -}}{{- fail (printf "the image %q uses the tag latest, which names nothing in particular: name a version" $ref) -}}{{- end -}}
{{- $ref -}}
{{- end -}}

{{- define "station.secretRef" -}}
{{- $r := .ref -}}
{{- if or (not (kindIs "map" $r)) (not $r.name) (not $r.key) -}}
{{- fail (printf "%s: name the Secret you made, as {name: ..., key: ...}; the chart makes no secret and takes none as a value" .what) -}}
{{- end -}}
{{- end -}}

{{- define "station.containerSecurityContext" -}}
privileged: false
allowPrivilegeEscalation: false
readOnlyRootFilesystem: true
runAsNonRoot: true
capabilities:
  drop: ["ALL"]
{{- end -}}

{{/* fsGroup gives the program its volume. OnRootMismatch keeps the kubelet from widening the mode of the private state directory the
     program made inside it (the program refuses a state directory others may read or write). */}}
{{- define "station.podSecurityContext" -}}
runAsNonRoot: true
runAsUser: {{ .Values.podSecurity.runAsUser }}
runAsGroup: {{ .Values.podSecurity.runAsGroup }}
fsGroup: {{ .Values.podSecurity.runAsGroup }}
fsGroupChangePolicy: OnRootMismatch
seccompProfile:
  type: RuntimeDefault
{{- end -}}

{{/* What is wrong with a namespace as the step namespace, as text; empty when nothing is. The chart lays a deny-all policy over every pod
     of that namespace and lets a Station create pods in it, so it must be a namespace made for steps alone: not one of the cluster's
     (kube-system would lose its DNS), not the release's own (a Station that can create pods where the platform runs could mount any
     Secret there), not one the operator listed in forbiddenNamespaces (the platform's, when this chart is installed alone, and any
     namespace that holds secrets), and, when the cluster can be asked (.object is what lookup returned: empty in helm template and in
     tools that do not talk to the cluster: .asked says whether the cluster answered, so a namespace that is not there is told from a
     cluster that was not asked), one the operator prepared on purpose: the Pod Security label of executor.kubernetes.stepPodSecurity
     (restricted unless baseline is chosen), and the label launchway/steps "true". */}}
{{- define "station.stepNamespaceProblem" -}}
{{- $ns := .ns -}}
{{- $level := .level | default "restricted" -}}
{{- if not $ns -}}
executor.kubernetes.namespace is required with executor.kubernetes.enabled: the namespace step pods are made in, a namespace of its own
{{- else if or (has $ns (list "kube-system" "kube-public" "kube-node-lease" "default")) (hasPrefix "kube-" $ns) -}}
{{ printf "the step namespace %s is a namespace of the cluster: the chart denies every pod of it all traffic, which would cut off what the cluster runs there" $ns }}
{{- else if eq $ns .release -}}
{{ printf "the step namespace is the release's own namespace (%s): a Station that can create pods there can mount any Secret there. Name a namespace for steps alone" $ns }}
{{- else if has $ns (.forbidden | default list) -}}
{{ printf "the step namespace %s is in forbiddenNamespaces: it is the platform's, or holds secrets" $ns }}
{{- else if and .asked (not .object) -}}
{{ printf "the namespace %s does not exist in the cluster. Make it first, and set the labels pod-security.kubernetes.io/enforce: %s and launchway/steps: \"true\" on it" $ns $level }}
{{- else if .object -}}
{{- $labels := dig "metadata" "labels" dict .object -}}
{{- if ne (get $labels "pod-security.kubernetes.io/enforce") $level -}}
{{ printf "the namespace %s lacks the label pod-security.kubernetes.io/enforce: %s. Steps run only in a namespace that enforces the %s Pod Security standard (executor.kubernetes.stepPodSecurity)" $ns $level $level }}
{{- else if ne (get $labels "launchway/steps") "true" -}}
{{ printf "the namespace %s lacks the label launchway/steps: \"true\", which you set on purpose: the chart lays a deny-all policy over every pod of the namespace it is given, and never over one that was not prepared for steps" $ns }}
{{- end -}}
{{- end -}}
{{- end -}}

{{/* The namespace the step pods are made in: no default, and refused (stepNamespaceProblem) unless it is a namespace for steps. */}}
{{- define "station.executorNamespace" -}}
{{- $ns := .Values.executor.kubernetes.namespace -}}
{{- $found := dict -}}
{{- if $ns -}}{{- $found = lookup "v1" "Namespace" "" $ns -}}{{- end -}}
{{- /* The cluster answered when it knows kube-system, which every cluster has; in helm template and tools that do not talk to it lookup is empty for everything. */ -}}
{{- $asked := not (empty (lookup "v1" "Namespace" "" "kube-system")) -}}
{{- $problem := include "station.stepNamespaceProblem" (dict "ns" $ns "level" .Values.executor.kubernetes.stepPodSecurity "release" .Release.Namespace "forbidden" .Values.executor.kubernetes.forbiddenNamespaces "object" $found "asked" $asked) -}}
{{- if $problem -}}{{- fail $problem -}}{{- end -}}
{{- $ns -}}
{{- end -}}

{{/* A peer of 0.0.0.0/0 or ::/0 is every address: refused for a place the Station must reach (the server, the API). */}}
{{- define "station.refuseEveryAddress" -}}
{{- range .peers -}}
{{- if and .cidr (hasSuffix "/0" .cidr) -}}{{- fail (printf "%s: the peer %s is every address; name the place" $.what .cidr) -}}{{- end -}}
{{- end -}}
{{- end -}}

{{- define "station.validate" -}}
{{- $v := .Values -}}
{{- $_ := include "station.image" $v.image -}}
{{- $_ = include "station.image" $v.helperImage -}}
{{- if not (regexMatch "^https://[A-Za-z0-9.-]+(:[0-9]+)?$" ($v.server.url | default "")) -}}
{{- fail "server.url must be https://host[:port]: a Station refuses a server that is not https" -}}
{{- end -}}
{{- if not $v.server.organization -}}{{- fail "server.organization is required: the slug of the Organization to join" -}}{{- end -}}
{{- if $v.join.enabled -}}{{- include "station.secretRef" (dict "ref" $v.join.codeSecret "what" "join.codeSecret") -}}{{- end -}}
{{- if $v.ca.configMap.name -}}{{- if not $v.ca.configMap.key -}}{{- fail "ca.configMap needs a key" -}}{{- end -}}{{- end -}}
{{- if $v.secretStores.enabled -}}
{{- include "station.secretRef" (dict "ref" $v.secretStores.secret "what" "secretStores.secret") -}}
{{- if not $v.secretStores.ceiling.rules -}}{{- fail "secretStores.ceiling.rules is required with secretStores.enabled: a Station with stores and no ceiling would read whatever the server asks for" -}}{{- end -}}
{{- end -}}
{{- $np := $.Values.global.networkPolicy -}}
{{- if $np.enabled -}}
{{- if not (has $np.provider (list "kubernetes" "cilium")) -}}{{- fail "global.networkPolicy.provider is kubernetes or cilium" -}}{{- end -}}
{{- if not $v.networkPolicy.serverPeers -}}{{- fail "networkPolicy.serverPeers is required: the peers (a CIDR, or a namespace and pod labels) the server's public address is reached at" -}}{{- end -}}
{{- $_ = include "station.refuseEveryAddress" (dict "peers" $v.networkPolicy.serverPeers "what" "networkPolicy.serverPeers") -}}
{{- $_ = include "station.refuseEveryAddress" (dict "peers" $v.networkPolicy.apiPeers "what" "networkPolicy.apiPeers") -}}
{{- if and $v.executor.kubernetes.enabled (not $v.networkPolicy.apiPeers) -}}{{- fail "networkPolicy.apiPeers is required with executor.kubernetes.enabled: the Kubernetes API's address" -}}{{- end -}}
{{- end -}}
{{- if not $v.executor.kubernetes.enabled -}}
{{- fail "executor.kubernetes.enabled must be true: `station run` takes work only with an executor, and the container executor needs a container runtime socket that a pod does not have. Set executor.kubernetes.enabled and executor.kubernetes.namespace" -}}
{{- end -}}
{{- $_ = include "station.executorNamespace" . -}}
{{- $_ = include "station.stepEgress" . -}}
{{- if not (regexMatch "^/[A-Za-z0-9_./-]+$" ($v.gitProgram | default "")) -}}{{- fail "gitProgram must be the absolute path of the git program in the Station's image (the image of this repository has /usr/bin/git)" -}}{{- end -}}
{{- end -}}
