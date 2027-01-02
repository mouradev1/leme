package api

import (
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestPodSize(t *testing.T) {
	yes := true
	with := func(cpu, mem, limit string) corev1.Container {
		c := corev1.Container{Resources: corev1.ResourceRequirements{
			Requests: corev1.ResourceList{corev1.ResourceCPU: resource.MustParse(cpu), corev1.ResourceMemory: resource.MustParse(mem)},
		}}
		if limit != "" {
			c.Resources.Limits = corev1.ResourceList{corev1.ResourceMemory: resource.MustParse(limit)}
		}
		return c
	}
	p := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			Name: "web-7d9f-abc", Namespace: "a", Labels: map[string]string{"pod-template-hash": "7d9f"},
			OwnerReferences: []metav1.OwnerReference{{Kind: "ReplicaSet", Name: "web-7d9f", Controller: &yes}},
		},
		Spec: corev1.PodSpec{Containers: []corev1.Container{with("100m", "64Mi", "128Mi"), with("50m", "32Mi", "64Mi")}},
	}
	got := podSize(p)
	if got.Kind != "Deployment" || got.Workload != "web" || got.CPURequest != 150 || got.MemRequest != 96<<20 || got.MemLimit != 192<<20 {
		t.Fatalf("got %+v", got)
	}
	// One container without a limit: the pod has no ceiling.
	p.Spec.Containers = append(p.Spec.Containers, with("10m", "16Mi", ""))
	if got := podSize(p); got.MemLimit != 0 {
		t.Fatalf("limit = %d, want 0", got.MemLimit)
	}
}
