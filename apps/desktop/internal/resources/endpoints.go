package resources

import (
	"context"
	"sort"
	"strconv"

	corev1 "k8s.io/api/core/v1"
	discoveryv1 "k8s.io/api/discovery/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// ServiceEndpoints is where a Service sends traffic: its ports and the pod
// addresses behind them, with their readiness.
type ServiceEndpoints struct {
	Type      string            `json:"type"`
	ClusterIP string            `json:"clusterIP"`
	External  []string          `json:"external"` // load balancer IPs/hostnames, external IPs, ExternalName
	Selector  map[string]string `json:"selector"`
	Ports     []ServicePort     `json:"ports"`
	Endpoints []Endpoint        `json:"endpoints"`
}

type ServicePort struct {
	Name       string `json:"name"`
	Port       int32  `json:"port"`
	TargetPort string `json:"targetPort"`
	NodePort   int32  `json:"nodePort"`
	Protocol   string `json:"protocol"`
}

type Endpoint struct {
	Address     string   `json:"address"`
	Ready       bool     `json:"ready"`
	Terminating bool     `json:"terminating"`
	Pod         string   `json:"pod"` // target pod name, when the endpoint is a pod
	Node        string   `json:"node"`
	Ports       []string `json:"ports"` // "http 8080/TCP"
}

// EndpointsOf reads a Service and its EndpointSlices (falling back to the
// legacy Endpoints object on clusters without slices).
func EndpointsOf(ctx context.Context, kube kubernetes.Interface, ns, name string) (ServiceEndpoints, error) {
	svc, err := kube.CoreV1().Services(ns).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return ServiceEndpoints{}, err
	}
	out := ServiceEndpoints{
		Type: string(svc.Spec.Type), ClusterIP: svc.Spec.ClusterIP, Selector: svc.Spec.Selector,
		Ports: []ServicePort{}, Endpoints: []Endpoint{}, External: []string{},
	}
	if svc.Spec.ExternalName != "" {
		out.External = append(out.External, svc.Spec.ExternalName)
	}
	out.External = append(out.External, svc.Spec.ExternalIPs...)
	for _, in := range svc.Status.LoadBalancer.Ingress {
		if in.IP != "" {
			out.External = append(out.External, in.IP)
		}
		if in.Hostname != "" {
			out.External = append(out.External, in.Hostname)
		}
	}
	for _, p := range svc.Spec.Ports {
		out.Ports = append(out.Ports, ServicePort{Name: p.Name, Port: p.Port, TargetPort: p.TargetPort.String(), NodePort: p.NodePort, Protocol: string(p.Protocol)})
	}

	slices, err := kube.DiscoveryV1().EndpointSlices(ns).List(ctx, metav1.ListOptions{LabelSelector: discoveryv1.LabelServiceName + "=" + name})
	if err == nil {
		out.Endpoints = fromSlices(slices.Items)
	} else if eps, lerr := kube.CoreV1().Endpoints(ns).Get(ctx, name, metav1.GetOptions{}); lerr == nil {
		out.Endpoints = fromEndpoints(eps)
	}
	sort.SliceStable(out.Endpoints, func(i, j int) bool {
		a, b := out.Endpoints[i], out.Endpoints[j]
		if a.Ready != b.Ready {
			return a.Ready // ready first
		}
		return a.Pod+a.Address < b.Pod+b.Address
	})
	return out, nil
}

func portLabel(name string, port int32, proto string) string {
	s := ""
	if name != "" {
		s = name + " "
	}
	return s + strconv.Itoa(int(port)) + "/" + proto
}

func fromSlices(slices []discoveryv1.EndpointSlice) []Endpoint {
	seen := map[string]int{}
	var out []Endpoint
	for _, sl := range slices {
		var ports []string
		for _, p := range sl.Ports {
			name, proto, port := "", "TCP", int32(0)
			if p.Name != nil {
				name = *p.Name
			}
			if p.Protocol != nil {
				proto = string(*p.Protocol)
			}
			if p.Port != nil {
				port = *p.Port
			}
			ports = append(ports, portLabel(name, port, proto))
		}
		for _, e := range sl.Endpoints {
			ready := e.Conditions.Ready == nil || *e.Conditions.Ready
			term := e.Conditions.Terminating != nil && *e.Conditions.Terminating
			pod, node := "", ""
			if e.TargetRef != nil && e.TargetRef.Kind == "Pod" {
				pod = e.TargetRef.Name
			}
			if e.NodeName != nil {
				node = *e.NodeName
			}
			for _, addr := range e.Addresses {
				if i, ok := seen[addr]; ok { // same pod in an IPv4 and an IPv6 slice: merge ports
					out[i].Ports = append(out[i].Ports, ports...)
					continue
				}
				seen[addr] = len(out)
				out = append(out, Endpoint{Address: addr, Ready: ready, Terminating: term, Pod: pod, Node: node, Ports: append([]string{}, ports...)})
			}
		}
	}
	if out == nil {
		out = []Endpoint{}
	}
	return out
}

func fromEndpoints(eps *corev1.Endpoints) []Endpoint {
	out := []Endpoint{}
	for _, sub := range eps.Subsets {
		var ports []string
		for _, p := range sub.Ports {
			ports = append(ports, portLabel(p.Name, p.Port, string(p.Protocol)))
		}
		add := func(addrs []corev1.EndpointAddress, ready bool) {
			for _, a := range addrs {
				e := Endpoint{Address: a.IP, Ready: ready, Ports: ports}
				if a.TargetRef != nil && a.TargetRef.Kind == "Pod" {
					e.Pod = a.TargetRef.Name
				}
				if a.NodeName != nil {
					e.Node = *a.NodeName
				}
				out = append(out, e)
			}
		}
		add(sub.Addresses, true)
		add(sub.NotReadyAddresses, false)
	}
	return out
}
