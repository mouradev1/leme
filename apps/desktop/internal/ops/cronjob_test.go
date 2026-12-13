package ops

import (
	"context"
	"strings"
	"testing"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"

	"leme/internal/cluster"
)

func TestTriggerAndSuspendCronJob(t *testing.T) {
	cj := &batchv1.CronJob{
		ObjectMeta: metav1.ObjectMeta{Name: "backup", Namespace: "ns", UID: "c1"},
		Spec: batchv1.CronJobSpec{
			Schedule: "0 3 * * *",
			JobTemplate: batchv1.JobTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"app": "backup"}, Annotations: map[string]string{"team": "db"}},
				Spec: batchv1.JobSpec{Template: corev1.PodTemplateSpec{Spec: corev1.PodSpec{
					RestartPolicy: corev1.RestartPolicyNever,
					Containers:    []corev1.Container{{Name: "b", Image: "backup:1"}},
				}}},
			},
		},
	}
	s := &cluster.Session{Kube: fake.NewSimpleClientset(cj)}
	ctx := context.Background()

	name, err := TriggerCronJob(ctx, s, "ns", "backup")
	if err != nil {
		t.Fatal(err)
	}
	job, err := s.Kube.BatchV1().Jobs("ns").Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(job.Name, "backup-manual-") || job.Labels["app"] != "backup" {
		t.Fatalf("job meta: %+v", job.ObjectMeta)
	}
	if job.Annotations["cronjob.kubernetes.io/instantiate"] != "manual" || job.Annotations["team"] != "db" {
		t.Fatalf("annotations: %v", job.Annotations)
	}
	if len(job.OwnerReferences) != 1 || job.OwnerReferences[0].UID != "c1" || job.OwnerReferences[0].Kind != "CronJob" {
		t.Fatalf("owner: %+v", job.OwnerReferences)
	}
	if job.Spec.Template.Spec.Containers[0].Image != "backup:1" {
		t.Fatal("template not copied")
	}
	if _, err := TriggerCronJob(ctx, s, "ns", "missing"); err == nil {
		t.Fatal("missing cronjob accepted")
	}

	if err := SuspendCronJob(ctx, s, "ns", "backup", true); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Kube.BatchV1().CronJobs("ns").Get(ctx, "backup", metav1.GetOptions{})
	if got.Spec.Suspend == nil || !*got.Spec.Suspend {
		t.Fatal("not suspended")
	}
	if err := SuspendCronJob(ctx, s, "ns", "backup", false); err != nil {
		t.Fatal(err)
	}
	got, _ = s.Kube.BatchV1().CronJobs("ns").Get(ctx, "backup", metav1.GetOptions{})
	if got.Spec.Suspend == nil || *got.Spec.Suspend {
		t.Fatal("not resumed")
	}
}

func TestManualJobName(t *testing.T) {
	at := time.Unix(1700000000, 0)
	if got := manualJobName("backup", at); got != "backup-manual-1700000000" {
		t.Fatal(got)
	}
	long := strings.Repeat("x", 80)
	if got := manualJobName(long, at); len(got) != 52 || !strings.HasSuffix(got, "-manual-1700000000") {
		t.Fatalf("%d %s", len(got), got)
	}
}
