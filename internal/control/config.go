// Package control restricts the local prototype to a verified Kind control plane.
package control

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"regexp"
	"time"

	api "github.com/fahrimert/kube-verdict/api/v1alpha1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/rest"
	"k8s.io/client-go/tools/clientcmd"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const Namespace = "kv-requests"
const Finalizer = "kubeverdict.fahrimert.github.io/cleanup"

var controlName = regexp.MustCompile(`^kv-[0-9a-f]{8}-[0-9a-f]{3}$`)

// Connect uses only the local worker token and the verified Kind endpoint.
// The test launcher supplies the namespace UID after verifying the node and API.
func Connect(ctx context.Context, name, namespaceUID string) (*rest.Config, *runtime.Scheme, error) {
	if !controlName.MatchString(name) || namespaceUID == "" {
		return nil, nil, errors.New("explicit local control cluster and namespace UID required")
	}
	cfg, err := clientcmd.LoadFromFile(filepath.Join(".tools", name, "worker.conf"))
	if err != nil {
		return nil, nil, err
	}
	key := "kind-" + name
	selected := cfg.Contexts[key]
	if cfg.CurrentContext != key || selected == nil || selected.Cluster != key || selected.AuthInfo != "" || len(cfg.AuthInfos) != 0 {
		return nil, nil, errors.New("unexpected control context")
	}
	cluster := cfg.Clusters[key]
	if cluster == nil || len(cluster.CertificateAuthorityData) == 0 {
		return nil, nil, errors.New("missing local control certificates")
	}
	u, err := url.Parse(cluster.Server)
	if err != nil || u.Scheme != "https" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, nil, errors.New("expected a loopback control API")
	}
	conf := &rest.Config{Host: cluster.Server, Proxy: func(*http.Request) (*url.URL, error) { return nil, nil },
		BearerTokenFile: filepath.Join(".tools", name, "worker.token"),
		TLSClientConfig: rest.TLSClientConfig{CAData: cluster.CertificateAuthorityData}}
	return verified(ctx, conf, namespaceUID)
}

// ConnectInCluster uses the controller Pod's projected ServiceAccount token.
func ConnectInCluster(ctx context.Context, namespaceUID string) (*rest.Config, *runtime.Scheme, error) {
	if namespaceUID == "" {
		return nil, nil, errors.New("expected an explicit namespace UID")
	}
	conf, err := rest.InClusterConfig()
	if err != nil {
		return nil, nil, err
	}
	return verified(ctx, conf, namespaceUID)
}

func verified(ctx context.Context, conf *rest.Config, namespaceUID string) (*rest.Config, *runtime.Scheme, error) {
	scheme := runtime.NewScheme()
	if err := corev1.AddToScheme(scheme); err != nil {
		return nil, nil, err
	}
	if err := api.AddToScheme(scheme); err != nil {
		return nil, nil, err
	}
	c, err := client.New(conf, client.Options{Scheme: scheme})
	if err != nil {
		return nil, nil, err
	}
	if err := VerifyNamespace(ctx, c, namespaceUID); err != nil {
		return nil, nil, err
	}
	return conf, scheme, nil
}

func VerifyNamespace(ctx context.Context, c client.Reader, uid string) error {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var ns corev1.Namespace
	if err := c.Get(ctx, client.ObjectKey{Name: Namespace}, &ns); err != nil {
		return fmt.Errorf("check control namespace: %w", err)
	}
	if uid == "" || string(ns.UID) != uid || ns.DeletionTimestamp != nil {
		return errors.New("control namespace identity changed")
	}
	return nil
}

// Timeout also acts as a second allowlist check at the worker boundary.
func Timeout(r *api.ValidationRun) (time.Duration, bool) {
	s := r.Spec
	if r.Namespace != Namespace || r.UID == "" || r.Generation != 1 || s.Experiment != "readonly-demo" || s.SandboxRef != "local-kind" ||
		s.TimeoutSeconds == nil || *s.TimeoutSeconds < 60 || *s.TimeoutSeconds > 600 {
		return 0, false
	}
	return time.Duration(*s.TimeoutSeconds) * time.Second, true
}
