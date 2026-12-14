package resources

import "testing"

func TestPodSpecFrom(t *testing.T) {
	c := map[string]any{"containers": []any{map[string]any{"name": "app", "image": "app:1", "env": []any{map[string]any{"name": "A", "value": "1"}}}}}
	dep := map[string]any{"spec": map[string]any{"template": map[string]any{"spec": c}}}
	cron := map[string]any{"spec": map[string]any{"jobTemplate": map[string]any{"spec": map[string]any{"template": map[string]any{"spec": c}}}}}
	for name, obj := range map[string]map[string]any{"deployment": dep, "cronjob": cron} {
		spec, err := podSpecFrom(obj)
		if err != nil || len(spec.Containers) != 1 || spec.Containers[0].Env[0].Value != "1" {
			t.Fatalf("%s: %+v %v", name, spec, err)
		}
	}
	if _, err := podSpecFrom(map[string]any{"spec": map[string]any{"replicas": int64(1)}}); err == nil {
		t.Fatal("object without template accepted")
	}
}
