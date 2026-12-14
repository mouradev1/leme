package resources

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes/fake"
)

func TestEndpointsOf(t *testing.T) {
	yes, no := true, false
	name, proto, port := "http", corev1.ProtocolTCP, int32(8080)
	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "ns"},
		Spec: corev1.ServiceSpec{Type: corev1.ServiceTypeClusterIP, ClusterIP: "10.96.0.10", Selector: map[string]string{"app": "web"},
			Ports: []corev1.ServicePort{{Name: "http", Port: 80, TargetPort: intstr.FromString("http"), Protocol: corev1.ProtocolTCP}}},
	}
	slice := &discoveryv1.EndpointSlice{
		ObjectMeta: metav1.ObjectMeta{Name: "web-abc", Namespace: "ns", Labels: map[string]string{discoveryv1.LabelServiceName: "web"}},
		Ports:      []discoveryv1.EndpointPort{{Name: &name, Protocol: &proto, Port: &port}},
		Endpoints: []discoveryv1.Endpoint{
			{Addresses: []string{"10.0.0.2"}, Conditions: discoveryv1.EndpointConditions{Ready: &no, Terminating: &yes}, TargetRef: &corev1.ObjectReference{Kind: "Pod", Name: "web-2"}},
			{Addresses: []string{"10.0.0.1"}, Conditions: discoveryv1.EndpointConditions{Ready: &yes}, TargetRef: &corev1.ObjectReference{Kind: "Pod", Name: "web-1"}},
		},
	}
	other := slice.DeepCopy()
	other.Name, other.Labels = "api-xyz", map[string]string{discoveryv1.LabelServiceName: "api"}
	kube := fake.NewSimpleClientset(svc, slice, other)

	got, err := EndpointsOf(context.Background(), kube, "ns", "web")
	if err != nil {
		t.Fatal(err)
	}
	if got.ClusterIP != "10.96.0.10" || len(got.Ports) != 1 || got.Ports[0].TargetPort != "http" {
		t.Fatalf("service: %+v", got)
	}
	if len(got.Endpoints) != 2 {
		t.Fatalf("endpoints of another service mixed in: %+v", got.Endpoints)
	}
	first, second := got.Endpoints[0], got.Endpoints[1]
	if first.Pod != "web-1" || !first.Ready || first.Ports[0] != "http 8080/TCP" {
		t.Fatalf("ready first: %+v", first)
	}
	if second.Pod != "web-2" || second.Ready || !second.Terminating {
		t.Fatalf("terminating: %+v", second)
	}
}

func TestEndpointsFromLegacyObject(t *testing.T) {
	eps := &corev1.Endpoints{Subsets: []corev1.EndpointSubset{{
		Addresses:         []corev1.EndpointAddress{{IP: "10.0.0.1", TargetRef: &corev1.ObjectReference{Kind: "Pod", Name: "a"}}},
		NotReadyAddresses: []corev1.EndpointAddress{{IP: "10.0.0.2"}},
		Ports:             []corev1.EndpointPort{{Port: 80, Protocol: corev1.ProtocolTCP}},
	}}}
	got := fromEndpoints(eps)
	if len(got) != 2 || !got[0].Ready || got[0].Pod != "a" || got[1].Ready || got[1].Ports[0] != "80/TCP" {
		t.Fatalf("%+v", got)
	}
}
