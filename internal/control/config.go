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

var controlName = regexp.MustCompile(`^kv-[0-9a-f]{8}-[0-9a-f]{3}$`)

// Connect never consults the user's default kubeconfig or an ambient context.
// The test launcher supplies the namespace UID after verifying the node and API.
func Connect(ctx context.Context, name, namespaceUID string) (*rest.Config, *runtime.Scheme, error) {
	if !controlName.MatchString(name) || namespaceUID == "" {
		return nil, nil, errors.New("explicit local control cluster and namespace UID required")
	}
	cfg, err := clientcmd.LoadFromFile(filepath.Join(".tools", name, "kubeconfig"))
	if err != nil {
		return nil, nil, err
	}
	key := "kind-" + name
	selected := cfg.Contexts[key]
	if cfg.CurrentContext != key || selected == nil || selected.Cluster != key || selected.AuthInfo != key {
		return nil, nil, errors.New("unexpected control context")
	}
	cluster, user := cfg.Clusters[key], cfg.AuthInfos[key]
	if cluster == nil || user == nil || len(cluster.CertificateAuthorityData) == 0 || len(user.ClientCertificateData) == 0 || len(user.ClientKeyData) == 0 {
		return nil, nil, errors.New("missing local control certificates")
	}
	u, err := url.Parse(cluster.Server)
	if err != nil || u.Scheme != "https" || u.Hostname() != "127.0.0.1" || u.Port() == "" || u.User != nil || u.Path != "" || u.RawQuery != "" || u.Fragment != "" {
		return nil, nil, errors.New("expected a loopback control API")
	}
	conf := &rest.Config{Host: cluster.Server, Proxy: func(*http.Request) (*url.URL, error) { return nil, nil },
		TLSClientConfig: rest.TLSClientConfig{CAData: cluster.CertificateAuthorityData, CertData: user.ClientCertificateData, KeyData: user.ClientKeyData}}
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
