// Package proposal turns a bounded, untrusted suggestion into a demo candidate.
package proposal

import (
	"encoding/json"
	"errors"
	"io"

	kjson "sigs.k8s.io/json"

	"github.com/fahrimert/kube-verdict/internal/manifest"
)

const maxBytes = 1024

type request struct {
	ReadOnlyRootFilesystem *bool `json:"readOnlyRootFilesystem"`
	WritableTmp            *bool `json:"writableTmp"`
}

func parse(suggestion io.Reader) (request, error) {
	data, err := io.ReadAll(io.LimitReader(suggestion, maxBytes+1))
	if err != nil || len(data) > maxBytes {
		return request{}, errors.New("cannot read proposal within 1024 bytes")
	}
	var r request
	// Keep errors independent of the input. Even field names are untrusted.
	strict, err := kjson.UnmarshalStrict(data, &r)
	if err != nil || len(strict) != 0 || r.ReadOnlyRootFilesystem == nil || r.WritableTmp == nil {
		return request{}, errors.New("expected exactly two boolean fields, readOnlyRootFilesystem and writableTmp")
	}
	if !*r.ReadOnlyRootFilesystem {
		return request{}, errors.New("readOnlyRootFilesystem must be true")
	}
	return r, nil
}

// Generate reads a fresh trusted baseline. The suggestion controls only
// whether to add the fixed scratch volume. It cannot provide Kubernetes fields.
func Generate(baseline, suggestion io.Reader) ([]byte, error) {
	r, err := parse(suggestion)
	if err != nil {
		return nil, err
	}

	// Keep the original object shape so that omitted fields stay omitted.
	d, err := manifest.ReadDemo(baseline)
	if err != nil {
		return nil, err
	}
	meta, _ := d["metadata"].(map[string]any)
	spec, _ := d["spec"].(map[string]any)
	template, _ := spec["template"].(map[string]any)
	pod, _ := template["spec"].(map[string]any)
	containers, _ := pod["containers"].([]any)
	if d["apiVersion"] != "apps/v1" || d["kind"] != "Deployment" ||
		meta["name"] != "demo" || meta["namespace"] != "kube-verdict-test" ||
		len(containers) != 1 || pod["initContainers"] != nil || pod["ephemeralContainers"] != nil || pod["volumes"] != nil {
		return nil, errors.New("expected the demo baseline Deployment")
	}
	c, _ := containers[0].(map[string]any)
	sc, _ := c["securityContext"].(map[string]any)
	if c["name"] != "demo" || c["image"] != "kube-verdict-demo:local" || c["volumeMounts"] != nil ||
		sc["readOnlyRootFilesystem"] != false {
		return nil, errors.New("expected the unpatched demo container")
	}

	sc["readOnlyRootFilesystem"] = true
	if *r.WritableTmp {
		c["volumeMounts"] = []any{map[string]any{"name": "tmp", "mountPath": "/tmp"}}
		pod["volumes"] = []any{map[string]any{
			"name": "tmp", "emptyDir": map[string]any{"medium": "Memory", "sizeLimit": "16Mi"},
		}}
	}
	return json.Marshal(d)
}
