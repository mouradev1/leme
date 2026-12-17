package ops

import (
	"context"
	"fmt"
	"strconv"
	"time"

	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"

	"leme/internal/cluster"
	"leme/internal/resources"
)

// TriggerCronJob == `kubectl create job --from=cronjob/<name>`: a Job built
// from the CronJob's template, owned by it (so it shows in its history and is
// garbage-collected with it). Returns the new Job's name.
func TriggerCronJob(ctx context.Context, s *cluster.Session, ns, name string) (string, error) {
	cj, err := s.Kube.BatchV1().CronJobs(ns).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return "", err
	}
	annotations := map[string]string{"cronjob.kubernetes.io/instantiate": "manual"}
	for k, v := range cj.Spec.JobTemplate.Annotations {
		annotations[k] = v
	}
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:            manualJobName(name, time.Now()),
			Namespace:       ns,
			Labels:          cj.Spec.JobTemplate.Labels,
			Annotations:     annotations,
			OwnerReferences: []metav1.OwnerReference{*metav1.NewControllerRef(cj, batchv1.SchemeGroupVersion.WithKind("CronJob"))},
		},
		Spec: cj.Spec.JobTemplate.Spec,
	}
	out, err := s.Kube.BatchV1().Jobs(ns).Create(ctx, job, metav1.CreateOptions{FieldManager: resources.ActionFieldManager})
	if err != nil {
		return "", err
	}
	return out.Name, nil
}

// manualJobName: "<cronjob>-manual-<unix seconds>", cut to fit the 63
// characters a Job name may have (its pods add a suffix of their own).
func manualJobName(cron string, now time.Time) string {
	suffix := "-manual-" + strconv.FormatInt(now.Unix(), 10)
	if max := 52 - len(suffix); len(cron) > max {
		cron = cron[:max]
	}
	return cron + suffix
}

// SuspendCronJob turns scheduling off (true) or back on (false). Jobs already
// running are not touched, as with `kubectl patch ... spec.suspend`.
func SuspendCronJob(ctx context.Context, s *cluster.Session, ns, name string, suspend bool) error {
	patch := fmt.Sprintf(`{"spec":{"suspend":%t}}`, suspend)
	_, err := s.Kube.BatchV1().CronJobs(ns).
		Patch(ctx, name, types.MergePatchType, []byte(patch), metav1.PatchOptions{FieldManager: resources.ActionFieldManager})
	return err
}
