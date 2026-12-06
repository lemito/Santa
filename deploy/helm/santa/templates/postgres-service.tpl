{{- if .Values.postgres.enabled }}
apiVersion: v1
kind: Service
metadata:
  name: {{ include "santa.postgresName" . }}
  namespace: {{ .Release.Namespace }}
  labels:
    {{- include "santa.labels" . | nindent 4 }}
    app.kubernetes.io/component: postgres
spec:
  type: ClusterIP
  ports:
    - name: postgres
      port: {{ .Values.postgres.servicePort }}
      targetPort: postgres
      protocol: TCP
  selector:
    {{- include "santa.selectorLabels" . | nindent 4 }}
    app.kubernetes.io/component: postgres
---
apiVersion: v1
kind: Service
metadata:
  name: {{ include "santa.postgresHeadlessName" . }}
  namespace: {{ .Release.Namespace }}
  labels:
    {{- include "santa.labels" . | nindent 4 }}
    app.kubernetes.io/component: postgres
spec:
  clusterIP: None
  ports:
    - name: postgres
      port: {{ .Values.postgres.servicePort }}
      targetPort: postgres
      protocol: TCP
  selector:
    {{- include "santa.selectorLabels" . | nindent 4 }}
    app.kubernetes.io/component: postgres
{{- end }}
