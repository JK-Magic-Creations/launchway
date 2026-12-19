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

{{/* The egress rules of the step namespace as the operator wrote them, made safe, as JSON: every network that could reach the cloud's
     metadata service or a node's link-local address has those addresses taken out. A rule is refused (fail) when it names a network of
     a step's own link-local range (169.254.0.0/16, fe80::/10, fd00:ec2::254), when an IPv4 prefix shorter than /8 or an IPv6 prefix
     shorter than /16 has no except, or when an IPv6 prefix is neither ::/0 nor /16 or longer. A network that contains the link-local
     addresses gets them in its except, whatever the operator wrote: 169.254.0.0/16, and for ::/0 also fd00:ec2::254/128 and fe80::/10.
     What the operator's except must still hold (the nodes, the API server, the pods, the services, the database) the chart cannot know. */}}
{{- define "station.stepEgress" -}}
{{- $out := list -}}
{{- range $rule := .Values.executor.kubernetes.stepNetwork.egress -}}
{{- $peers := list -}}
{{- range $peer := $rule.peers -}}
{{- if not $peer.cidr -}}
{{- $peers = append $peers $peer -}}
{{- else -}}
{{- $cidr := $peer.cidr -}}
{{- $v6 := contains ":" $cidr -}}
{{- $p := int (regexFind "[0-9]+$" $cidr) -}}
{{- $except := $peer.except | default list -}}
{{- if $v6 -}}
{{- $low := lower $cidr -}}
{{- if or (hasPrefix "fe8" $low) (hasPrefix "fe9" $low) (hasPrefix "fea" $low) (hasPrefix "feb" $low) (hasPrefix "fd00:ec2:" $low) -}}
{{- fail (printf "executor.kubernetes.stepNetwork.egress: %s is a link-local or metadata address; a step may not reach it" $cidr) -}}
{{- end -}}
{{- if and (gt $p 0) (lt $p 16) -}}
{{- fail (printf "executor.kubernetes.stepNetwork.egress: the IPv6 network %s is too wide: use ::/0 with an except, or a prefix of /16 or longer" $cidr) -}}
{{- end -}}
{{- if and (eq $p 0) (not $except) -}}
{{- fail (printf "executor.kubernetes.stepNetwork.egress: the peer %s is every address; give the networks of the cluster in except, or name the place" $cidr) -}}
{{- end -}}
{{- if eq $p 0 -}}{{- $except = concat $except (list "fd00:ec2::254/128" "fe80::/10") -}}{{- end -}}
{{- else -}}
{{- $octets := splitList "." (regexReplaceAll "/.*$" $cidr "") -}}
{{- $ip := int64 0 -}}
{{- range $o := $octets -}}{{- $ip = add (mul $ip 256) (int64 $o) -}}{{- end -}}
{{- if lt $p 8 -}}
{{- if not $except -}}{{- fail (printf "executor.kubernetes.stepNetwork.egress: the peer %s is shorter than /8; give the networks of the cluster in except, or name the place" $cidr) -}}{{- end -}}
{{- end -}}
{{- if ge $p 16 -}}
{{- if eq (div $ip 65536) 43518 -}}{{- fail (printf "executor.kubernetes.stepNetwork.egress: %s is in 169.254.0.0/16, the link-local range where the cloud's metadata service is; a step may not reach it" $cidr) -}}{{- end -}}
{{- else -}}
{{- $block := int64 1 -}}
{{- range until (int (sub 32 $p)) -}}{{- $block = mul $block 2 -}}{{- end -}}
{{- if eq (div $ip $block) (div 2851995648 $block) -}}{{- $except = append $except "169.254.0.0/16" -}}{{- end -}}
{{- end -}}
{{- end -}}
{{- $peers = append $peers (dict "cidr" $cidr "except" ($except | uniq)) -}}
{{- end -}}
{{- end -}}
{{- $out = append $out (dict "peers" $peers "ports" $rule.ports) -}}
{{- end -}}
{{- $out | toJson -}}
{{- end -}}
