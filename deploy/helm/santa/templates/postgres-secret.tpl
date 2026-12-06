{{- if .Values.postgres.enabled }}
{{- $secretName := include "santa.databaseSecretName" . -}}
{{- $existing := lookup "v1" "Secret" .Release.Namespace $secretName -}}
{{- $password := "" -}}
{{- if $existing }}
{{- if not (hasKey $existing.data "postgres-password") }}
{{- fail (printf "Secret %q exists but is missing required key %q" $secretName "postgres-password") }}
{{- end }}
{{- $password = index $existing.data "postgres-password" | b64dec -}}
{{- else }}
{{- $password = randAlphaNum 32 -}}
{{- end }}
{{- $databaseURL := printf "postgres://%s:%s@%s:%d/%s?sslmode=disable" (.Values.postgres.username | urlquery) ($password | urlquery) (include "santa.postgresName" .) (.Values.postgres.servicePort | int) (.Values.postgres.database | urlquery) -}}
apiVersion: v1
kind: Secret
metadata:
  name: {{ $secretName }}
  namespace: {{ .Release.Namespace }}
  labels:
    {{- include "santa.labels" . | nindent 4 }}
type: Opaque
stringData:
  postgres-password: {{ $password | quote }}
  {{ .Values.database.urlKey }}: {{ $databaseURL | quote }}
{{- end }}
