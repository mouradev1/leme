package stream

import (
	"bufio"
	"context"
	"errors"
	"io"
	"time"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes"
)

// OlderTarget asks for the lines of one container logged before Before (the
// timestamp of the oldest line the UI holds). Have is how many lines of this
// container the UI holds, so the request reaches past them.
type OlderTarget struct {
	Pod       string `json:"pod"`
	Container string `json:"container"`
	Have      int64  `json:"have"`
	Before    string `json:"before"`
}

type OlderRequest struct {
	Namespace    string        `json:"namespace"`
	Targets      []OlderTarget `json:"targets"`
	Count        int64         `json:"count"` // lines wanted per target
	SinceSeconds int64         `json:"sinceSeconds"`
	Previous     bool          `json:"previous"`
}

// OlderResult holds the older lines in log order (per target) and, for each
// target "pod/container", whether the start of its log was reached.
type OlderResult struct {
	Lines  []LogLine         `json:"lines"`
	Start  map[string]bool   `json:"start"`
	Errors map[string]string `json:"errors,omitempty"`
}

// The API only reads logs from the end, so "older" means asking for a longer
// tail (Have+Count) and keeping what is strictly before Before. Comparing
// timestamps, not counts, keeps it exact while new lines keep arriving.
func Older(ctx context.Context, kube kubernetes.Interface, req OlderRequest) OlderResult {
	res := OlderResult{Start: map[string]bool{}}
	count := min(max(req.Count, 1), 5000)
	for _, t := range req.Targets {
		key := t.Pod + "/" + t.Container
		lines, start, err := older(ctx, kube, req, t, count)
		if err != nil {
			if res.Errors == nil {
				res.Errors = map[string]string{}
			}
			res.Errors[key] = err.Error()
			continue
		}
		res.Lines = append(res.Lines, lines...)
		res.Start[key] = start
	}
	return res
}

func older(ctx context.Context, kube kubernetes.Interface, req OlderRequest, t OlderTarget, count int64) ([]LogLine, bool, error) {
	before, err := time.Parse(time.RFC3339Nano, t.Before)
	if err != nil {
		return nil, false, errors.New("invalid timestamp: " + t.Before)
	}
	want := t.Have + count
	opts := &corev1.PodLogOptions{Container: t.Container, Timestamps: true, Previous: req.Previous, TailLines: &want}
	if req.SinceSeconds > 0 {
		opts.SinceSeconds = &req.SinceSeconds
	}
	rc, err := kube.CoreV1().Pods(req.Namespace).GetLogs(t.Pod, opts).Stream(ctx)
	if err != nil {
		return nil, false, err
	}
	defer rc.Close()

	target := LogTarget{Pod: t.Pod, Container: t.Container}
	var all []LogLine
	r := bufio.NewReaderSize(rc, 32<<10)
	for {
		raw, rerr := r.ReadString('\n')
		if len(raw) > 0 {
			if raw[len(raw)-1] == '\n' {
				raw = raw[:len(raw)-1]
			}
			all = append(all, newLine(target, raw))
		}
		if rerr != nil {
			if !errors.Is(rerr, io.EOF) {
				return nil, false, rerr
			}
			break
		}
	}
	// Fewer lines than asked for: the log has nothing older.
	return pickOlder(all, before, count), int64(len(all)) < want, nil
}

// pickOlder keeps the last `count` lines stamped strictly before `before`.
func pickOlder(all []LogLine, before time.Time, count int64) []LogLine {
	var out []LogLine
	for _, l := range all {
		if ts, err := time.Parse(time.RFC3339Nano, l.TS); err == nil && ts.Before(before) {
			out = append(out, l)
		}
	}
	if int64(len(out)) > count {
		out = out[int64(len(out))-count:]
	}
	return out
}
