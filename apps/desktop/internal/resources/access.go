package resources

import (
	"context"
	"sync"

	authv1 "k8s.io/api/authorization/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

// AccessCheck is one "can I <verb> <resource>" question, as in
// `kubectl auth can-i`.
type AccessCheck struct {
	Verb        string `json:"verb"`
	Group       string `json:"group"`
	Resource    string `json:"resource"`
	Subresource string `json:"subresource"`
	Namespace   string `json:"namespace"`
}

// maxAccessChecks bounds one call (the UI asks for a handful at a time).
const maxAccessChecks = 64

// CanI answers each check with a SelfSubjectAccessReview, the same request
// `kubectl auth can-i` makes; the cluster's own RBAC (or Rancher's, through
// its proxy) decides. A check that could not be asked is answered true, so
// the UI never hides an action because of a hiccup: the action itself still
// fails with the server's message if it is really forbidden.
func CanI(ctx context.Context, kube kubernetes.Interface, checks []AccessCheck) []bool {
	if len(checks) > maxAccessChecks {
		checks = checks[:maxAccessChecks]
	}
	out := make([]bool, len(checks))
	var wg sync.WaitGroup
	sem := make(chan struct{}, 8)
	for i, c := range checks {
		wg.Add(1)
		go func() {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			r, err := kube.AuthorizationV1().SelfSubjectAccessReviews().Create(ctx, &authv1.SelfSubjectAccessReview{
				Spec: authv1.SelfSubjectAccessReviewSpec{ResourceAttributes: &authv1.ResourceAttributes{
					Verb: c.Verb, Group: c.Group, Resource: c.Resource, Subresource: c.Subresource, Namespace: c.Namespace,
				}},
			}, metav1.CreateOptions{})
			out[i] = err != nil || r.Status.Allowed
		}()
	}
	wg.Wait()
	return out
}
