{{/*
Chart 名称，截断至 63 字符以满足 Kubernetes 名称长度限制。
*/}}
{{- define "prompts-glue.name" -}}
{{- default .Chart.Name .Values.nameOverride | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
完整 Release 名称，截断至 63 字符。
*/}}
{{- define "prompts-glue.fullname" -}}
{{- if .Values.fullnameOverride }}
{{- .Values.fullnameOverride | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- $name := default .Chart.Name .Values.nameOverride }}
{{- if contains $name .Release.Name }}
{{- .Release.Name | trunc 63 | trimSuffix "-" }}
{{- else }}
{{- printf "%s-%s" .Release.Name $name | trunc 63 | trimSuffix "-" }}
{{- end }}
{{- end }}
{{- end }}

{{/*
Chart 标签值。
*/}}
{{- define "prompts-glue.chart" -}}
{{- printf "%s-%s" .Chart.Name .Chart.Version | replace "+" "_" | trunc 63 | trimSuffix "-" }}
{{- end }}

{{/*
通用标签。
*/}}
{{- define "prompts-glue.labels" -}}
helm.sh/chart: {{ include "prompts-glue.chart" . }}
{{ include "prompts-glue.selectorLabels" . }}
{{- if .Chart.AppVersion }}
app.kubernetes.io/version: {{ .Chart.AppVersion | quote }}
{{- end }}
app.kubernetes.io/managed-by: {{ .Release.Service }}
{{- end }}

{{/*
Selector 标签。
*/}}
{{- define "prompts-glue.selectorLabels" -}}
app.kubernetes.io/name: {{ include "prompts-glue.name" . }}
app.kubernetes.io/instance: {{ .Release.Name }}
{{- end }}

{{/*
ServiceAccount 名称。
*/}}
{{- define "prompts-glue.serviceAccountName" -}}
{{- if .Values.serviceAccount.create }}
{{- default (include "prompts-glue.fullname" .) .Values.serviceAccount.name }}
{{- else }}
{{- default "default" .Values.serviceAccount.name }}
{{- end }}
{{- end }}

{{/*
渲染单条环境变量项：支持标量明文、{value: ...}、{secretKeyRef: ...}、{configMapKeyRef: ...} 或完整 {valueFrom: ...}。
传入字典：{ "name": <string>, "val": <any> }
*/}}
{{- define "prompts-glue.envItem" -}}
{{- $name := .name -}}
{{- $val := .val -}}
{{- if not (kindIs "invalid" $val) -}}
- name: {{ $name | quote }}
  {{- if kindIs "map" $val }}
    {{- if hasKey $val "valueFrom" }}
  valueFrom:
    {{- toYaml $val.valueFrom | nindent 4 }}
    {{- else if hasKey $val "secretKeyRef" }}
  valueFrom:
    secretKeyRef:
      {{- toYaml $val.secretKeyRef | nindent 6 }}
    {{- else if hasKey $val "configMapKeyRef" }}
  valueFrom:
    configMapKeyRef:
      {{- toYaml $val.configMapKeyRef | nindent 6 }}
    {{- else if hasKey $val "value" }}
  value: {{ $val.value | toString | quote }}
    {{- else }}
  value: {{ toJson $val | quote }}
    {{- end }}
  {{- else }}
  value: {{ $val | toString | quote }}
  {{- end }}
{{- end -}}
{{- end }}

{{/*
为 secretVolumes / extraConfigMaps 生成合法的 Kubernetes Volume 名称（<=63 字符，含序号防同名多挂载冲突）。
传入字典：{ "prefix": "secret"|"cm", "name": <string>, "index": <int> }
*/}}
{{- define "prompts-glue.volumeName" -}}
{{- $base := .name | lower | replace "_" "-" | replace "." "-" | trunc 48 | trimSuffix "-" -}}
{{- printf "%s-%s-%d" .prefix $base .index | trunc 63 | trimSuffix "-" -}}
{{- end }}
