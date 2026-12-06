{{- if gt (.Values.database.maxIdleConns | int) (.Values.database.maxOpenConns | int) }}
{{- fail "database.maxIdleConns must not exceed database.maxOpenConns" }}
{{- end }}