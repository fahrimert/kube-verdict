package v1alpha1

import (
	"encoding/json"
	"reflect"
	"testing"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/runtime/schema"
)

func TestRegisterValidationRun(t *testing.T) {
	scheme := runtime.NewScheme()
	if err := AddToScheme(scheme); err != nil {
		t.Fatal(err)
	}
	group := schema.GroupVersion{Group: "kubeverdict.fahrimert.github.io", Version: "v1alpha1"}
	for kind, want := range map[string]runtime.Object{
		"ValidationRun":     &ValidationRun{},
		"ValidationRunList": &ValidationRunList{},
	} {
		got, err := scheme.New(group.WithKind(kind))
		if err != nil || reflect.TypeOf(got) != reflect.TypeOf(want) {
			t.Errorf("%s registered as %T, error %v", kind, got, err)
		}
	}
}

func TestNewRequestOmitsStatusAndUsesServerDefault(t *testing.T) {
	run := ValidationRun{Spec: ValidationRunSpec{Experiment: "readonly-demo", SandboxRef: "local-kind"}}
	data, err := json.Marshal(run)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if err := json.Unmarshal(data, &fields); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"experiment": "readonly-demo", "sandboxRef": "local-kind"}
	if _, ok := fields["status"]; ok || !reflect.DeepEqual(fields["spec"], want) {
		t.Fatalf("unexpected request: %s", data)
	}
}

func TestDeepCopyKeepsCachedRequestIndependent(t *testing.T) {
	timeout := int32(600)
	run := ValidationRun{
		Spec:   ValidationRunSpec{TimeoutSeconds: &timeout},
		Status: ValidationRunStatus{Conditions: []metav1.Condition{{Type: "Finished", Status: metav1.ConditionFalse}}},
	}
	copy := run.DeepCopy()
	*copy.Spec.TimeoutSeconds = 60
	copy.Status.Conditions[0].Status = metav1.ConditionTrue
	if *run.Spec.TimeoutSeconds != 600 || run.Status.Conditions[0].Status != metav1.ConditionFalse {
		t.Fatal("editing a copy changed the original request")
	}
}
