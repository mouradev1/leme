package resources

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/apis/meta/v1/unstructured"
	"k8s.io/apimachinery/pkg/runtime"

	"leme/internal/cluster"
	"leme/internal/platform/i18n"
)

// PodTemplateOf returns the pod spec a workload creates its pods from:
// spec.template for Deployments, StatefulSets, DaemonSets, ReplicaSets, Jobs
// (and CRDs that follow the same shape), spec.jobTemplate.spec.template for
// CronJobs.
func PodTemplateOf(ctx context.Context, s *cluster.Session, ref Ref, ns, name string) (corev1.PodSpec, error) {
	obj, err := s.Dynamic.Resource(ref.GVR()).Namespace(ns).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return corev1.PodSpec{}, err
	}
	return podSpecFrom(obj.Object)
}

func podSpecFrom(obj map[string]any) (corev1.PodSpec, error) {
	for _, path := range [][]string{
		{"spec", "template", "spec"},
		{"spec", "jobTemplate", "spec", "template", "spec"},
	} {
		raw, found, err := unstructured.NestedMap(obj, path...)
		if err != nil || !found {
			continue
		}
		var spec corev1.PodSpec
		if err := runtime.DefaultUnstructuredConverter.FromUnstructured(raw, &spec); err != nil {
			return corev1.PodSpec{}, err
		}
		return spec, nil
	}
	return corev1.PodSpec{}, fmt.Errorf("%s", i18n.T("este objeto não tem um modelo de pod", "this object has no pod template"))
}
