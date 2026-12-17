package api

import (
	"context"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"

	"leme/internal/ops"
	"leme/internal/pods"
	"leme/internal/resources"
	"leme/internal/stream"
)

type ResourceAPI struct{ d *Deps }

func (a *ResourceAPI) Catalog(cluster string) ([]resources.Kind, error) {
	s, err := a.d.session(cluster)
	if err != nil {
		return nil, err
	}
	return resources.Catalog(s)
}

func (a *ResourceAPI) RefreshCatalog(cluster string) ([]resources.Kind, error) {
	s, err := a.d.session(cluster)
	if err != nil {
		return nil, err
	}
	resources.InvalidateCatalog(s)
	return resources.Catalog(s)
}

func (a *ResourceAPI) GetYAML(cluster string, ref resources.Ref, namespace, name string) (string, error) {
	s, err := a.d.session(cluster)
	if err != nil {
		return "", err
	}
	ctx, cancel := reqCtx(s)
	defer cancel()
	return resources.GetYAML(ctx, s, ref, namespace, name)
}

// Apply with opts.DryRun=true is what the editor's "Diff" button calls.
func (a *ResourceAPI) Apply(cluster, yaml string, opts resources.ApplyOptions) (resources.ApplyResult, error) {
	if !opts.DryRun {
		if err := a.d.writable(cluster); err != nil {
			return resources.ApplyResult{}, err
		}
	}
	s, err := a.d.session(cluster)
	if err != nil {
		return resources.ApplyResult{}, err
	}
	ctx, cancel := reqCtx(s)
	defer cancel()
	return resources.Apply(ctx, s, yaml, opts)
}

func (a *ResourceAPI) Delete(cluster string, ref resources.Ref, namespace, name string, force bool) error {
	if err := a.d.writable(cluster); err != nil {
		return err
	}
	s, err := a.d.session(cluster)
	if err != nil {
		return err
	}
	ctx, cancel := reqCtx(s)
	defer cancel()
	return resources.Delete(ctx, s, ref, namespace, name, force)
}

func (a *ResourceAPI) Scale(cluster string, ref resources.Ref, namespace, name string, replicas int32) error {
	if err := a.d.writable(cluster); err != nil {
		return err
	}
	s, err := a.d.session(cluster)
	if err != nil {
		return err
	}
	ctx, cancel := reqCtx(s)
	defer cancel()
	return ops.Scale(ctx, s, ref, namespace, name, replicas)
}

func (a *ResourceAPI) Restart(cluster string, ref resources.Ref, namespace, name string) error {
	if err := a.d.writable(cluster); err != nil {
		return err
	}
	s, err := a.d.session(cluster)
	if err != nil {
		return err
	}
	ctx, cancel := reqCtx(s)
	defer cancel()
	return ops.Restart(ctx, s, ref, namespace, name)
}

func (a *ResourceAPI) Cordon(cluster, node string, cordon bool) error {
	if err := a.d.writable(cluster); err != nil {
		return err
	}
	s, err := a.d.session(cluster)
	if err != nil {
		return err
	}
	ctx, cancel := reqCtx(s)
	defer cancel()
	return ops.Cordon(ctx, s, node, cordon)
}

type DrainEvent struct {
	Type    string `json:"type"` // progress | done | error
	Message string `json:"message"`
}

// Drain can take minutes (PDB retries), so it runs as a subscription that
// streams progress on "drain:<subID>" and can be cancelled with Unsubscribe.
func (a *ResourceAPI) Drain(subID, cluster, node string, opts ops.DrainOptions) error {
	if err := a.d.writable(cluster); err != nil {
		return err
	}
	s, err := a.d.session(cluster)
	if err != nil {
		return err
	}
	topic := "drain:" + subID
	a.d.stream(s, subID, func(ctx context.Context) {
		err := ops.Drain(ctx, s, node, opts, func(line string) {
			a.d.Bus.Emit(topic, DrainEvent{Type: "progress", Message: line})
		})
		if err != nil {
			a.d.Bus.Emit(topic, DrainEvent{Type: "error", Message: err.Error()})
			return
		}
		a.d.Bus.Emit(topic, DrainEvent{Type: "done"})
	})
	return nil
}

type PodContainers struct {
	Containers     []string `json:"containers"`
	InitContainers []string `json:"initContainers"`
}

