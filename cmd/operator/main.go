package main

import (
	"flag"
	"fmt"
	"math"
	"os"

	api "github.com/nolabs-ai/nono-operator/api/v1alpha1"
	"github.com/nolabs-ai/nono-operator/internal/controller"
	batch "k8s.io/api/batch/v1"
	core "k8s.io/api/core/v1"
	eventsv1 "k8s.io/api/events/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/validation"
	"k8s.io/utils/ptr"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	"sigs.k8s.io/controller-runtime/pkg/metrics/server"
)

func main() {
	namespace := flag.String("namespace", "", "Namespace to reconcile")
	image := flag.String("runtime-image", "", "Digest-pinned nono release image")
	ttl := flag.Int64("job-ttl-seconds", -1, "Seconds to keep finished Jobs (-1 disables automatic deletion)")
	https := flag.Bool("enable-https-egress", false, "Allow policies with HTTPS endpoint rules")
	audit := flag.String("audit-claim", "", "Existing PVC for persistent run audit records")
	flag.Parse()
	ctrl.SetLogger(zap.New())
	if err := run(*namespace, *image, *ttl, *https, *audit); err != nil {
		ctrl.Log.Error(err, "operator stopped")
		os.Exit(1)
	}
}

func run(namespace, image string, ttl int64, https bool, audit string) error {
	if namespace == "" || !controller.IsPinnedImage(image) {
		return fmt.Errorf("a namespace and digest-pinned runtime image are required")
	}
	if ttl < -1 || ttl > math.MaxInt32 {
		return fmt.Errorf("job-ttl-seconds must be -1 or a nonnegative int32")
	}
	if audit != "" && len(validation.IsDNS1123Subdomain(audit)) != 0 {
		return fmt.Errorf("audit-claim must be a Kubernetes PVC name")
	}
	scheme := runtime.NewScheme()
	for _, add := range []func(*runtime.Scheme) error{core.AddToScheme, batch.AddToScheme, eventsv1.AddToScheme, api.AddToScheme} {
		if err := add(scheme); err != nil {
			return err
		}
	}
	config, err := ctrl.GetConfig()
	if err != nil {
		return err
	}
	mgr, err := ctrl.NewManager(config, ctrl.Options{
		Scheme: scheme,
		Cache: cache.Options{
			DefaultNamespaces:           map[string]cache.Config{namespace: {}},
			ReaderFailOnMissingInformer: true,
			ByObject: map[client.Object]cache.ByObject{
				&core.Pod{}: {Label: labels.SelectorFromSet(labels.Set{controller.ManagedByLabel: controller.ManagerName})},
			},
		},
		Metrics: server.Options{BindAddress: "0"},
	})
	if err != nil {
		return err
	}
	ctx := ctrl.SetupSignalHandler()
	reconciler := &controller.RunReconciler{
		Client: mgr.GetClient(), Scheme: scheme, RuntimeImage: image,
		EnableHTTPS: https,
		AuditClaim:  audit,
		Recorder:    mgr.GetEventRecorder(controller.ManagerName),
	}
	if ttl >= 0 {
		reconciler.JobTTL = ptr.To(int32(ttl))
	}
	if err := reconciler.Setup(ctx, mgr); err != nil {
		return err
	}
	return mgr.Start(ctx)
}
