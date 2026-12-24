package control

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestRejectUnverifiedControlPlane(t *testing.T) {
	t.Chdir(t.TempDir())
	t.Setenv("KUBECONFIG", "/unrelated/config")
	const name = "kv-abcdef01-123"
	const config = `apiVersion: v1
kind: Config
current-context: kind-kv-abcdef01-123
contexts:
- name: kind-kv-abcdef01-123
  context:
    cluster: kind-kv-abcdef01-123
    user: kind-kv-abcdef01-123
clusters:
- name: kind-kv-abcdef01-123
  cluster:
    server: https://example.invalid:6443
    certificate-authority-data: Y2E=
users:
- name: kind-kv-abcdef01-123
  user:
    client-certificate-data: Y2VydA==
    client-key-data: a2V5
`
	if err := os.MkdirAll(filepath.Join(".tools", name), 0700); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, uid, config, want string }{
		{"", "uid", config, "explicit local"},
		{"../other", "uid", config, "explicit local"},
		{name, "", config, "explicit local"},
		{name, "uid", strings.Replace(config, "current-context: kind-kv-abcdef01-123", "current-context: foreign", 1), "unexpected control context"},
		{name, "uid", config, "loopback"},
	} {
		if err := os.WriteFile(filepath.Join(".tools", name, "kubeconfig"), []byte(tc.config), 0600); err != nil {
			t.Fatal(err)
		}
		_, _, err := Connect(t.Context(), tc.name, tc.uid)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("wanted %q, got %v", tc.want, err)
		}
	}
}
