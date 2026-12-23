{{/* Traffic rules, written once and rendered for the one authority the installation chose: standard NetworkPolicy, or Cilium's
     CiliumNetworkPolicy. A peer is {cidr, except} or {namespace, podLabels},
     and for Cilium's rules {entity: ingress}, the identity of traffic that comes through Cilium's own gateway; a port is {port, protocol}. */}}

{{- define "launchway.k8sPeers" -}}
{{- range . }}
{{- if .entity }}{{ fail "a peer {entity: ...} is understood by Cilium's rules only (global.networkPolicy.provider: cilium)" }}
{{- else if .cidr }}
- ipBlock:
    cidr: {{ .cidr | quote }}
    {{- with .except }}
    except:
      {{- range . }}
      - {{ . | quote }}
      {{- end }}
    {{- end }}
{{- else }}
- namespaceSelector:
    matchLabels:
      kubernetes.io/metadata.name: {{ .namespace | quote }}
  {{- with .podLabels }}
  podSelector:
    matchLabels:
      {{- toYaml . | nindent 6 }}
  {{- end }}
{{- end }}
{{- end }}
{{- end -}}

{{- define "launchway.k8sPorts" -}}
{{- range . }}
- protocol: {{ .protocol | default "TCP" }}
  port: {{ .port }}
{{- end }}
{{- end -}}

{{/* One Cilium rule for each peer: the selectors of one rule are alternatives, so a peer of each kind is its own rule. */}}
{{- define "launchway.ciliumRules" -}}
{{- $dir := .dir -}}
{{- $ports := .ports -}}
{{- range .peers }}
{{- if .entity }}
- {{ $dir }}Entities:
    - {{ .entity | quote }}
{{- else if .cidr }}
- {{ $dir }}CIDRSet:
    - cidr: {{ .cidr | quote }}
      {{- with .except }}
      except:
        {{- range . }}
        - {{ . | quote }}
        {{- end }}
      {{- end }}
{{- else }}
- {{ $dir }}Endpoints:
    - matchLabels:
        "k8s:io.kubernetes.pod.namespace": {{ .namespace | quote }}
        {{- range $k, $v := .podLabels }}
        {{ printf "k8s:%s" $k | quote }}: {{ $v | quote }}
        {{- end }}
{{- end }}
  toPorts:
    - ports:
        {{- range $ports }}
        - port: {{ .port | quote }}
          protocol: {{ .protocol | default "TCP" }}
        {{- end }}
{{- end }}
{{- end -}}

{{/* A policy for the pods of one component: .ingress and .egress are lists of {peers, ports}; DNS is added to the egress. .annotations
     (optional) is for a policy that is a hook. Anything
     not listed is refused (with the namespace's default deny, for every other pod too). */}}
{{- define "launchway.policy" -}}
{{- $root := .root -}}
{{- $g := $root.Values.global.networkPolicy -}}
{{- $dns := dict "peers" (list (dict "namespace" $g.dns.namespace "podLabels" $g.dns.podLabels)) "ports" (list (dict "port" 53 "protocol" "UDP") (dict "port" 53 "protocol" "TCP")) -}}
{{- $egress := prepend .egress $dns -}}
{{- if eq $g.provider "cilium" }}
apiVersion: cilium.io/v2
kind: CiliumNetworkPolicy
metadata:
  name: {{ .name }}
  labels:
    {{- include "launchway.labels" (dict "root" $root "component" .component) | nindent 4 }}
  {{- with .annotations }}
  annotations:
    {{- toYaml . | nindent 4 }}
  {{- end }}
spec:
  endpointSelector:
    matchLabels:
      {{- include "launchway.selectorLabels" (dict "root" $root "component" .component) | nindent 6 }}
  {{- if .ingress }}
  ingress:
    {{- range .ingress }}
    {{- include "launchway.ciliumRules" (dict "dir" "from" "peers" .peers "ports" .ports) | trim | nindent 4 }}
    {{- end }}
  {{- else }}
  ingress:
    - {}
  {{- end }}
  egress:
    {{- range $egress }}
    {{- include "launchway.ciliumRules" (dict "dir" "to" "peers" .peers "ports" .ports) | trim | nindent 4 }}
    {{- end }}
{{- else }}
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: {{ .name }}
  labels:
    {{- include "launchway.labels" (dict "root" $root "component" .component) | nindent 4 }}
  {{- with .annotations }}
  annotations:
    {{- toYaml . | nindent 4 }}
  {{- end }}
spec:
  podSelector:
    matchLabels:
      {{- include "launchway.selectorLabels" (dict "root" $root "component" .component) | nindent 6 }}
  policyTypes: [Ingress, Egress]
  {{- if .ingress }}
  ingress:
    {{- range .ingress }}
    - from:
        {{- include "launchway.k8sPeers" .peers | trim | nindent 8 }}
      ports:
        {{- include "launchway.k8sPorts" .ports | trim | nindent 8 }}
    {{- end }}
  {{- else }}
  ingress: []
  {{- end }}
  egress:
    {{- range $egress }}
    - to:
        {{- include "launchway.k8sPeers" .peers | trim | nindent 8 }}
      ports:
        {{- include "launchway.k8sPorts" .ports | trim | nindent 8 }}
    {{- end }}
{{- end }}
{{- end -}}

{{/* The namespace's default deny, for the pods of every part. */}}
{{- define "launchway.defaultDeny" -}}
{{- $g := .Values.global.networkPolicy -}}
{{- if eq $g.provider "cilium" }}
apiVersion: cilium.io/v2
kind: CiliumNetworkPolicy
metadata:
  name: {{ include "launchway.fullname" . }}-default-deny
  labels:
    {{- include "launchway.labels" (dict "root" . "component" "policy") | nindent 4 }}
spec:
  endpointSelector: {}
  ingress:
    - {}
  egress:
    - {}
{{- else }}
apiVersion: networking.k8s.io/v1
kind: NetworkPolicy
metadata:
  name: {{ include "launchway.fullname" . }}-default-deny
  labels:
    {{- include "launchway.labels" (dict "root" . "component" "policy") | nindent 4 }}
spec:
  podSelector: {}
  policyTypes: [Ingress, Egress]
{{- end }}
{{- end -}}
