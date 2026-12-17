package resources

import (
	"cmp"
	"context"
	"slices"
	"strconv"

	networkingv1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// IngressBackend is where a rule sends traffic: a Service port or, rarely, a
// resource (e.g. a storage bucket).
type IngressBackend struct {
	Service  string `json:"service,omitempty"`
	Port     string `json:"port,omitempty"` // number or port name
	Resource string `json:"resource,omitempty"`
}

// IngressRule is one host + path line of an Ingress.
type IngressRule struct {
	Host     string         `json:"host"` // "" = any host
	Path     string         `json:"path"`
	PathType string         `json:"pathType"`
	TLS      bool           `json:"tls"` // the host is listed in spec.tls
	Backend  IngressBackend `json:"backend"`
}

type IngressTLS struct {
	Hosts  []string `json:"hosts"`
	Secret string   `json:"secret"`
}

type IngressRules struct {
	Class          string          `json:"class"`
	Addresses      []string        `json:"addresses"`
	Rules          []IngressRule   `json:"rules"`
	TLS            []IngressTLS    `json:"tls"`
	DefaultBackend *IngressBackend `json:"defaultBackend,omitempty"`
}

// IngressRulesOf flattens an Ingress into host + path rows, so each can be
// opened in the browser and followed to its Service.
func IngressRulesOf(ctx context.Context, kube kubernetes.Interface, ns, name string) (IngressRules, error) {
	ing, err := kube.NetworkingV1().Ingresses(ns).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return IngressRules{}, err
	}
	return flattenIngress(ing), nil
}

func flattenIngress(ing *networkingv1.Ingress) IngressRules {
	out := IngressRules{Rules: []IngressRule{}, TLS: []IngressTLS{}, Addresses: []string{}}
	if ing.Spec.IngressClassName != nil {
		out.Class = *ing.Spec.IngressClassName
	} else {
		out.Class = ing.Annotations["kubernetes.io/ingress.class"]
	}
	for _, lb := range ing.Status.LoadBalancer.Ingress {
		if lb.IP != "" {
			out.Addresses = append(out.Addresses, lb.IP)
		}
		if lb.Hostname != "" {
			out.Addresses = append(out.Addresses, lb.Hostname)
		}
	}
	tlsHosts := map[string]bool{}
	for _, t := range ing.Spec.TLS {
		out.TLS = append(out.TLS, IngressTLS{Hosts: t.Hosts, Secret: t.SecretName})
		for _, h := range t.Hosts {
			tlsHosts[h] = true
		}
	}
	if b := ing.Spec.DefaultBackend; b != nil {
		v := backendOf(*b)
		out.DefaultBackend = &v
	}
	for _, r := range ing.Spec.Rules {
		if r.HTTP == nil {
			continue
		}
		for _, p := range r.HTTP.Paths {
			pt := ""
			if p.PathType != nil {
				pt = string(*p.PathType)
			}
			path := p.Path
			if path == "" {
				path = "/"
			}
			out.Rules = append(out.Rules, IngressRule{
				Host: r.Host, Path: path, PathType: pt, TLS: tlsHosts[r.Host] || (r.Host != "" && wildcardTLS(tlsHosts, r.Host)),
				Backend: backendOf(p.Backend),
			})
		}
	}
	slices.SortStableFunc(out.Rules, func(a, b IngressRule) int { return cmp.Compare(a.Host, b.Host) })
	return out
}

// wildcardTLS reports whether a "*.example.com" TLS entry covers host.
func wildcardTLS(tlsHosts map[string]bool, host string) bool {
	for i := 0; i < len(host); i++ {
		if host[i] == '.' {
			return tlsHosts["*"+host[i:]]
		}
	}
	return false
}

func backendOf(b networkingv1.IngressBackend) IngressBackend {
	if b.Service != nil {
		port := b.Service.Port.Name
		if b.Service.Port.Number != 0 {
			port = strconv.Itoa(int(b.Service.Port.Number))
		}
		return IngressBackend{Service: b.Service.Name, Port: port}
	}
	if b.Resource != nil {
		return IngressBackend{Resource: b.Resource.Kind + "/" + b.Resource.Name}
	}
	return IngressBackend{}
}
