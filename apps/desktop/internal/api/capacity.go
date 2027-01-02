package api

import metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

// NodeCapacity is what a node can give to pods.
type NodeCapacity struct {
	Name   string `json:"name"`
	CPU    int64  `json:"cpu"`    // millicores
	Memory int64  `json:"memory"` // bytes
}

// NodeCapacity lists each node's allocatable CPU and memory, so the overview
// can show usage as a share of the cluster. Read only.
func (a *ResourceAPI) NodeCapacity(cluster string) ([]NodeCapacity, error) {
	s, err := a.d.session(cluster)
	if err != nil {
		return nil, err
	}
	ctx, cancel := reqCtx(s)
	defer cancel()
	l, err := s.Kube.CoreV1().Nodes().List(ctx, metav1.ListOptions{})
	if err != nil {
		return nil, err
	}
	out := make([]NodeCapacity, 0, len(l.Items))
	for _, n := range l.Items {
		out = append(out, NodeCapacity{
			Name:   n.Name,
			CPU:    n.Status.Allocatable.Cpu().MilliValue(),
			Memory: n.Status.Allocatable.Memory().Value(),
		})
	}
	return out, nil
}
