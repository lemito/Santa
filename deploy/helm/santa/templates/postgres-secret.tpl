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
  {{ .Values.database.urlKey }}: {{ printf "postgres://%s:" .Values.postgres.username }}{{ $password }}{{ printf "@%s:%d/%s?sslmode=disable" (include "santa.postgresName" .) (.Values.postgres.servicePort | int) .Values.postgres.database | quote }}
{{- end }}
