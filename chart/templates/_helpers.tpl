{{- define "k0s-upgrader.name" -}}
{{- .Chart.Name -}}
{{- end -}}

{{- define "k0s-upgrader.labels" -}}
app.kubernetes.io/name: {{ include "k0s-upgrader.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end -}}

{{- define "k0s-upgrader.selector" -}}
app.kubernetes.io/name: {{ include "k0s-upgrader.name" . }}
{{- end -}}
