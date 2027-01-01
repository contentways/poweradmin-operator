{{/*
Copyright 2026 Patrick Omland.
SPDX-License-Identifier: Apache-2.0
*/}}
{{- define "chart.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/* Keep the suffix intact and distinguish long names with a common prefix. */}}
{{- define "chart.resourceName" -}}
{{- $ctx := index . 0 -}}
{{- $suffix := index . 1 -}}
{{- $name := default $ctx.Chart.Name $ctx.Values.nameOverride -}}
{{- $base := $ctx.Release.Name -}}
{{- if not (contains $name $base) -}}
{{- $base = printf "%s-%s" $base $name -}}
{{- end -}}
{{- $base = default $base $ctx.Values.fullnameOverride -}}
{{- if gt (add (len $base) (len $suffix)) 63 -}}
{{- $prefix := trunc (int (sub 54 (len $suffix))) $base | trimSuffix "-" -}}
{{- $base = printf "%s-%s" $prefix (sha256sum $base | trunc 8) -}}
{{- end -}}
{{- printf "%s%s" $base $suffix -}}
{{- end }}

{{/* Preserve existing manager argument overrides when restricting Secret access. */}}
{{- define "chart.credentialsSecretName" -}}
{{- $name := default "poweradmin-credentials" (default dict .Values.poweradmin).credentialsSecretName -}}
{{- $args := .Values.controllerManager.manager.args -}}
{{- range $i, $arg := $args -}}
{{- if hasPrefix "--credentials-secret-name=" $arg -}}
{{- $name = trimPrefix "--credentials-secret-name=" $arg -}}
{{- else if eq $arg "--credentials-secret-name" -}}
{{- $name = index $args (int (add1 $i)) -}}
{{- end -}}
{{- end -}}
{{- if or (gt (len $name) 253) (not (regexMatch "^[a-z0-9]([-a-z0-9]*[a-z0-9])?([.][a-z0-9]([-a-z0-9]*[a-z0-9])?)*$" $name)) -}}
{{- fail "Invalid credentials Secret name" -}}
{{- end -}}
{{- $name -}}
{{- end }}

{{/*
Create chart name and version as used by the chart label.
*/}}
{{- define "chart.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
Common labels
*/}}
{{- define "chart.labels" -}}
helm.sh/chart: {{ include "chart.chart" . }}
{{ include "chart.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/*
Selector labels
*/}}
{{- define "chart.selectorLabels" -}}
app.kubernetes.io/name: {{ include "chart.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
Create the name of the service account to use
*/}}
{{- define "chart.serviceAccountName" -}}
{{- $default := (include "chart.resourceName" (list . "")) }}
{{- with .Values.serviceAccount }}
{{- if .create }}
{{- default $default .name }}
{{- else }}
{{- default "default" .name }}
{{- end }}
{{- end }}
{{- end }}
