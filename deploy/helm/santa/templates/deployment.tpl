apiVersion: apps/v1
kind: Deployment
metadata:
  name: {{ include "santa.fullname" . }}
  namespace: {{ .Release.Namespace }}
  labels:
    {{- include "santa.labels" . | nindent 4 }}
  {{- with .Values.podAnnotations }}
  annotations:
    {{- toYaml . | nindent 4 }}
  {{- end }}
spec:
  replicas: {{ .Values.replicaCount }}
  selector:
    matchLabels:
      {{- include "santa.selectorLabels" . | nindent 6 }}
  template:
    metadata:
      labels:
        {{- include "santa.selectorLabels" . | nindent 8 }}
        {{- with .Values.podLabels }}
        {{- toYaml . | nindent 8 }}
        {{- end }}
    spec:
      serviceAccountName: {{ include "santa.serviceAccountName" . }}
      automountServiceAccountToken: false
      terminationGracePeriodSeconds: 20
      {{- with .Values.image.pullSecrets }}
      imagePullSecrets:
        {{- range . }}
        - name: {{ . }}
        {{- end }}
      {{- end }}
      securityContext:
        {{- toYaml .Values.podSecurityContext | nindent 8 }}
      containers:
        - name: santa-go
          image: "{{ .Values.image.repository }}:{{ .Values.image.tag }}"
          imagePullPolicy: {{ .Values.image.pullPolicy }}
          command:
            - /usr/local/bin/santa-go
          ports:
            - name: http
              containerPort: 5080
              protocol: TCP
          env:
            - name: DATABASE_URL
              valueFrom:
                secretKeyRef:
                  name: {{ .Values.database.existingSecret }}
                  key: {{ .Values.database.urlKey }}
            - name: ASPNETCORE_ENVIRONMENT
              value: Production
            - name: SANTA_GO_SECURE_COOKIES
              value: "true"
            - name: SANTA_GO_PUBLIC_ORIGIN
              value: "https://{{ include "santa.firstHost" . }}"
            {{- with .Values.config.trustedProxies }}
            - name: SANTA_GO_TRUSTED_PROXIES
              value: {{ join "," . | quote }}
            {{- end }}
            - name: SANTA_GO_REQUEST_LIMIT
              value: {{ .Values.config.requestLimit | int | quote }}
            - name: SANTA_GO_MAX_HEADER_BYTES
              value: {{ .Values.config.maxHeaderBytes | int | quote }}
            - name: SANTA_GO_MAX_IN_FLIGHT_REQUESTS
              value: {{ .Values.config.maxInFlightRequests | int | quote }}
            - name: SANTA_GO_DRAW_CONCURRENCY
              value: {{ .Values.config.drawConcurrency | int | quote }}
            - name: SANTA_GO_RATE_LIMIT
              value: {{ .Values.config.rateLimit | int | quote }}
            - name: SANTA_GO_RATE_WINDOW
              value: {{ .Values.config.rateWindow | quote }}
            - name: SANTA_GO_SHUTDOWN_TIMEOUT
              value: {{ .Values.config.shutdownTimeout | quote }}
            - name: SANTA_GO_READ_HEADER_TIMEOUT
              value: {{ .Values.config.readHeaderTimeout | quote }}
            - name: SANTA_GO_READ_TIMEOUT
              value: {{ .Values.config.readTimeout | quote }}
            - name: SANTA_GO_WRITE_TIMEOUT
              value: {{ .Values.config.writeTimeout | quote }}
            - name: SANTA_GO_IDLE_TIMEOUT
              value: {{ .Values.config.idleTimeout | quote }}
          securityContext:
            {{- toYaml .Values.securityContext | nindent 12 }}
          readinessProbe:
            httpGet:
              path: /health/ready
              port: http
            initialDelaySeconds: 10
            periodSeconds: 10
            timeoutSeconds: 3
            failureThreshold: 6
          livenessProbe:
            httpGet:
              path: /health
              port: http
            initialDelaySeconds: 15
            periodSeconds: 20
            timeoutSeconds: 3
            failureThreshold: 3
          startupProbe:
            httpGet:
              path: /health/ready
              port: http
            periodSeconds: 5
            timeoutSeconds: 3
            failureThreshold: 30
          {{- if gt (len .Values.resources) 0 }}
          resources:
            {{- toYaml .Values.resources | nindent 12 }}
          {{- end }}
      {{- if gt (len .Values.nodeSelector) 0 }}
      nodeSelector:
        {{- toYaml .Values.nodeSelector | nindent 8 }}
      {{- end }}
      {{- if gt (len .Values.affinity) 0 }}
      affinity:
        {{- toYaml .Values.affinity | nindent 8 }}
      {{- end }}
      {{- if gt (len .Values.tolerations) 0 }}
      tolerations:
        {{- toYaml .Values.tolerations | nindent 8 }}
      {{- end }}
