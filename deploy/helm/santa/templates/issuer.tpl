{{- if and .Values.ingress.enabled .Values.certManager.enabled .Values.certManager.createIssuer }}
apiVersion: cert-manager.io/v1
kind: {{ .Values.certManager.issuerRef.kind }}
metadata:
  name: {{ .Values.certManager.issuerRef.name }}
  {{- if eq .Values.certManager.issuerRef.kind "Issuer" }}
  namespace: {{ .Release.Namespace }}
  {{- end }}
  labels:
    {{- include "santa.labels" . | nindent 4 }}
spec:
  acme:
    email: {{ .Values.certManager.acme.email | quote }}
    server: {{ .Values.certManager.acme.server | quote }}
    privateKeySecretRef:
      name: {{ .Values.certManager.acme.privateKeySecretName }}
    solvers:
      - http01:
          ingress:
            ingressClassName: {{ .Values.ingress.className | quote }}
{{- end }}