// PodContainers feeds the Logs/Shell pickers. Table rows carry metadata only,
// so this is fetched on demand when the user opens one of those actions.
func (a *ResourceAPI) PodContainers(cluster, namespace, pod string) (PodContainers, error) {
	s, err := a.d.session(cluster)
	if err != nil {
		return PodContainers{}, err
	}
	ctx, cancel := reqCtx(s)
	defer cancel()
	p, err := s.Kube.CoreV1().Pods(namespace).Get(ctx, pod, metav1.GetOptions{})
	if err != nil {
		return PodContainers{}, err
	}
	var out PodContainers
	for _, c := range p.Spec.Containers {
		out.Containers = append(out.Containers, c.Name)
	}
	for _, c := range p.Spec.InitContainers {
		out.InitContainers = append(out.InitContainers, c.Name)
	}
	return out, nil
}

// GetData returns the text data of a ConfigMap or Secret (decoded) for the
// details panel. resource is "configmaps" or "secrets".
func (a *ResourceAPI) GetData(cluster, resource, namespace, name string) (resources.ObjectData, error) {
	s, err := a.d.session(cluster)
	if err != nil {
		return resources.ObjectData{}, err
	}
	ctx, cancel := reqCtx(s)
	defer cancel()
	return resources.GetData(ctx, s, resource, namespace, name)
}

// SetData saves edited keys; returns the new resourceVersion.
func (a *ResourceAPI) SetData(cluster, resource, namespace, name string, data map[string]string, resourceVersion string) (string, error) {
	if err := a.d.writable(cluster); err != nil {
		return "", err
	}
	s, err := a.d.session(cluster)
	if err != nil {
		return "", err
	}
	ctx, cancel := reqCtx(s)
	defer cancel()
	return resources.SetData(ctx, s, resource, namespace, name, data, resourceVersion)
}

// PodDetails returns the structured pod view plus the restart diagnosis.
func (a *ResourceAPI) PodDetails(cluster, namespace, name string) (pods.Details, error) {
	s, err := a.d.session(cluster)
	if err != nil {
		return pods.Details{}, err
	}
	ctx, cancel := reqCtx(s)
	defer cancel()
	return pods.Get(ctx, s.Kube, namespace, name)
}

// PodSelector returns the pod label selector of a workload or Service.
func (a *ResourceAPI) PodSelector(cluster string, ref resources.Ref, namespace, name string) (string, error) {
	s, err := a.d.session(cluster)
	if err != nil {
		return "", err
	}
	ctx, cancel := reqCtx(s)
	defer cancel()
	return resources.SelectorOf(ctx, s, ref, namespace, name)
}

// WorkloadPods returns the pod/container log targets of a Deployment,
// StatefulSet, DaemonSet, ReplicaSet, Job or Service (by its pod selector).
func (a *ResourceAPI) WorkloadPods(cluster string, ref resources.Ref, namespace, name string) (resources.WorkloadPods, error) {
	s, err := a.d.session(cluster)
	if err != nil {
		return resources.WorkloadPods{}, err
	}
	ctx, cancel := reqCtx(s)
	defer cancel()
	return resources.PodsOf(ctx, s, ref, namespace, name)
}

// Search finds objects by name for the command palette (metadata only).
func (a *ResourceAPI) Search(cluster string, namespaces []string, query string) ([]resources.SearchHit, error) {
	s, err := a.d.session(cluster)
	if err != nil {
		return nil, err
	}
	ctx, cancel := reqCtx(s)
	defer cancel()
	return resources.Search(ctx, s, namespaces, query, 40)
}

// Rollout returns a Deployment's rollout progress and revision history.
func (a *ResourceAPI) Rollout(cluster, namespace, name string) (ops.Rollout, error) {
	s, err := a.d.session(cluster)
	if err != nil {
		return ops.Rollout{}, err
	}
	ctx, cancel := reqCtx(s)
	defer cancel()
	return ops.RolloutStatus(ctx, s, namespace, name)
}

// RolloutUndo rolls a Deployment back to a revision (0 = previous).
func (a *ResourceAPI) RolloutUndo(cluster, namespace, name string, revision int64) (int64, error) {
	if err := a.d.writable(cluster); err != nil {
		return 0, err
	}
	s, err := a.d.session(cluster)
	if err != nil {
		return 0, err
	}
	ctx, cancel := reqCtx(s)
	defer cancel()
	return ops.RolloutUndo(ctx, s, namespace, name, revision)
}

