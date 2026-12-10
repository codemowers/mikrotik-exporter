{{- define "mikrotik-exporter.name" -}}
{{- .Release.Name | trunc 63 | trimSuffix "-" -}}
{{- end -}}

{{- define "mikrotik-exporter.selector" -}}
{{- if .Values.legacySelector -}}
{{- if ne .Release.Name "mikrotik-exporter" -}}
{{- fail "legacySelector requires release name mikrotik-exporter" -}}
{{- end -}}
{{- end -}}
app.kubernetes.io/name: mikrotik-exporter
{{- if not .Values.legacySelector }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}
{{- end -}}

{{- define "mikrotik-exporter.image" -}}
{{- if and .Values.imageRegistry (not (contains "/" .Values.image)) -}}
{{- printf "%s/%s" (trimSuffix "/" .Values.imageRegistry) .Values.image -}}
{{- else -}}
{{- .Values.image -}}
{{- end -}}
{{- end -}}
