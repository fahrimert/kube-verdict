// Package manifest reads the local demo documents for scanning and generation.
package manifest

import (
	"bufio"
	"errors"
	"io"

	"k8s.io/apimachinery/pkg/util/yaml"
)

// ReadDemo reads one YAML document and supplies the sandbox namespace if omitted.
func ReadDemo(input io.Reader) (map[string]any, error) {
	reader := yaml.NewYAMLReader(bufio.NewReader(input))
	data, err := reader.Read()
	if err != nil {
		return nil, errors.New("expected a Deployment document")
	}
	if _, err := reader.Read(); err != io.EOF {
		return nil, errors.New("expected just one Deployment document")
	}
	var object map[string]any
	if err := yaml.UnmarshalStrict(data, &object); err != nil {
		return nil, errors.New("invalid demo YAML")
	}
	// Match the explicit namespace used by the Kind runner.
	meta, ok := object["metadata"].(map[string]any)
	if !ok {
		return nil, errors.New("missing Deployment metadata")
	}
	if _, exists := meta["namespace"]; !exists {
		meta["namespace"] = "kube-verdict-test"
	}
	return object, nil
}
