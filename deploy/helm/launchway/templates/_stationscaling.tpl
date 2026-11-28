{{/* The built-in Station pool autoscaler (runner.stationScaling): the pools it looks after, as JSON.
     The chart's own Stations are one pool (a Deployment); extraPools are workloads you run yourself. */}}
{{- define "launchway.stationScalingPools" -}}
{{- $ss := .Values.runner.stationScaling -}}
{{- $pools := list -}}
{{- if .Values.runner.enabled -}}
{{- $pools = append $pools (dict "name" ($ss.pool | default "default") "kind" "Deployment" "target" (printf "%s-runner" (include "launchway.fullname" .)) "min" (int $ss.minReplicas) "max" (int $ss.maxReplicas) "concurrency" (int .Values.runner.concurrency)) -}}
{{- end -}}
{{- range $ss.extraPools | default list -}}
{{- $pools = append $pools (dict "name" (toString .name) "kind" (.kind | default "Deployment") "target" (toString .target) "min" (int (.minReplicas | default 0)) "max" (int (.maxReplicas | default 1)) "concurrency" (int (.concurrency | default 1))) -}}
{{- end -}}
{{- toJson $pools -}}
{{- end -}}

{{/* Checks that run when runner.stationScaling is on. */}}
{{- define "launchway.validateStationScaling" -}}
{{- $ss := .Values.runner.stationScaling | default dict -}}
{{- $on := 0 -}}
{{- if (.Values.runner.autoscaling).enabled }}{{ $on = add1 $on }}{{ end -}}
{{- if ((.Values.runner.queueScaling).keda).enabled }}{{ $on = add1 $on }}{{ end -}}
{{- if $ss.enabled }}{{ $on = add1 $on }}{{ end -}}
{{- if gt $on 1 -}}
{{- fail "\n\nMore than one of runner.autoscaling, runner.queueScaling.keda and runner.stationScaling is enabled: only one thing may set the Stations' replica count. Turn the others off.\n" -}}
{{- end -}}
{{- if $ss.enabled -}}
{{- $pools := include "launchway.stationScalingPools" . | fromJsonArray -}}
{{- if not $pools -}}
{{- fail "\n\nrunner.stationScaling.enabled has no pool to scale: runner.enabled is false and runner.stationScaling.extraPools is empty.\n" -}}
{{- end -}}
{{- $seen := dict -}}
{{- range $pools -}}
{{- if hasKey $seen .name }}{{ fail (printf "runner.stationScaling: pool %s is listed twice" .name) }}{{ end -}}
{{- $_ := set $seen .name true -}}
{{- if not (has .kind (list "Deployment" "StatefulSet")) }}{{ fail (printf "runner.stationScaling.extraPools: %s: kind is Deployment or StatefulSet" .name) }}{{ end -}}
{{- if not .target }}{{ fail (printf "runner.stationScaling.extraPools: %s needs a target, the name of the workload" .name) }}{{ end -}}
{{- if or (lt (int .min) 0) (lt (int .max) 1) (gt (int .min) (int .max)) -}}
{{- fail (printf "runner.stationScaling: pool %s needs 0 <= minReplicas <= maxReplicas, and maxReplicas of at least 1" .name) -}}
{{- end -}}
{{- end -}}
{{- end -}}
{{- end -}}
