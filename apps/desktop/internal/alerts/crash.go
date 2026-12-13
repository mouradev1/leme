// Package alerts watches a cluster's pods and reports the ones that start
// crashing (CrashLoopBackOff, OOMKilled), for desktop notifications. It runs
// in the backend so it keeps working while the window is minimized (the UI
// pauses its own streams then).
package alerts

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/watch"
	"k8s.io/client-go/kubernetes"
)

// Crash is one pod that just started failing.
type Crash struct {
	Namespace string
	Pod       string
	Container string
	Reason    string // CrashLoopBackOff | OOMKilled
}

// RepeatAfter: a pod that keeps crashing is reported again only after this.
const RepeatAfter = 30 * time.Minute

// crashOf tells whether a pod is crashing now, and why.
func crashOf(p *corev1.Pod) (Crash, bool) {
	all := append(append([]corev1.ContainerStatus{}, p.Status.InitContainerStatuses...), p.Status.ContainerStatuses...)
	for _, c := range all {
		reason := ""
		if t := c.State.Terminated; t != nil && t.Reason == "OOMKilled" {
			reason = "OOMKilled"
		}
		if w := c.State.Waiting; w != nil && w.Reason == "CrashLoopBackOff" {
			reason = "CrashLoopBackOff"
			if t := c.LastTerminationState.Terminated; t != nil && t.Reason == "OOMKilled" {
				reason = "OOMKilled"
			}
		}
		if reason != "" {
			return Crash{Namespace: p.Namespace, Pod: p.Name, Container: c.Name, Reason: reason}, true
		}
	}
	return Crash{}, false
}

// Detector remembers which pods were crashing, so only changes are reported:
// pods already failing when watching starts are not.
type Detector struct {
	crashing map[types.UID]bool
	reported map[types.UID]time.Time
	now      func() time.Time
}

func NewDetector() *Detector {
	return &Detector{crashing: map[types.UID]bool{}, reported: map[types.UID]time.Time{}, now: time.Now}
}

// Baseline records a pod's state without reporting it.
func (d *Detector) Baseline(p *corev1.Pod) {
	_, bad := crashOf(p)
	d.crashing[p.UID] = bad
	if bad {
		d.reported[p.UID] = d.now() // already known: don't report until it repeats much later
	}
}

// Observe returns the crash to report, if this update made the pod start
// crashing (and it was not reported in the last RepeatAfter).
func (d *Detector) Observe(p *corev1.Pod) (Crash, bool) {
	c, bad := crashOf(p)
	was, seen := d.crashing[p.UID]
	d.crashing[p.UID] = bad
	if !bad || (seen && was) {
		return Crash{}, false
	}
	if at, ok := d.reported[p.UID]; ok && d.now().Sub(at) < RepeatAfter {
		return Crash{}, false
	}
	d.reported[p.UID] = d.now()
	return c, true
}

// Forget drops a deleted pod.
func (d *Detector) Forget(uid types.UID) {
	delete(d.crashing, uid)
	delete(d.reported, uid)
}

// Reset clears the "crashing now" state before a relist (reports are kept,
// so a relist never repeats a recent notification).
func (d *Detector) Reset() { d.crashing = map[types.UID]bool{} }

// Watch reports crashes on every pod of the cluster until ctx ends. Crashes
// arriving close together are grouped into one call to report.
func Watch(ctx context.Context, kube kubernetes.Interface, report func([]Crash)) {
	det := NewDetector()
	batch := newBatcher(ctx, 5*time.Second, report)
	for ctx.Err() == nil {
		err := watchOnce(ctx, kube, det, batch.add)
		if ctx.Err() != nil {
			return
		}
		_ = err // relist after a pause: expired resourceVersion, dropped connection...
		select {
		case <-ctx.Done():
			return
		case <-time.After(5 * time.Second):
		}
	}
}

// watchOnce lists all pods (in pages, keeping only their state), then
// watches from that point until the stream ends.
func watchOnce(ctx context.Context, kube kubernetes.Interface, det *Detector, add func(Crash)) error {
	det.Reset()
	opts := metav1.ListOptions{Limit: 500}
	var rv string
	for {
		list, err := kube.CoreV1().Pods("").List(ctx, opts)
		if err != nil {
			return err
		}
		for i := range list.Items {
			det.Baseline(&list.Items[i])
		}
		rv = list.ResourceVersion
		if list.Continue == "" {
			break
		}
		opts.Continue = list.Continue
	}
	w, err := kube.CoreV1().Pods("").Watch(ctx, metav1.ListOptions{ResourceVersion: rv, AllowWatchBookmarks: true})
	if err != nil {
		return err
	}
	defer w.Stop()
	for {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case ev, ok := <-w.ResultChan():
			if !ok {
				return errors.New("watch closed")
			}
			switch ev.Type {
			case watch.Error:
				return fmt.Errorf("watch error: %v", ev.Object)
			case watch.Deleted:
				if p, ok := ev.Object.(*corev1.Pod); ok {
					det.Forget(p.UID)
				}
			case watch.Added, watch.Modified:
				if p, ok := ev.Object.(*corev1.Pod); ok {
					if c, bad := det.Observe(p); bad {
						add(c)
					}
				}
			}
		}
	}
}

// batcher groups crashes that arrive within a short window (a bad deploy
// crashes many pods at once: one notification, not twenty).
type batcher struct {
	in chan Crash
}

func newBatcher(ctx context.Context, window time.Duration, report func([]Crash)) *batcher {
	b := &batcher{in: make(chan Crash, 256)}
	go func() {
		var pending []Crash
		var flush <-chan time.Time
		for {
			select {
			case <-ctx.Done():
				return
			case c := <-b.in:
				pending = append(pending, c)
				if flush == nil {
					flush = time.After(window)
				}
			case <-flush:
				report(pending)
				pending, flush = nil, nil
			}
		}
	}()
	return b
}

func (b *batcher) add(c Crash) {
	select {
	case b.in <- c:
	default: // a flood: the notification already says many pods are failing
	}
}

// Summary turns a group of crashes into a notification's title and body.
func Summary(cluster string, crashes []Crash, t func(pt, en string) string) (title, body string) {
	if len(crashes) == 1 {
		c := crashes[0]
		return fmt.Sprintf(t("%s: pod com %s", "%s: pod in %s"), cluster, c.Reason),
			fmt.Sprintf("%s/%s (%s)", c.Namespace, c.Pod, c.Container)
	}
	names := make([]string, 0, len(crashes))
	for _, c := range crashes {
		names = append(names, c.Namespace+"/"+c.Pod)
	}
	sort.Strings(names)
	more := ""
	if len(names) > 3 {
		more = fmt.Sprintf(t(" e mais %d", " and %d more"), len(names)-3)
		names = names[:3]
	}
	return fmt.Sprintf(t("%s: %d pods caindo", "%s: %d pods crashing"), cluster, len(crashes)),
		strings.Join(names, ", ") + more
}
