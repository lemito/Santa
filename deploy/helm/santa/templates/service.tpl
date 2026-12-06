apiVersion: v1
kind: Service
metadata:
  name: {{ include "santa.fullname" . }}
  namespace: {{ .Release.Namespace }}
  labels:
    {{- include "santa.labels" . | nindent 4 }}
spec:
  type: ClusterIP
  ports:
    - name: http
      port: {{ .Values.service.port }}
      targetPort: {{ .Values.service.targetPort }}
      protocol: TCP
  selector:
    {{- include "santa.selectorLabels" . | nindent 4 }}
    app.kubernetes.io/component: web
