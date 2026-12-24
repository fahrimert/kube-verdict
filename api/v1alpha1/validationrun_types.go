package v1alpha1

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
)

// ValidationRunSpec selects a fixed experiment. Create a new request to change it.
// +kubebuilder:validation:XValidation:rule="self == oldSelf",message="spec is immutable"
type ValidationRunSpec struct {
	// Experiment selects the built-in read-only filesystem comparison.
	// +kubebuilder:validation:Enum=readonly-demo
	Experiment string `json:"experiment"`

	// SandboxRef selects the local worker's disposable Kind profile.
	// +kubebuilder:validation:Enum=local-kind
	SandboxRef string `json:"sandboxRef"`

	// TimeoutSeconds limits the experiment before cancellation and cleanup.
	// +kubebuilder:default=600
	// +kubebuilder:validation:Minimum=60
	// +kubebuilder:validation:Maximum=600
	// +optional
	TimeoutSeconds *int32 `json:"timeoutSeconds,omitempty"`
}

// Verdict is the decision for one candidate under the tested conditions.
// +kubebuilder:validation:Enum=PASS;FAIL;INCONCLUSIVE
type Verdict string

// WorkerObservation is the local worker's last progress or result message.
// Only the controller publishes the final decisions to status.
type WorkerObservation struct {
	// +kubebuilder:validation:Enum=Running;Baseline;Candidate;Finished;Error
	Stage string `json:"stage"`
	// +kubebuilder:validation:Pattern="^kv-[0-9a-f]{12}$"
	RunID           string  `json:"runID,omitempty"`
	CandidateA      Verdict `json:"candidateA,omitempty"`
	CandidateB      Verdict `json:"candidateB,omitempty"`
	CleanupVerified bool    `json:"cleanupVerified,omitempty"`
}

// ValidationRunStatus summarizes the experiment without embedding logs or credentials.
// +kubebuilder:validation:XValidation:rule="self.phase != 'Completed' || (has(self.evidenceRef) && has(self.candidateA) && has(self.candidateB) && self.candidateA != 'INCONCLUSIVE' && self.candidateB != 'INCONCLUSIVE')",message="completion requires evidence and two conclusive verdicts"
// +kubebuilder:validation:XValidation:rule="self.phase != 'Inconclusive' || (has(self.candidateA) && has(self.candidateB) && self.candidateA == 'INCONCLUSIVE' && self.candidateB == 'INCONCLUSIVE')",message="an inconclusive run requires two INCONCLUSIVE verdicts"
// +kubebuilder:validation:XValidation:rule="self.phase in ['Completed', 'Inconclusive'] || (!has(self.candidateA) && !has(self.candidateB))",message="verdicts require a terminal phase"
type ValidationRunStatus struct {
	// ObservedGeneration identifies the request generation being processed.
	// +kubebuilder:validation:Minimum=1
	ObservedGeneration int64 `json:"observedGeneration"`

	// Phase tracks progress independently of the candidate verdicts.
	// +kubebuilder:validation:Enum=Pending;Running;Baseline;Candidate;Evaluating;Completed;Inconclusive
	Phase string `json:"phase"`

	// Worker contains the latest message from the trusted local runner.
	// +optional
	Worker *WorkerObservation `json:"worker,omitempty"`

	// CandidateA is the result for a read-only root filesystem.
	// +optional
	CandidateA Verdict `json:"candidateA,omitempty"`

	// CandidateB is the result with an additional writable /tmp volume.
	// +optional
	CandidateB Verdict `json:"candidateB,omitempty"`

	// EvidenceRef is the run ID of the local evidence bundle.
	// +kubebuilder:validation:Pattern="^kv-[0-9a-f]{12}$"
	// +optional
	EvidenceRef string `json:"evidenceRef,omitempty"`

	// Conditions describe the observed state of the experiment.
	// +listType=map
	// +listMapKey=type
	// +optional
	Conditions []metav1.Condition `json:"conditions,omitempty"`
}

// +kubebuilder:object:root=true
// +kubebuilder:subresource:status
// +kubebuilder:resource:scope=Namespaced
// +kubebuilder:printcolumn:name="Phase",type=string,JSONPath=".status.phase"
// +kubebuilder:printcolumn:name="A",type=string,JSONPath=".status.candidateA"
// +kubebuilder:printcolumn:name="B",type=string,JSONPath=".status.candidateB"
// +kubebuilder:printcolumn:name="Evidence",type=string,JSONPath=".status.evidenceRef"
// +kubebuilder:printcolumn:name="Age",type=date,JSONPath=".metadata.creationTimestamp"

// ValidationRun is the Schema for the validationruns API
type ValidationRun struct {
	metav1.TypeMeta `json:",inline"`

	// metadata is a standard object metadata
	// +optional
	metav1.ObjectMeta `json:"metadata,omitzero"`

	// spec defines the desired state of ValidationRun
	// +required
	Spec ValidationRunSpec `json:"spec"`

	// status defines the observed state of ValidationRun
	// +optional
	Status ValidationRunStatus `json:"status,omitzero"`
}

// +kubebuilder:object:root=true

// ValidationRunList contains a list of ValidationRun
type ValidationRunList struct {
	metav1.TypeMeta `json:",inline"`
	metav1.ListMeta `json:"metadata,omitzero"`
	Items           []ValidationRun `json:"items"`
}

func init() {
	SchemeBuilder.Register(func(s *runtime.Scheme) error {
		s.AddKnownTypes(SchemeGroupVersion, &ValidationRun{}, &ValidationRunList{})
		return nil
	})
}
