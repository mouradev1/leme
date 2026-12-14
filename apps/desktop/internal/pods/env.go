package pods

import (
	"context"
	"fmt"
	"sort"
	"strings"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// ContainerEnv is the environment a container starts with, as Kubernetes
// builds it: envFrom sources first, then env (which wins on a repeated name).
type ContainerEnv struct {
	Container string   `json:"container"`
	Init      bool     `json:"init"`
	Vars      []EnvRow `json:"vars"`
	// Problems reading sources (missing ConfigMap, no permission...), shown
	// once per container instead of on every variable.
	Notes []string `json:"notes"`
}

// EnvRow is one variable. Secret values never leave the backend: Secret is
// true and Value is empty; the UI links to the Secret, where the user may
// reveal it.
type EnvRow struct {
	Name       string `json:"name"`
	Value      string `json:"value"`
	Kind       string `json:"kind"` // value | configMap | secret | field | resource
	Source     string `json:"source"`
	SourceName string `json:"sourceName"` // ConfigMap or Secret name, for links
	Key        string `json:"key"`        // key inside that ConfigMap or Secret
	Secret     bool   `json:"secret"`
	Missing    bool   `json:"missing"`    // the referenced key or object does not exist
	Overridden bool   `json:"overridden"` // replaced by a later variable with the same name
	FromEnv    bool   `json:"fromEnv"`    // came from envFrom (a whole ConfigMap/Secret)
}

// envReader caches the ConfigMaps and Secrets of one namespace for one call.
type envReader struct {
	ctx     context.Context
	kube    kubernetes.Interface
	ns      string
	cms     map[string]*corev1.ConfigMap
	secrets map[string]*corev1.Secret
	errs    map[string]error
}

func (r *envReader) configMap(name string) (*corev1.ConfigMap, error) {
	k := "cm/" + name
	if err, ok := r.errs[k]; ok {
		return nil, err
	}
	if cm, ok := r.cms[name]; ok {
		return cm, nil
	}
	cm, err := r.kube.CoreV1().ConfigMaps(r.ns).Get(r.ctx, name, metav1.GetOptions{})
	if err != nil {
		r.errs[k] = err
		return nil, err
	}
	r.cms[name] = cm
	return cm, nil
}

// secretKeys returns only the key names of a Secret (values are dropped here).
func (r *envReader) secretKeys(name string) (map[string]bool, error) {
	k := "secret/" + name
	if err, ok := r.errs[k]; ok {
		return nil, err
	}
	if s, ok := r.secrets[name]; ok {
		return keysOf(s), nil
	}
	s, err := r.kube.CoreV1().Secrets(r.ns).Get(r.ctx, name, metav1.GetOptions{})
	if err != nil {
		r.errs[k] = err
		return nil, err
	}
	r.secrets[name] = &corev1.Secret{Data: map[string][]byte{}}
	for key := range s.Data {
		r.secrets[name].Data[key] = nil
	}
	for key := range s.StringData {
		r.secrets[name].Data[key] = nil
	}
	return keysOf(r.secrets[name]), nil
}

func keysOf(s *corev1.Secret) map[string]bool {
	out := map[string]bool{}
	for k := range s.Data {
		out[k] = true
	}
	return out
}

// Env resolves the environment of every container of a pod spec. pod is the
// running pod, when there is one: it answers fieldRef variables
// (metadata.name, status.podIP...); for a workload template it is nil.
func Env(ctx context.Context, kube kubernetes.Interface, ns string, spec corev1.PodSpec, pod *corev1.Pod) []ContainerEnv {
	r := &envReader{ctx: ctx, kube: kube, ns: ns, cms: map[string]*corev1.ConfigMap{}, secrets: map[string]*corev1.Secret{}, errs: map[string]error{}}
	var out []ContainerEnv
	for _, c := range spec.InitContainers {
		out = append(out, r.container(c, true, pod))
	}
	for _, c := range spec.Containers {
		out = append(out, r.container(c, false, pod))
	}
	return out
}

func (r *envReader) container(c corev1.Container, init bool, pod *corev1.Pod) ContainerEnv {
	ce := ContainerEnv{Container: c.Name, Init: init, Vars: []EnvRow{}, Notes: []string{}}
	note := func(format string, a ...any) {
		msg := fmt.Sprintf(format, a...)
		for _, n := range ce.Notes {
			if n == msg {
				return
			}
		}
		ce.Notes = append(ce.Notes, msg)
	}
	for _, src := range c.EnvFrom {
		optional := func(p *bool) bool { return p != nil && *p }
		switch {
		case src.ConfigMapRef != nil:
			name := src.ConfigMapRef.Name
			cm, err := r.configMap(name)
			if err != nil {
				if !optional(src.ConfigMapRef.Optional) {
					note("configMap %s: %s", name, short(err))
				}
				continue
			}
			for _, k := range sortedKeys(cm.Data) {
				ce.Vars = append(ce.Vars, EnvRow{Name: src.Prefix + k, Value: cm.Data[k], Kind: "configMap", Source: "configMap " + name, SourceName: name, Key: k, FromEnv: true})
			}
			for _, k := range sortedKeys(cm.BinaryData) {
				ce.Vars = append(ce.Vars, EnvRow{Name: src.Prefix + k, Value: fmt.Sprintf("(%d bytes)", len(cm.BinaryData[k])), Kind: "configMap", Source: "configMap " + name, SourceName: name, Key: k, FromEnv: true})
			}
		case src.SecretRef != nil:
			name := src.SecretRef.Name
			keys, err := r.secretKeys(name)
			if err != nil {
				if !optional(src.SecretRef.Optional) {
					note("secret %s: %s", name, short(err))
				}
				continue
			}
			for _, k := range sortedKeys(keys) {
				ce.Vars = append(ce.Vars, EnvRow{Name: src.Prefix + k, Kind: "secret", Source: "secret " + name, SourceName: name, Key: k, Secret: true, FromEnv: true})
			}
		}
	}
	for _, e := range c.Env {
		ce.Vars = append(ce.Vars, r.envRow(e, pod, note))
	}
	// Later definitions win, as in the kubelet.
	last := map[string]int{}
	for i, v := range ce.Vars {
		last[v.Name] = i
	}
	for i := range ce.Vars {
		ce.Vars[i].Overridden = last[ce.Vars[i].Name] != i
	}
	return ce
}

func (r *envReader) envRow(e corev1.EnvVar, pod *corev1.Pod, note func(string, ...any)) EnvRow {
	row := EnvRow{Name: e.Name, Value: e.Value, Kind: "value"}
	f := e.ValueFrom
	if f == nil {
		return row
	}
	switch {
	case f.ConfigMapKeyRef != nil:
		ref := f.ConfigMapKeyRef
		row.Kind, row.Source, row.SourceName, row.Key = "configMap", fmt.Sprintf("configMap %s/%s", ref.Name, ref.Key), ref.Name, ref.Key
		cm, err := r.configMap(ref.Name)
		switch {
		case err != nil:
			row.Missing = true
			note("configMap %s: %s", ref.Name, short(err))
		default:
			if v, ok := cm.Data[ref.Key]; ok {
				row.Value = v
			} else if b, ok := cm.BinaryData[ref.Key]; ok {
				row.Value = fmt.Sprintf("(%d bytes)", len(b))
			} else {
				row.Missing = true
			}
		}
	case f.SecretKeyRef != nil:
		ref := f.SecretKeyRef
		row.Kind, row.Source, row.SourceName, row.Key, row.Secret = "secret", fmt.Sprintf("secret %s/%s", ref.Name, ref.Key), ref.Name, ref.Key, true
		if keys, err := r.secretKeys(ref.Name); err == nil && !keys[ref.Key] {
			row.Missing = true
		}
	case f.FieldRef != nil:
		row.Kind, row.Source = "field", f.FieldRef.FieldPath
		if pod != nil {
			row.Value = fieldValue(pod, f.FieldRef.FieldPath)
		}
	case f.ResourceFieldRef != nil:
		row.Kind, row.Source = "resource", f.ResourceFieldRef.Resource
		if f.ResourceFieldRef.ContainerName != "" {
			row.Source += " (" + f.ResourceFieldRef.ContainerName + ")"
		}
	}
	return row
}

// fieldValue answers the downward-API fields a pod exposes.
func fieldValue(p *corev1.Pod, path string) string {
	switch path {
	case "metadata.name":
		return p.Name
	case "metadata.namespace":
		return p.Namespace
	case "metadata.uid":
		return string(p.UID)
	case "spec.nodeName":
		return p.Spec.NodeName
	case "spec.serviceAccountName":
		return p.Spec.ServiceAccountName
	case "status.podIP":
		return p.Status.PodIP
	case "status.hostIP":
		return p.Status.HostIP
	}
	if k, ok := strings.CutPrefix(path, "metadata.labels['"); ok {
		return p.Labels[strings.TrimSuffix(k, "']")]
	}
	if k, ok := strings.CutPrefix(path, "metadata.annotations['"); ok {
		return p.Annotations[strings.TrimSuffix(k, "']")]
	}
	return ""
}

func sortedKeys[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// short trims the API server's long "configmaps \"x\" is forbidden: User ..." message.
func short(err error) string {
	msg := err.Error()
	switch {
	case strings.Contains(msg, "not found"):
		return "not found"
	case strings.Contains(msg, "forbidden"):
		return "no permission to read it"
	}
	if len(msg) > 120 {
		msg = msg[:120] + "…"
	}
	return msg
}
