// Package portforward forwards local ports to pods and services, like
// `kubectl port-forward`. Listeners bind to 127.0.0.1 only (never the LAN),
// and every forward is stopped when Leme quits.
package portforward

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"leme/internal/platform/i18n"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/httpstream"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/portforward"
	"k8s.io/client-go/transport/spdy"

	"leme/internal/cluster"
	"leme/internal/platform/events"
)

const TopicChanged = "portforwards:changed"

type Request struct {
	Namespace  string `json:"namespace"`
	Kind       string `json:"kind"` // "pod" | "service"
	Name       string `json:"name"`
	RemotePort int32  `json:"remotePort"` // container port (pod) or service port (service)
	LocalPort  int32  `json:"localPort"`  // 0 = pick a free port
}

type Forward struct {
	ID         string `json:"id"`
	Cluster    string `json:"cluster"`
	Namespace  string `json:"namespace"`
	Kind       string `json:"kind"`
	Name       string `json:"name"`
	Pod        string `json:"pod"` // the pod actually connected (a service resolves to one)
	RemotePort int32  `json:"remotePort"`
	PodPort    int32  `json:"podPort"`
	LocalPort  int32  `json:"localPort"`
	State      string `json:"state"` // active | reconnecting | error
	Error      string `json:"error"`
	Started    string `json:"started"`
}

type entry struct {
	Forward
	cancel  context.CancelFunc
	release func()
}

// link is one live connection to a pod.
type link struct {
	pod     string
	podPort int32
	local   int32
	done    <-chan error // receives once, when the connection ends
	close   func()
	gone    func(context.Context) bool // the pod is leaving: move to another one
}

// dialFunc connects to the target, listening on localPort (0 = any free one).
type dialFunc func(ctx context.Context, localPort int32) (*link, error)

// How often a service forward checks its pod, and how long it keeps trying to
// find a new one after losing it.
var (
	checkEvery = 3 * time.Second
	retryEvery = 2 * time.Second
	retryFor   = 2 * time.Minute
)

type Manager struct {
	bus events.Emitter
	mu  sync.Mutex
	all map[string]*entry
}

func NewManager(bus events.Emitter) *Manager {
	return &Manager{bus: bus, all: map[string]*entry{}}
}

func (m *Manager) List() []Forward {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make([]Forward, 0, len(m.all))
	for _, e := range m.all {
		out = append(out, e.Forward)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Started < out[j].Started })
	return out
}

func (m *Manager) changed() { m.bus.Emit(TopicChanged, m.List()) }

// Start resolves the target, opens the local listener and returns once it is
// accepting connections (or failed).
func (m *Manager) Start(s *cluster.Session, req Request) (Forward, error) {
	dial := func(ctx context.Context, local int32) (*link, error) { return dialPod(ctx, s, req, local) }
	fctx, stop := context.WithCancel(s.Ctx()) // dies with the cluster session
	first, err := dial(fctx, req.LocalPort)
	if err != nil {
		stop()
		return Forward{}, err
	}
	s.Acquire() // an active forward keeps the cluster session alive
	e := &entry{
		Forward: Forward{
			ID: newID(), Cluster: s.Name, Namespace: req.Namespace, Kind: req.Kind, Name: req.Name,
			Pod: first.pod, RemotePort: req.RemotePort, PodPort: first.podPort, LocalPort: first.local,
			State: "active", Started: time.Now().UTC().Format(time.RFC3339),
		},
		cancel: stop, release: s.Release,
	}
	m.mu.Lock()
	m.all[e.ID] = e
	out := e.Forward
	m.mu.Unlock()
	m.changed()
	go m.supervise(fctx, e, first, dial)
	return out, nil
}

// supervise watches one forward until it is stopped. A pod forward ends with
// its pod. A service forward follows the service: when its pod goes away
// (rollout, crash) it reconnects to another ready one on the same local port.
// A forward that ends stays listed as an error, so the user sees why and can
// restart it.
func (m *Manager) supervise(ctx context.Context, e *entry, cur *link, dial dialFunc) {
	defer e.release()
	defer e.cancel()
	follow := e.Kind == "service"
	for {
		err := wait(ctx, cur, follow)
		if ctx.Err() != nil {
			return
		}
		if follow {
			m.update(e, func(f *Forward) { f.State, f.Error = "reconnecting", "" })
			var next *link
			if next, err = redial(ctx, dial, cur.local); err == nil {
				cur = next
				m.update(e, func(f *Forward) { f.State, f.Pod, f.PodPort = "active", next.pod, next.podPort })
				continue
			}
			if ctx.Err() != nil {
				return
			}
		}
		m.update(e, func(f *Forward) {
			f.State, f.Error = "error", i18n.T("conexão encerrada", "connection closed")
			if err != nil {
				f.Error = err.Error()
			}
		})
		return
	}
}

