package api

import (
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"strings"
)

// PodSize is what one running pod reserves and may use at most, with the
// workload it belongs to. Zero means not set.
type PodSize struct {
	Namespace  string `json:"namespace"`
	Name       string `json:"name"`
	Kind       string `json:"kind"` // Deployment, StatefulSet, DaemonSet, Job, Pod...
	Workload   string `json:"workload"`
	CPURequest int64  `json:"cpuRequest"` // millicores
	MemRequest int64  `json:"memRequest"` // bytes
	MemLimit   int64  `json:"memLimit"`   // bytes; 0 when any container has none
}

// PodSizes lists the requests and limits of the running pods, for the
// "reserved against used" screen. namespace "" means all. Read only.
func (a *ResourceAPI) PodSizes(cluster, namespace string) ([]PodSize, error) {
	s, err := a.d.session(cluster)
	if err != nil {
		return nil, err
	}
	ctx, cancel := reqCtx(s)
	defer cancel()
	out := []PodSize{}
	opts := metav1.ListOptions{FieldSelector: "status.phase=Running", Limit: 500}
	for {
		l, err := s.Kube.CoreV1().Pods(namespace).List(ctx, opts)
		if err != nil {
			return nil, err
		}
		for i := range l.Items {
			out = append(out, podSize(&l.Items[i]))
		}
		if opts.Continue = l.Continue; opts.Continue == "" {
			return out, nil
		}
	}
}

func podSize(p *corev1.Pod) PodSize {
	out := PodSize{Namespace: p.Namespace, Name: p.Name, Kind: "Pod", Workload: p.Name}
	if o := metav1.GetControllerOf(p); o != nil {
		out.Kind, out.Workload = o.Kind, o.Name
		// A Deployment's pods are owned by "<name>-<pod-template-hash>".
		if hash := p.Labels["pod-template-hash"]; o.Kind == "ReplicaSet" && hash != "" {
			out.Kind, out.Workload = "Deployment", strings.TrimSuffix(o.Name, "-"+hash)
		}
	}
	containers := p.Spec.Containers
	for _, c := range p.Spec.InitContainers { // sidecars keep running
		if c.RestartPolicy != nil && *c.RestartPolicy == corev1.ContainerRestartPolicyAlways {
			containers = append(containers[:len(containers):len(containers)], c)
		}
	}
	limited := true
	for _, c := range containers {
		out.CPURequest += c.Resources.Requests.Cpu().MilliValue()
		out.MemRequest += c.Resources.Requests.Memory().Value()
		m := c.Resources.Limits.Memory().Value()
		limited = limited && m > 0
		out.MemLimit += m
	}
	if !limited {
		out.MemLimit = 0
	}
	return out
}
