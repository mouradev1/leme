package resources

import (
	"context"
	"testing"

	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestIngressRulesOf(t *testing.T) {
	prefix := networkingv1.PathTypePrefix
	class := "haproxy"
	ing := &networkingv1.Ingress{
		ObjectMeta: metav1.ObjectMeta{Name: "web", Namespace: "shop"},
		Spec: networkingv1.IngressSpec{
			IngressClassName: &class,
			TLS:              []networkingv1.IngressTLS{{Hosts: []string{"*.example.com"}, SecretName: "wild-tls"}},
			Rules: []networkingv1.IngressRule{
				{Host: "shop.example.com", IngressRuleValue: networkingv1.IngressRuleValue{HTTP: &networkingv1.HTTPIngressRuleValue{Paths: []networkingv1.HTTPIngressPath{
					{Path: "/api", PathType: &prefix, Backend: networkingv1.IngressBackend{Service: &networkingv1.IngressServiceBackend{Name: "api", Port: networkingv1.ServiceBackendPort{Number: 8080}}}},
				}}}},
				{Host: "internal.local", IngressRuleValue: networkingv1.IngressRuleValue{HTTP: &networkingv1.HTTPIngressRuleValue{Paths: []networkingv1.HTTPIngressPath{
					{Backend: networkingv1.IngressBackend{Service: &networkingv1.IngressServiceBackend{Name: "web", Port: networkingv1.ServiceBackendPort{Name: "http"}}}},
				}}}},
			},
		},
	}
	ing.Status.LoadBalancer.Ingress = []networkingv1.IngressLoadBalancerIngress{{IP: "10.0.0.5"}}

	got, err := IngressRulesOf(context.Background(), fake.NewClientset(ing), "shop", "web")
	if err != nil {
		t.Fatal(err)
	}
	if got.Class != "haproxy" || len(got.Addresses) != 1 || got.Addresses[0] != "10.0.0.5" {
		t.Fatalf("class/addresses: %+v", got)
	}
	if len(got.Rules) != 2 {
		t.Fatalf("rules: %+v", got.Rules)
	}
	internal, shop := got.Rules[0], got.Rules[1] // sorted by host
	if internal.Host != "internal.local" || internal.Path != "/" || internal.TLS || internal.Backend.Service != "web" || internal.Backend.Port != "http" {
		t.Errorf("internal rule: %+v", internal)
	}
	if shop.Path != "/api" || shop.PathType != "Prefix" || !shop.TLS || shop.Backend.Port != "8080" {
		t.Errorf("shop rule (wildcard TLS should cover it): %+v", shop)
	}
	if len(got.TLS) != 1 || got.TLS[0].Secret != "wild-tls" {
		t.Errorf("tls: %+v", got.TLS)
	}
}
