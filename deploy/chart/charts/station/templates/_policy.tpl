{{/* The egress rules of a policy, written once for the standard NetworkPolicy and for Cilium. .out is a list of {peers, ports}; a peer
     is {cidr, except} or {namespace, podLabels}; a port is {port, protocol}. */}}

{{- define "station.k8sEgress" -}}
{{- range . }}
- to:
    {{- range .peers }}
    {{- if .cidr }}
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
          {{- toYaml . | nindent 10 }}
      {{- end }}
    {{- end }}
    {{- end }}
  ports:
    {{- range .ports }}
    - protocol: {{ .protocol | default "TCP" }}
      port: {{ .port }}
    {{- end }}
{{- end }}
{{- end -}}

{{- define "station.ciliumEgress" -}}
{{- range . }}
{{- $ports := .ports }}
{{- range .peers }}
{{- if .cidr }}
- toCIDRSet:
    - cidr: {{ .cidr | quote }}
      {{- with .except }}
      except:
        {{- range . }}
        - {{ . | quote }}
        {{- end }}
      {{- end }}
{{- else }}
- toEndpoints:
    - matchLabels:
        "k8s:io.kubernetes.pod.namespace": {{ .namespace | quote }}
        {{- range $k, $pv := .podLabels }}
        {{ printf "k8s:%s" $k | quote }}: {{ $pv | quote }}
        {{- end }}
{{- end }}
  toPorts:
    - ports:
        {{- range $ports }}
        - port: {{ .port | quote }}
          protocol: {{ .protocol | default "TCP" }}
        {{- end }}
{{- end }}
{{- end }}
{{- end -}}

{{/* The DNS rule every policy of the chart starts with. */}}
{{- define "station.dnsEgress" -}}
{{- $g := .Values.global.networkPolicy -}}
{{- dict "peers" (list (dict "namespace" $g.dns.namespace "podLabels" $g.dns.podLabels)) "ports" (list (dict "port" 53 "protocol" "UDP") (dict "port" 53 "protocol" "TCP")) | toJson -}}
{{- end -}}
