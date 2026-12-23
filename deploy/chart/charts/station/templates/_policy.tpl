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

{{/* The first n bits of two lists of numbers (each item of width w bits) are equal: "1", or "" when they differ. */}}
{{- define "station.sameBits" -}}
{{- $same := true -}}
{{- range $i, $x := .a -}}
{{- $bits := sub (int $.n) (mul $i (int $.w)) -}}
{{- if gt $bits (int $.w) -}}{{- $bits = int $.w -}}{{- end -}}
{{- if gt $bits 0 -}}
{{- $block := int64 1 -}}
{{- range until (int (sub $.w $bits)) -}}{{- $block = mul $block 2 -}}{{- end -}}
{{- if ne (div $x $block) (div (index $.b $i) $block) -}}{{- $same = false -}}{{- end -}}
{{- end -}}
{{- end -}}
{{- if $same -}}1{{- end -}}
{{- end -}}

{{/* An address as its numbers: four octets for IPv4, eight hextets for IPv6 (the "::" filled in). */}}
{{- define "station.addressNumbers" -}}
{{- $a := . -}}
{{- if contains ":" $a -}}
{{- $halves := splitList "::" $a -}}
{{- $left := list -}}{{- $right := list -}}
{{- range (splitList ":" (index $halves 0)) -}}{{- if . -}}{{- $left = append $left (int64 (printf "0x%s" .)) -}}{{- end -}}{{- end -}}
{{- if gt (len $halves) 1 -}}
{{- range (splitList ":" (index $halves 1)) -}}{{- if . -}}{{- $right = append $right (int64 (printf "0x%s" .)) -}}{{- end -}}{{- end -}}
{{- end -}}
{{- $out := $left -}}
{{- range until (int (sub 8 (add (len $left) (len $right)))) -}}{{- $out = append $out (int64 0) -}}{{- end -}}
{{- toJson (concat $out $right) -}}
{{- else -}}
{{- $out := list -}}
{{- range (splitList "." $a) -}}{{- $out = append $out (int64 .) -}}{{- end -}}
{{- toJson $out -}}
{{- end -}}
{{- end -}}

{{/* The egress rules of the step namespace as the operator wrote them, made safe, as JSON. The addresses a step must never reach are the
     cloud metadata services and the link-local ranges: 169.254.0.0/16 (the common metadata address 169.254.169.254), 168.63.129.16 and
     100.100.100.200 (two other clouds'), fd00:ec2::254, fd00:ec2::23, fd20:ce::254 and fe80::/10. For each of them, a network of the operator's that contains it has
     it put in its except, whatever the operator wrote, and a network inside it is refused. A prefix shorter than /8 (IPv6: /16) is refused
     unless the rule carries an except. What the operator's except must still hold (the nodes, the API server, the pods, the services,
     the database) the chart cannot know. */}}
{{- define "station.stepEgress" -}}
{{- $metadata := list (dict "address" "169.254.0.0" "bits" 16) (dict "address" "168.63.129.16" "bits" 32) (dict "address" "100.100.100.200" "bits" 32) (dict "address" "fd00:ec2::254" "bits" 128) (dict "address" "fd00:ec2::23" "bits" 128) (dict "address" "fd20:ce::254" "bits" 128) (dict "address" "fe80::" "bits" 10) -}}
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
{{- /* Canonical forms only, so that the chart and the cluster read one network: IPv4 is dotted decimal with no leading zero (0169 is
       octal to one and decimal to another); IPv6 is lowercase hexadecimal groups, at most four digits each, with no dotted tail (the
       IPv4-mapped forms are refused: write the IPv4 network, whose metadata addresses the chart knows). */ -}}
{{- if $v6 -}}
{{- if not (regexMatch "^[0-9a-f:]+/[0-9]+$" $cidr) -}}{{- fail (printf "executor.kubernetes.stepNetwork.egress: %s is not a canonical IPv6 network: lowercase hexadecimal groups, no dotted tail (an IPv4-mapped form such as ::ffff:169.254.169.254 is refused: write the IPv4 network)" $cidr) -}}{{- end -}}
{{- if or (regexMatch "[0-9a-f]{5}" $cidr) (gt (len (splitList "::" $cidr)) 2) (gt $p 128) -}}{{- fail (printf "executor.kubernetes.stepNetwork.egress: %s is not a canonical IPv6 network" $cidr) -}}{{- end -}}
{{- else -}}
{{- if not (regexMatch "^((0|[1-9][0-9]{0,2})\\.){3}(0|[1-9][0-9]{0,2})/[0-9]+$" $cidr) -}}{{- fail (printf "executor.kubernetes.stepNetwork.egress: %s is not a canonical IPv4 network: dotted decimal, no leading zero in an octet" $cidr) -}}{{- end -}}
{{- if gt $p 32 -}}{{- fail (printf "executor.kubernetes.stepNetwork.egress: %s has a prefix longer than 32" $cidr) -}}{{- end -}}
{{- range (splitList "." (regexReplaceAll "/.*$" $cidr "")) -}}{{- if gt (int .) 255 -}}{{- fail (printf "executor.kubernetes.stepNetwork.egress: %s has an octet above 255" $cidr) -}}{{- end -}}{{- end -}}
{{- end -}}
{{- if and (not $except) (or (and $v6 (lt $p 16)) (and (not $v6) (lt $p 8))) -}}
{{- fail (printf "executor.kubernetes.stepNetwork.egress: the peer %s is too wide (shorter than /8, IPv6 /16); give the networks of the cluster in except, or name the place" $cidr) -}}
{{- end -}}
{{- $net := include "station.addressNumbers" (regexReplaceAll "/.*$" $cidr "") | fromJsonArray -}}
{{- $w := ternary 16 8 $v6 -}}
{{- if $v6 -}}
{{- if ne (len $net) 8 -}}{{- fail (printf "executor.kubernetes.stepNetwork.egress: %s is not a canonical IPv6 network" $cidr) -}}{{- end -}}
{{- if and (ge $p 96) (eq (int (index $net 5)) 65535) (eq (add (int (index $net 0)) (int (index $net 1)) (int (index $net 2)) (int (index $net 3)) (int (index $net 4))) 0) -}}
{{- fail (printf "executor.kubernetes.stepNetwork.egress: %s is an IPv4-mapped network: write the IPv4 network" $cidr) -}}
{{- end -}}
{{- end -}}
{{- range $m := $metadata -}}
{{- if eq (contains ":" $m.address) $v6 -}}
{{- $target := include "station.addressNumbers" $m.address | fromJsonArray -}}
{{- $n := $m.bits -}}
{{- if lt $p $n -}}{{- $n = $p -}}{{- end -}}
{{- if include "station.sameBits" (dict "a" $net "b" $target "n" $n "w" $w) -}}
{{- if lt $p $m.bits -}}
{{- $except = append $except (printf "%s/%d" $m.address (int $m.bits)) -}}
{{- else -}}
{{- fail (printf "executor.kubernetes.stepNetwork.egress: %s is equal to or inside %s/%d, where the cloud's metadata service or a link-local address is; a step may not reach it" $cidr $m.address (int $m.bits)) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- $peers = append $peers (dict "cidr" $cidr "except" ($except | uniq)) -}}
{{- end -}}
{{- end -}}
{{- $out = append $out (dict "peers" $peers "ports" $rule.ports) -}}
{{- end -}}
{{- $out | toJson -}}
{{- end -}}
