// Command controller reconciles requests on the verified local control plane.
// It has no dependency on the experiment runner, shell or Docker.
package main

import (
	"flag"
	"fmt"
	"os"

	api "github.com/fahrimert/kube-verdict/api/v1alpha1"
	"github.com/fahrimert/kube-verdict/internal/control"
	"github.com/fahrimert/kube-verdict/internal/controller"
	"k8s.io/klog/v2"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/metrics/server"
)

func main() {
	name := flag.String("control-name", "", "verified local Kind control cluster")
	uid := flag.String("namespace-uid", "", "verified UID of kv-requests")
	flag.Parse()
	ctrl.SetLogger(klog.NewKlogr())
	ctx := ctrl.SetupSignalHandler()
	conf, scheme, err := control.Connect(ctx, *name, *uid)
	if err != nil {
		fatal(err)
	}
	mgr, err := ctrl.NewManager(conf, ctrl.Options{
		Scheme:  scheme,
		Cache:   cache.Options{DefaultNamespaces: map[string]cache.Config{control.Namespace: {}}},
		Metrics: server.Options{BindAddress: "0"}, HealthProbeBindAddress: "0",
	})
	if err != nil {
		fatal(err)
	}
	r := &controller.Reconciler{Client: mgr.GetClient(), Reader: mgr.GetAPIReader(), NamespaceUID: *uid}
	if err := ctrl.NewControllerManagedBy(mgr).For(&api.ValidationRun{}).Complete(r); err != nil {
		fatal(err)
	}
	if err := mgr.Start(ctx); err != nil {
		fatal(err)
	}
}

func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
