{{/* vim: set filetype=mustache: */}}
{{/*
Expand the name of the chart.
*/}}
{{- define "localpv.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{/*
Create a default fully qualified localpv provisioner name.
We truncate at 63 chars because some Kubernetes name fields are limited to this (by the DNS naming spec).
If release name contains chart name it will be used as a full name.
*/}}
{{- define "localpv.fullname" -}}
{{- if .Values.fullnameOverride -}}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- $name := default .Chart.Name .Values.nameOverride -}}
{{- if contains $name .Release.Name -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" -}}
{{- end -}}
{{- end -}}
{{- end -}}

{{/*
Create chart name and version as used by the chart label.
*/}}
{{- define "localpv.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" -}}
{{- end -}}


{{/*
Meta labels
*/}}
{{- define "localpv.common.metaLabels" -}}
chart: {{ template "localpv.chart" . }}
heritage: {{ .Release.Service }}
{{- end -}}

{{/*
Selector labels
*/}}
{{- define "localpv.selectorLabels" -}}
app: {{ template "localpv.name" . }}
release: {{ .Release.Name }}
component: {{ .Values.localpv.name | quote }}
{{- end -}}

{{/*
Component labels
*/}}
{{- define "localpv.componentLabels" -}}
openebs.io/component-name: openebs-{{ .Values.localpv.name }}
{{- end -}}

{{/*
Common labels
*/}}
{{- define "localpv.labels" -}}
{{ include "localpv.common.metaLabels" . }}
{{ include "localpv.selectorLabels" . }}
{{ include "localpv.componentLabels" . }}
{{- end -}}

{{/*
Create the name of the service account to use
*/}}
{{- define "localpv.serviceAccountName" -}}
{{- if .Values.serviceAccount.create -}}
    {{ default (include "localpv.fullname" .) .Values.serviceAccount.name }}
{{- else -}}
    {{ default "default" .Values.serviceAccount.name }}
{{- end -}}
{{- end -}}

{{/*
Name of the ConfigMap used to record analytics install-event state for the
current Helm release.

Usage:
  {{ include "localpv.analyticsStateCM.name" . }}
*/}}
{{- define "localpv.analyticsStateCM.name" -}}
{{- printf "%s-analytics-state" (include "localpv.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{/*
Name of the Lease used by the provisioner to elect a single analytics
emitter in node-deployment mode.

Usage:
  {{ include "localpv.analyticsLease.name" . }}
*/}}
{{- define "localpv.analyticsLease.name" -}}
{{- printf "%s-analytics" (include "localpv.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{/*
Creates the tolerations based on the global tolerations, with early eviction
Usage:
{{ include "tolerations_with_early_eviction" . }}
*/}}
{{- define "tolerations_with_early_eviction" -}}
{{- if .Values.earlyEvictionTolerations }}
    {{- toYaml .Values.earlyEvictionTolerations | nindent 8 }}
{{- end }}
{{- if .Values.localpv.tolerations }}
    {{- toYaml .Values.localpv.tolerations | nindent 8 }}
{{- end }}
{{- end }}

{{/*
Creates the image URL ie registry/repository:tag

Registry resolution is tolerant of upgrades from chart versions that predate
.global.imageRegistry (for example v4.1.4, which had no `global` block and left
`registry` unset). Each registry source is normalised to a trimmed string
(an unset/null value becomes "") before precedence is applied, so a stripped
registry - e.g. under `helm upgrade --reuse-values` - no longer fails with
"invalid value; expected string".

  - override (globalImageRegistryOverride=true): .global.imageRegistry takes
    precedence over the image-local registry, falling back to the local one
    when the global registry is unset.
  - default  (globalImageRegistryOverride=false): the image-local registry
    takes precedence, falling back to .global.imageRegistry when the local
    one is unset (retains v4.4.0 behaviour where the global was the default).

If neither registry resolves (both unset), the image defaults to the docker.io
registry - matching the chart's default .global.imageRegistry - so upgrades that
dropped the value still render a fully-qualified reference rather than an
unprefixed one.
*/}}
{{- define "localpv.common.image" -}}
  {{- $global := .global | default dict -}}
  {{- $localRegistry := .imageRoot.registry | default "" | toString | trimSuffix "/" -}}
  {{- $globalRegistry := $global.imageRegistry | default "" | toString | trimSuffix "/" -}}
  {{- $registryName := "" -}}
  {{- if .override -}}
    {{- $registryName = $globalRegistry | default $localRegistry -}}
  {{- else -}}
    {{- $registryName = $localRegistry | default $globalRegistry -}}
  {{- end -}}
  {{- $registryName = $registryName | default "docker.io" -}}
  {{- $repositoryName := .imageRoot.repository -}}
  {{- $termination := .imageRoot.tag | toString -}}
  {{- printf "%s/%s:%s" $registryName $repositoryName $termination -}}
{{- end -}}

{{/*
Concatenates imagepullsecrets, outputs in ENV format and handles different formats (example - secret or - name: secret)
*/}}
{{- define "localpv.helper.pullSecrets" -}}
{{- $names := list -}}
{{- with .Values.global.imagePullSecrets -}}
  {{- range . -}}
    {{- if kindIs "map" . }}
      {{- if and (hasKey . "name") (not (empty .name)) -}}
        {{ $names = append $names .name }}
      {{- end -}}
    {{- else if not (empty .) -}}
      {{ $names = append $names . -}}
    {{- end -}}
  {{- end -}}
{{- end -}}
{{- with .Values.imagePullSecrets -}}
  {{- range . }}
    {{- if kindIs "map" . -}}
      {{- if and (hasKey . "name") (not (empty .name)) -}}
        {{- $names = append $names .name }}
      {{- end -}}
    {{- else if not (empty .) -}}
      {{- $names = append $names . -}}
    {{- end -}}
  {{- end -}}
{{- end -}}
{{- if $names }}
- name: OPENEBS_IO_IMAGE_PULL_SECRETS
  value: "{{ join "," ($names | uniq) }}"
{{- end -}}
{{- end -}}

{{/*
Concatenates imagepullsecrets and handles different formats (example - secret or - name: secret)
*/}}
{{- define "localpv.common.pullSecrets" -}}
{{- $names := list -}}
{{- with .Values.global.imagePullSecrets -}}
  {{- range . -}}
    {{- if kindIs "map" . }}
      {{- if and (hasKey . "name") (not (empty .name)) -}}
        {{ $names = append $names .name }}
      {{- end -}}
    {{- else if not (empty .) -}}
      {{ $names = append $names . -}}
    {{- end -}}
  {{- end -}}
{{- end -}}
{{- with .Values.imagePullSecrets -}}
  {{- range . }}
    {{- if kindIs "map" . -}}
      {{- if and (hasKey . "name") (not (empty .name)) -}}
        {{- $names = append $names .name }}
      {{- end -}}
    {{- else if not (empty .) -}}
      {{- $names = append $names . -}}
    {{- end -}}
  {{- end -}}
{{- end -}}
{{- $names = uniq $names -}}
{{- if $names -}}
  {{- range $names }}
- name: {{ . }}
  {{- end -}}
{{- end -}}
{{- end -}}

{{/*
The value of security.fips.<key>: global.security.fips.<key> when set, else security.fips.<key>, else false. Both are
booleans. Missing maps, e.g. with helm upgrade --reuse-values from a release before these values, count as unset.
*/}}
{{- define "localpv.fipsValue" -}}
{{- $v := dig "global" "security" "fips" .key nil .root.Values.AsMap -}}
{{- if not (kindIs "bool" $v) }}{{ $v = dig "security" "fips" .key false .root.Values.AsMap }}{{ end -}}
{{- $v -}}
{{- end -}}

{{/*
Whether the provisioner containers run in FIPS 140-3 mode: global.security.fips.enabled, else security.fips.enabled.
With it, the provisioner is also passed --supports-fips=true, so that it fails to start if it isn't in FIPS mode, and so
that images from before FIPS mode was supported fail on the unknown flag, rather than silently running without it.
*/}}
{{- define "localpv.fipsEnabled" -}}
{{- include "localpv.fipsValue" (dict "root" . "key" "enabled") -}}
{{- end -}}

{{/*
FIPS 140-3 mode of the provisioner containers. The image defaults to it, for both Go and OpenSSL (only the FIPS + base
providers), and when security.fips.enabled isn't set both run as without FIPS: GODEBUG=fips140=off and the image's
stock OpenSSL config.
global.security.fips.enabled takes precedence when set.
With FIPS mode, security.fips.enforced (or global.security.fips.enforced) sets GODEBUG=fips140=only instead.
*/}}
{{- define "localpv.fipsEnv" -}}
{{- $fips := eq (include "localpv.fipsEnabled" .) "true" -}}
{{- $enforced := eq (include "localpv.fipsValue" (dict "root" . "key" "enforced")) "true" -}}
- name: GODEBUG
  value: fips140={{ if not $fips }}off{{ else if $enforced }}only{{ else }}on{{ end }}
- name: OPENSSL_CONF
  value: /etc/pki/tls/openssl{{ if not $fips }}-no-fips{{ end }}.cnf
{{- end -}}
