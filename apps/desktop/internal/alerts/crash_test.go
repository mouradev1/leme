package alerts

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/client-go/kubernetes/fake"
)

func pod(uid, name string, state corev1.ContainerState, last *corev1.ContainerStateTerminated) *corev1.Pod {
	p := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{UID: types.UID(uid), Name: name, Namespace: "ns"}}
	cs := corev1.ContainerStatus{Name: "app", State: state}
	if last != nil {
		cs.LastTerminationState.Terminated = last
	}
	p.Status.ContainerStatuses = []corev1.ContainerStatus{cs}
	return p
}

var (
	running   = corev1.ContainerState{Running: &corev1.ContainerStateRunning{}}
	crashLoop = corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "CrashLoopBackOff"}}
	oom       = &corev1.ContainerStateTerminated{Reason: "OOMKilled"}
)

func TestDetectorReportsOnlyNewCrashes(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	d := NewDetector()
	d.now = func() time.Time { return now }

	d.Baseline(pod("a", "api", running, nil))
	d.Baseline(pod("b", "old", crashLoop, nil)) // already failing when watching starts

	if _, bad := d.Observe(pod("b", "old", crashLoop, nil)); bad {
		t.Fatal("a pod crashing before the watch must not be reported")
	}
	c, bad := d.Observe(pod("a", "api", crashLoop, oom))
	if !bad || c.Pod != "api" || c.Reason != "OOMKilled" || c.Container != "app" {
		t.Fatalf("%+v %v", c, bad)
	}
	if _, bad := d.Observe(pod("a", "api", crashLoop, oom)); bad {
		t.Fatal("still crashing: no new report")
	}
	// Restart then crash again shortly after: throttled.
	d.Observe(pod("a", "api", running, nil))
	if _, bad := d.Observe(pod("a", "api", crashLoop, nil)); bad {
		t.Fatal("repeat within RepeatAfter must be throttled")
	}
	now = now.Add(RepeatAfter + time.Minute)
	d.Observe(pod("a", "api", running, nil))
	if c, bad := d.Observe(pod("a", "api", crashLoop, nil)); !bad || c.Reason != "CrashLoopBackOff" {
		t.Fatal("repeat after RepeatAfter must be reported")
	}
	// A pod first seen through the watch (created after the list) crashing.
	if _, bad := d.Observe(pod("c", "new", crashLoop, nil)); !bad {
		t.Fatal("new pod crashing must be reported")
	}
	d.Forget("c")
	if _, ok := d.crashing["c"]; ok {
		t.Fatal("forget")
	}
}

func TestWatchGroupsCrashes(t *testing.T) {
	kube := fake.NewSimpleClientset(pod("a", "api", running, nil))
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var mu sync.Mutex
	var got [][]Crash
	det := NewDetector()
	b := newBatcher(ctx, 50*time.Millisecond, func(c []Crash) { mu.Lock(); got = append(got, c); mu.Unlock() })
	go func() { _ = watchOnce(ctx, kube, det, b.add) }()

	time.Sleep(50 * time.Millisecond) // list + watch established
	_, _ = kube.CoreV1().Pods("ns").Update(ctx, pod("a", "api", crashLoop, nil), metav1.UpdateOptions{})
	_, _ = kube.CoreV1().Pods("ns").Create(ctx, pod("n", "worker", crashLoop, nil), metav1.CreateOptions{})

	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(got)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	mu.Lock()
	defer mu.Unlock()
	if len(got) != 1 || len(got[0]) != 2 {
		t.Fatalf("%+v", got)
	}
}

func TestSummary(t *testing.T) {
	tr := func(pt, en string) string { return en }
	title, body := Summary("prod", []Crash{{Namespace: "ns", Pod: "api", Container: "app", Reason: "OOMKilled"}}, tr)
	if title != "prod: pod in OOMKilled" || body != "ns/api (app)" {
		t.Fatal(title, body)
	}
	many := []Crash{{Namespace: "a", Pod: "5"}, {Namespace: "a", Pod: "1"}, {Namespace: "a", Pod: "3"}, {Namespace: "a", Pod: "2"}, {Namespace: "a", Pod: "4"}}
	title, body = Summary("prod", many, tr)
	if title != "prod: 5 pods crashing" || !strings.HasPrefix(body, "a/1, a/2, a/3 and 2 more") {
		t.Fatal(title, body)
	}
}
