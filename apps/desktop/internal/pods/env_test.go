package pods

import (
	"context"
	"testing"

	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
)

func TestEnvResolvesConfigMapsAndHidesSecrets(t *testing.T) {
	kube := fake.NewSimpleClientset(
		&corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "app", Namespace: "ns"}, Data: map[string]string{"LOG_LEVEL": "info", "URL": "http://db"}},
		&corev1.Secret{ObjectMeta: metav1.ObjectMeta{Name: "db", Namespace: "ns"}, Data: map[string][]byte{"PASSWORD": []byte("s3cret"), "USER": []byte("app")}},
	)
	yes := true
	spec := corev1.PodSpec{Containers: []corev1.Container{{
		Name: "api",
		EnvFrom: []corev1.EnvFromSource{
			{ConfigMapRef: &corev1.ConfigMapEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: "app"}}},
			{SecretRef: &corev1.SecretEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: "db"}}, Prefix: "DB_"},
			{ConfigMapRef: &corev1.ConfigMapEnvSource{LocalObjectReference: corev1.LocalObjectReference{Name: "opt"}, Optional: &yes}},
		},
		Env: []corev1.EnvVar{
			{Name: "LOG_LEVEL", Value: "debug"},
			{Name: "POD", ValueFrom: &corev1.EnvVarSource{FieldRef: &corev1.ObjectFieldSelector{FieldPath: "metadata.name"}}},
			{Name: "IP", ValueFrom: &corev1.EnvVarSource{FieldRef: &corev1.ObjectFieldSelector{FieldPath: "status.podIP"}}},
			{Name: "TOKEN", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "db"}, Key: "TOKEN"}}},
			{Name: "GONE", ValueFrom: &corev1.EnvVarSource{ConfigMapKeyRef: &corev1.ConfigMapKeySelector{LocalObjectReference: corev1.LocalObjectReference{Name: "missing"}, Key: "x"}}},
		},
	}}}
	pod := &corev1.Pod{ObjectMeta: metav1.ObjectMeta{Name: "api-1"}, Status: corev1.PodStatus{PodIP: "10.0.0.7"}}

	env := Env(context.Background(), kube, "ns", spec, pod)
	if len(env) != 1 {
		t.Fatalf("%+v", env)
	}
	got := map[string]EnvRow{}
	for _, v := range env[0].Vars {
		if !v.Overridden {
			got[v.Name] = v
		}
		if v.Secret && v.Value != "" {
			t.Fatalf("secret value leaked: %+v", v)
		}
	}
	check := func(name, value, kind string) {
		t.Helper()
		if v, ok := got[name]; !ok || v.Value != value || v.Kind != kind {
			t.Errorf("%s: %+v", name, got[name])
		}
	}
	check("LOG_LEVEL", "debug", "value") // env overrides envFrom
	check("URL", "http://db", "configMap")
	check("DB_PASSWORD", "", "secret")
	check("DB_USER", "", "secret")
	if got["DB_USER"].Key != "USER" || got["TOKEN"].Key != "TOKEN" {
		t.Errorf("secret keys: %+v %+v", got["DB_USER"], got["TOKEN"])
	}
	check("POD", "api-1", "field")
	check("IP", "10.0.0.7", "field")
	if !got["TOKEN"].Missing || got["TOKEN"].SourceName != "db" {
		t.Errorf("missing secret key: %+v", got["TOKEN"])
	}
	if !got["GONE"].Missing {
		t.Errorf("missing configmap: %+v", got["GONE"])
	}
	if len(env[0].Notes) != 1 || env[0].Notes[0] != "configMap missing: not found" {
		t.Errorf("notes (optional source must not be reported): %v", env[0].Notes)
	}
	overridden := 0
	for _, v := range env[0].Vars {
		if v.Overridden {
			overridden++
			if v.Name != "LOG_LEVEL" || v.Value != "info" {
				t.Errorf("wrong overridden row: %+v", v)
			}
		}
	}
	if overridden != 1 {
		t.Errorf("overridden: %d", overridden)
	}

	// Workload template: no pod, so fields stay unresolved.
	if v := Env(context.Background(), kube, "ns", spec, nil)[0].Vars; v[len(v)-4].Value != "" {
		t.Errorf("field resolved without a pod: %+v", v[len(v)-4])
	}
}