// wait blocks until the connection ends, closing it first when follow is set
// and its pod is leaving.
func wait(ctx context.Context, l *link, follow bool) error {
	tick := time.NewTicker(checkEvery)
	defer tick.Stop()
	for {
		select {
		case err := <-l.done:
			l.close()
			return err
		case <-ctx.Done():
			l.close()
			<-l.done
			return nil
		case <-tick.C:
			if follow && l.gone(ctx) {
				l.close()
				<-l.done // the local port is free again
				return nil
			}
		}
	}
}

// redial retries until a pod is ready (a rollout can take a while).
func redial(ctx context.Context, dial dialFunc, local int32) (*link, error) {
	deadline := time.Now().Add(retryFor)
	for {
		l, err := dial(ctx, local)
		if err == nil {
			return l, nil
		}
		if time.Now().After(deadline) {
			return nil, err
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-time.After(retryEvery):
		}
	}
}

// update changes a listed forward; a stopped one is no longer listed.
func (m *Manager) update(e *entry, change func(*Forward)) {
	m.mu.Lock()
	_, ok := m.all[e.ID]
	if ok {
		change(&e.Forward)
	}
	m.mu.Unlock()
	if ok {
		m.changed()
	}
}

// dialPod connects to the pod behind the request and waits until the local
// port accepts connections. ctx bounds the life of the connection.
func dialPod(ctx context.Context, s *cluster.Session, req Request, local int32) (*link, error) {
	rctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	pod, podPort, err := resolve(rctx, s.Kube, req)
	if err != nil {
		return nil, err
	}
	cctx, stop := context.WithCancel(ctx)
	ready := make(chan struct{})
	fw, err := newForwarder(cctx, s, req.Namespace, pod, local, podPort, ready)
	if err != nil {
		stop()
		return nil, err
	}
	done := make(chan error, 1)
	go func() { done <- fw.ForwardPorts() }()

	select {
	case <-ready:
	case err := <-done:
		stop()
		return nil, friendly(err, local)
	case <-rctx.Done():
		stop()
		return nil, errors.New(i18n.T("o port-forward não ficou pronto a tempo", "the port-forward was not ready in time"))
	}
	ports, err := fw.GetPorts()
	if err != nil || len(ports) == 0 {
		stop()
		return nil, fmt.Errorf(i18n.T("não foi possível abrir a porta local: %v", "could not open the local port: %v"), err)
	}
	return &link{
		pod: pod, podPort: podPort, local: int32(ports[0].Local), done: done, close: stop,
		gone: func(ctx context.Context) bool { return podGone(ctx, s.Kube, req.Namespace, pod) },
	}, nil
}

// podGone is true only when the API says so: a failed request keeps the
// connection, and a pod that is merely not ready is left alone.
func podGone(ctx context.Context, kube kubernetes.Interface, ns, name string) bool {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	p, err := kube.CoreV1().Pods(ns).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return apierrors.IsNotFound(err)
	}
	return p.DeletionTimestamp != nil || p.Status.Phase != corev1.PodRunning
}

// Stop ends a forward and removes it from the list.
func (m *Manager) Stop(id string) {
	m.mu.Lock()
	e, ok := m.all[id]
	if ok {
		delete(m.all, id)
	}
	m.mu.Unlock()
	if ok {
		e.cancel()
		m.changed()
	}
}

// StopCluster ends every forward of one cluster (it is being disconnected).
func (m *Manager) StopCluster(cluster string) {
	m.mu.Lock()
	var stopped []*entry
	for id, e := range m.all {
		if e.Cluster == cluster {
			delete(m.all, id)
			stopped = append(stopped, e)
		}
	}
	m.mu.Unlock()
	for _, e := range stopped {
		e.cancel()
	}
	if len(stopped) > 0 {
		m.changed()
	}
}

func (m *Manager) StopAll() {
	m.mu.Lock()
	all := m.all
	m.all = map[string]*entry{}
	m.mu.Unlock()
	for _, e := range all {
		e.cancel()
	}
}

func newForwarder(ctx context.Context, s *cluster.Session, ns, pod string, local, remote int32, ready chan struct{}) (*portforward.PortForwarder, error) {
	req := s.Kube.CoreV1().RESTClient().Post().Resource("pods").Namespace(ns).Name(pod).SubResource("portforward")
	transport, upgrader, err := spdy.RoundTripperFor(s.Config)
	if err != nil {
		return nil, err
	}
	spdyDialer := spdy.NewDialer(upgrader, &http.Client{Transport: transport}, http.MethodPost, req.URL())
	// WebSocket tunneling (K8s >= 1.31) with fallback to SPDY, like kubectl.
	wsDialer, err := portforward.NewSPDYOverWebsocketDialer(req.URL(), s.Config)
	if err != nil {
		return nil, err
	}
	dialer := portforward.NewFallbackDialer(wsDialer, spdyDialer, func(err error) bool {
		return httpstream.IsUpgradeFailure(err) || httpstream.IsHTTPSProxyError(err)
	})
	ports := []string{fmt.Sprintf("%d:%d", local, remote)}
	// 127.0.0.1 only: the forwarded service is never exposed to the network.
	return portforward.NewOnAddressesWithContext(ctx, dialer, []string{"127.0.0.1"}, ports, ready, io.Discard, io.Discard)
}

