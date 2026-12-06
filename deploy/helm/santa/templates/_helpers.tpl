{{- define "santa.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "santa.fullname" -}}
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

{{- define "santa.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "santa.labels" -}}
helm.sh/chart: {{ include "santa.chart" . }}
{{ include "santa.selectorLabels" . }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}

{{- define "santa.selectorLabels" -}}
app.kubernetes.io/name: {{ include "santa.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end -}}

{{- define "santa.serviceAccountName" -}}
{{- if .Values.serviceAccount.create -}}
{{- default (include "santa.fullname" .) .Values.serviceAccount.name -}}
{{- else -}}
{{- default "default" .Values.serviceAccount.name -}}
{{- end -}}
{{- end -}}

{{- define "santa.firstHost" -}}
{{- (index .Values.ingress.hosts 0).host -}}
{{- end -}}

{{- define "santa.postgresName" -}}
{{- printf "%s-postgres" (include "santa.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "santa.postgresHeadlessName" -}}
{{- printf "%s-headless" (include "santa.postgresName" .) | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "santa.databaseSecretName" -}}
{{- if .Values.postgres.enabled -}}
{{- printf "%s-database" (include "santa.fullname" .) | trunc 63 | trimSuffix "-" -}}
{{- else -}}
{{- .Values.database.existingSecret -}}
{{- end -}}
{{- end -}}