// TailLogs returns the last lines of a container's log (no streaming), for the
// pod details panel. lines is clamped to 1..200; long lines are cut.
func (a *ResourceAPI) TailLogs(cluster, namespace, pod, container string, lines int) ([]string, error) {
	s, err := a.d.session(cluster)
	if err != nil {
		return nil, err
	}
	ctx, cancel := reqCtx(s)
	defer cancel()
	return stream.TailLines(ctx, s.Kube, namespace, pod, container, int64(min(max(lines, 1), 200)))
}

// TriggerCronJob runs a CronJob now (a Job from its template) and returns the
// new Job's name.
func (a *ResourceAPI) TriggerCronJob(cluster, namespace, name string) (string, error) {
	if err := a.d.writable(cluster); err != nil {
		return "", err
	}
	s, err := a.d.session(cluster)
	if err != nil {
		return "", err
	}
	ctx, cancel := reqCtx(s)
	defer cancel()
	return ops.TriggerCronJob(ctx, s, namespace, name)
}

// SuspendCronJob pauses (true) or resumes (false) a CronJob's schedule.
func (a *ResourceAPI) SuspendCronJob(cluster, namespace, name string, suspend bool) error {
	if err := a.d.writable(cluster); err != nil {
		return err
	}
	s, err := a.d.session(cluster)
	if err != nil {
		return err
	}
	ctx, cancel := reqCtx(s)
	defer cancel()
	return ops.SuspendCronJob(ctx, s, namespace, name, suspend)
}

// RevisionTemplate returns a Deployment revision's pod template as YAML.
func (a *ResourceAPI) RevisionTemplate(cluster, namespace, name string, revision int64) (string, error) {
	s, err := a.d.session(cluster)
	if err != nil {
		return "", err
	}
	ctx, cancel := reqCtx(s)
	defer cancel()
	return ops.RevisionTemplate(ctx, s, namespace, name, revision)
}

// CanI answers "can I <verb> <resource>" for each check (true when unknown),
// so the UI can hide actions the user's RBAC does not allow.
func (a *ResourceAPI) CanI(cluster string, checks []resources.AccessCheck) ([]bool, error) {
	s, err := a.d.session(cluster)
	if err != nil {
		return nil, err
	}
	ctx, cancel := reqCtx(s)
	defer cancel()
	return resources.CanI(ctx, s.Kube, checks), nil
}

// PodEnv returns the environment of each container of a pod, with ConfigMap
// values and downward-API fields resolved (Secret values are not sent).
func (a *ResourceAPI) PodEnv(cluster, namespace, name string) ([]pods.ContainerEnv, error) {
	s, err := a.d.session(cluster)
	if err != nil {
		return nil, err
	}
	ctx, cancel := reqCtx(s)
	defer cancel()
	p, err := s.Kube.CoreV1().Pods(namespace).Get(ctx, name, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	return pods.Env(ctx, s.Kube, namespace, p.Spec, p), nil
}

// WorkloadEnv returns the environment defined in a workload's pod template
// (Deployment, StatefulSet, DaemonSet, ReplicaSet, Job, CronJob).
func (a *ResourceAPI) WorkloadEnv(cluster string, ref resources.Ref, namespace, name string) ([]pods.ContainerEnv, error) {
	s, err := a.d.session(cluster)
	if err != nil {
		return nil, err
	}
	ctx, cancel := reqCtx(s)
	defer cancel()
	spec, err := resources.PodTemplateOf(ctx, s, ref, namespace, name)
	if err != nil {
		return nil, err
	}
	return pods.Env(ctx, s.Kube, namespace, spec, nil), nil
}

// ServiceEndpoints returns a Service's ports and the pod addresses behind it.
func (a *ResourceAPI) ServiceEndpoints(cluster, namespace, name string) (resources.ServiceEndpoints, error) {
	s, err := a.d.session(cluster)
	if err != nil {
		return resources.ServiceEndpoints{}, err
	}
	ctx, cancel := reqCtx(s)
	defer cancel()
	return resources.EndpointsOf(ctx, s.Kube, namespace, name)
}

// IngressRules returns an Ingress as host + path rows with their backends.
func (a *ResourceAPI) IngressRules(cluster, namespace, name string) (resources.IngressRules, error) {
	s, err := a.d.session(cluster)
	if err != nil {
		return resources.IngressRules{}, err
	}
	ctx, cancel := reqCtx(s)
	defer cancel()
	return resources.IngressRulesOf(ctx, s.Kube, namespace, name)
}