// resolve returns the pod and the pod port to connect to.
func resolve(ctx context.Context, kube kubernetes.Interface, req Request) (string, int32, error) {
	switch req.Kind {
	case "pod":
		p, err := kube.CoreV1().Pods(req.Namespace).Get(ctx, req.Name, metav1.GetOptions{})
		if err != nil {
			return "", 0, err
		}
		if p.Status.Phase != corev1.PodRunning {
			return "", 0, fmt.Errorf(i18n.T("o pod %s não está rodando (%s)", "pod %s is not running (%s)"), p.Name, p.Status.Phase)
		}
		return p.Name, req.RemotePort, nil
	case "service":
		svc, err := kube.CoreV1().Services(req.Namespace).Get(ctx, req.Name, metav1.GetOptions{})
		if err != nil {
			return "", 0, err
		}
		if len(svc.Spec.Selector) == 0 {
			return "", 0, fmt.Errorf(i18n.T("o service %s não tem selector (ExternalName ou endpoints manuais): encaminhe direto para um pod", "service %s has no selector (ExternalName or manual endpoints): forward to a pod instead"), svc.Name)
		}
		pods, err := kube.CoreV1().Pods(req.Namespace).List(ctx, metav1.ListOptions{
			LabelSelector: labels.SelectorFromSet(svc.Spec.Selector).String(),
		})
		if err != nil {
			return "", 0, err
		}
		return ServiceTarget(svc, pods.Items, req.RemotePort)
	}
	return "", 0, fmt.Errorf(i18n.T("tipo não suportado: %s", "unsupported kind: %s"), req.Kind)
}

// ServiceTarget picks a ready pod behind the service and translates the
// service port to the pod port (numeric or named targetPort), like kubectl.
func ServiceTarget(svc *corev1.Service, pods []corev1.Pod, servicePort int32) (string, int32, error) {
	var sp *corev1.ServicePort
	for i := range svc.Spec.Ports {
		// Only TCP can be forwarded (DNS exposes 53 as both TCP and UDP).
		proto := svc.Spec.Ports[i].Protocol
		if svc.Spec.Ports[i].Port == servicePort && (proto == "" || proto == corev1.ProtocolTCP) {
			sp = &svc.Spec.Ports[i]
		}
	}
	if sp == nil {
		return "", 0, fmt.Errorf(i18n.T("o service %s não expõe a porta %d", "service %s does not expose port %d"), svc.Name, servicePort)
	}
	for _, p := range pods {
		if p.Status.Phase != corev1.PodRunning || p.DeletionTimestamp != nil || !podReady(p) {
			continue
		}
		if sp.TargetPort.IntVal == 0 && sp.TargetPort.StrVal == "" {
			return p.Name, sp.Port, nil // targetPort defaults to port
		}
		if sp.TargetPort.StrVal == "" {
			return p.Name, sp.TargetPort.IntVal, nil
		}
		for _, c := range p.Spec.Containers { // named targetPort
			for _, cp := range c.Ports {
				if cp.Name == sp.TargetPort.StrVal {
					return p.Name, cp.ContainerPort, nil
				}
			}
		}
	}
	return "", 0, fmt.Errorf(i18n.T("nenhum pod pronto atrás do service %s", "no ready pod behind service %s"), svc.Name)
}

func podReady(p corev1.Pod) bool {
	for _, c := range p.Status.Conditions {
		if c.Type == corev1.PodReady {
			return c.Status == corev1.ConditionTrue
		}
	}
	return false
}

func friendly(err error, local int32) error {
	if err == nil {
		return errors.New(i18n.T("o port-forward terminou antes de ficar pronto", "the port-forward ended before it was ready"))
	}
	if strings.Contains(err.Error(), "unable to listen") || strings.Contains(err.Error(), "address already in use") {
		if local > 0 {
			return fmt.Errorf(i18n.T("a porta local %d já está em uso: escolha outra ou deixe automática", "local port %d is already in use: pick another or leave it automatic"), local)
		}
		return fmt.Errorf(i18n.T("não foi possível abrir uma porta local: %w", "could not open a local port: %w"), err)
	}
	if strings.Contains(err.Error(), "forbidden") {
		return fmt.Errorf(i18n.T("sem permissão para port-forward neste namespace: %w", "no permission to port-forward in this namespace: %w"), err)
	}
	return err
}

func newID() string {
	b := make([]byte, 6)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
