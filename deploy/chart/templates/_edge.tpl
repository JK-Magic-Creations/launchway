{{/* Helpers of the edge proxy (edge-proxy.yaml). */}}

{{/* The groups of a network's address as numbers, joined by commas: four of 8 bits for IPv4, eight of 16 for IPv6. */}}
{{- define "launchway.addressGroups" -}}
{{- $groups := list -}}
{{- if and (contains ":" .) (contains "." .) }}{{ fail (printf "write the IPv4 address in %s as IPv4" .) }}{{ end -}}
{{- if contains ":" . -}}
{{- $halves := splitList "::" . -}}
{{- $head := compact (splitList ":" (index $halves 0)) -}}
{{- $tail := list -}}
{{- if eq (len $halves) 2 }}{{ $tail = compact (splitList ":" (index $halves 1)) }}{{ end -}}
{{- range $head }}{{ $groups = append $groups (int64 (printf "0x%s" .)) }}{{ end -}}
{{- range until (int (sub 8 (add (len $head) (len $tail)))) }}{{ $groups = append $groups 0 }}{{ end -}}
{{- range $tail }}{{ $groups = append $groups (int64 (printf "0x%s" .)) }}{{ end -}}
{{- else -}}
{{- range splitList "." . }}{{ $groups = append $groups (int64 .) }}{{ end -}}
{{- end -}}
{{- join "," $groups -}}
{{- end -}}

{{/* "yes" when the two networks, .a and .b, share an address: they agree on as many leading bits as the shorter prefix has. */}}
{{- define "launchway.networksOverlap" -}}
{{- $a := splitList "/" .a -}}
{{- $b := splitList "/" .b -}}
{{- if eq (contains ":" (index $a 0)) (contains ":" (index $b 0)) -}}
{{- $bits := min (int (index $a 1)) (int (index $b 1)) -}}
{{- $width := 8 -}}
{{- if contains ":" (index $a 0) }}{{ $width = 16 }}{{ end -}}
{{- $left := splitList "," (include "launchway.addressGroups" (index $a 0)) -}}
{{- $right := splitList "," (include "launchway.addressGroups" (index $b 0)) -}}
{{- $same := true -}}
{{- range $i, $group := $left -}}
{{- $take := int (min $width (max 0 (sub $bits (mul $i $width)))) -}}
{{- $unit := 1 -}}
{{- range until (int (sub $width $take)) }}{{ $unit = mul $unit 2 }}{{ end -}}
{{- if ne (div (int64 $group) $unit) (div (int64 (index $right $i)) $unit) }}{{ $same = false }}{{ end -}}
{{- end -}}
{{- if $same }}yes{{ end -}}
{{- end -}}
{{- end -}}
