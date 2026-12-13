package resources

import (
	"context"
	"errors"
	"testing"

	authv1 "k8s.io/api/authorization/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

func TestCanI(t *testing.T) {
	kube := fake.NewSimpleClientset()
	kube.PrependReactor("create", "selfsubjectaccessreviews", func(a k8stesting.Action) (bool, runtime.Object, error) {
		r := a.(k8stesting.CreateAction).GetObject().(*authv1.SelfSubjectAccessReview)
		attr := r.Spec.ResourceAttributes
		switch {
		case attr.Resource == "secrets":
			return true, nil, errors.New("apiserver hiccup")
		case attr.Verb == "delete" && attr.Namespace == "prod":
			r.Status.Allowed = false
		case attr.Resource == "pods" && attr.Subresource == "exec":
			r.Status.Allowed = attr.Namespace == "dev"
		default:
			r.Status.Allowed = true
		}
		return true, r, nil
	})
	got := CanI(context.Background(), kube, []AccessCheck{
		{Verb: "delete", Resource: "pods", Namespace: "prod"},
		{Verb: "delete", Resource: "pods", Namespace: "dev"},
		{Verb: "create", Resource: "pods", Subresource: "exec", Namespace: "prod"},
		{Verb: "create", Resource: "pods", Subresource: "exec", Namespace: "dev"},
		{Verb: "get", Resource: "secrets", Namespace: "dev"},
	})
	want := []bool{false, true, false, true, true}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("check %d: got %v, want %v (all: %v)", i, got[i], want[i], got)
		}
	}
	if n := len(CanI(context.Background(), kube, make([]AccessCheck, 100))); n != maxAccessChecks {
		t.Fatalf("not bounded: %d", n)
	}
}
