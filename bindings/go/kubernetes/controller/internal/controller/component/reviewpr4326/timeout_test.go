package reviewpr4326

import (
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/go-logr/logr"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	corev1 "k8s.io/api/core/v1"
	apimeta "k8s.io/apimachinery/pkg/api/meta"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/scheme"
	"k8s.io/client-go/tools/record"
	ctrl "sigs.k8s.io/controller-runtime"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/log/zap"
	metricserver "sigs.k8s.io/controller-runtime/pkg/metrics/server"

	genericv1 "ocm.software/open-component-model/bindings/go/configuration/generic/v1/spec"
	"ocm.software/open-component-model/bindings/go/kubernetes/controller/api/v1alpha1"
	"ocm.software/open-component-model/bindings/go/kubernetes/controller/internal/controller/component"
	"ocm.software/open-component-model/bindings/go/kubernetes/controller/internal/ocm"
	"ocm.software/open-component-model/bindings/go/kubernetes/controller/internal/resolution"
	"ocm.software/open-component-model/bindings/go/kubernetes/controller/internal/setup"
	"ocm.software/open-component-model/bindings/go/kubernetes/controller/internal/test"
	"ocm.software/open-component-model/bindings/go/plugin/manager"
)

const reconcileTimeout = 3 * time.Second

// registry serves a component version tag, then stalls every manifest
// fetch by digest (the request that goes through the shared OCI blob cache)
// until stall is cleared; afterwards it answers 404 at once.
type registry struct {
	stall         atomic.Bool
	digestFetches atomic.Int64
	canceledFetch atomic.Int64
	mu            sync.Mutex
	paths         []string
}

const fakeDigest = "sha256:5891b5b522d5df086d0ff0b110fbd9d21bb4fc7163af34d08286a2e846f6be03"

func (g *registry) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	g.mu.Lock()
	g.paths = append(g.paths, r.Method+" "+r.URL.Path)
	g.mu.Unlock()
	switch {
	case r.URL.Path == "/v2/" || r.URL.Path == "/v2":
		w.WriteHeader(http.StatusOK)
	case strings.HasSuffix(r.URL.Path, "/tags/list"):
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"name":"x","tags":["1.0.0"]}`))
	case strings.HasSuffix(r.URL.Path, "/manifests/1.0.0"):
		w.Header().Set("Content-Type", "application/vnd.oci.image.manifest.v1+json")
		w.Header().Set("Docker-Content-Digest", fakeDigest)
		w.Header().Set("Content-Length", "100")
		w.WriteHeader(http.StatusOK)
	case strings.Contains(r.URL.Path, "/manifests/sha256:"):
		g.digestFetches.Add(1)
		if g.stall.Load() {
			<-r.Context().Done() // a registry that accepted the request and went silent
			g.canceledFetch.Add(1)
			return
		}
		w.WriteHeader(http.StatusNotFound)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func TestReviewPR4326(t *testing.T) {
	RegisterFailHandler(Fail)
	RunSpecs(t, "review PR 4326 reconcile timeout suite")
}

var (
	k8sClient client.Client
	reg       = &registry{}
	server    *httptest.Server
)

var _ = BeforeSuite(func() {
	ctrl.SetLogger(zap.New(zap.WriteTo(GinkgoWriter), zap.UseDevMode(true)))
	testEnv := test.NewEnvTest()
	cfg, err := testEnv.Start()
	Expect(err).NotTo(HaveOccurred())
	Expect(v1alpha1.AddToScheme(scheme.Scheme)).To(Succeed())
	k8sClient, err = client.New(cfg, client.Options{Scheme: scheme.Scheme})
	Expect(err).NotTo(HaveOccurred())

	mgr, err := ctrl.NewManager(cfg, ctrl.Options{Scheme: scheme.Scheme, Metrics: metricserver.Options{BindAddress: "0"}})
	Expect(err).NotTo(HaveOccurred())
	ctx, cancel := context.WithCancel(context.Background())

	// Same wiring as cmd/main.go: one blob cache shared by all per-request plugin managers.
	blobCache, err := setup.NewBlobCache(GinkgoT().TempDir(), nil)
	Expect(err).NotTo(HaveOccurred())
	pluginLogger := slog.New(logr.ToSlogHandler(GinkgoLogr))
	newPM := func(ctx context.Context, cfg *genericv1.Config) (*manager.PluginManager, error) {
		return setup.NewPluginManager(ctx, cfg, pluginLogger, setup.WithBlobCache(blobCache), setup.WithTempDir(GinkgoT().TempDir()))
	}

	resolutionLogger := ctrl.Log.WithName("resolution")
	Expect((&component.Reconciler{
		BaseReconciler: &ocm.BaseReconciler{
			Client:           mgr.GetClient(),
			Scheme:           scheme.Scheme,
			EventRecorder:    record.NewFakeRecorder(1000),
			NewPluginManager: newPM,
			ReconcileTimeout: reconcileTimeout,
		},
		Resolver: resolution.NewResolver(&resolutionLogger),
	}).SetupWithManager(ctx, mgr, 1)).To(Succeed())

	server = httptest.NewServer(reg)
	go func() {
		defer GinkgoRecover()
		Expect(mgr.Start(ctx)).To(Succeed())
	}()
	DeferCleanup(func() {
		cancel()
		server.CloseClientConnections()
		server.Close()
		Expect(testEnv.Stop()).To(Succeed())
	})
})

func readyCondition(ctx context.Context, obj *v1alpha1.Component) *metav1.Condition {
	if err := k8sClient.Get(ctx, client.ObjectKeyFromObject(obj), obj); err != nil {
		return nil
	}
	return apimeta.FindStatusCondition(obj.Status.Conditions, v1alpha1.ReadyCondition)
}

var _ = It("a stalled shared manifest fetch is canceled by the reconcile timeout and the object recovers without a restart", func(ctx SpecContext) {
	reg.stall.Store(true)
	ns := &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: "pr4326"}}
	Expect(k8sClient.Create(ctx, ns)).To(Succeed())

	host := strings.TrimPrefix(server.URL, "http://")
	// plainHTTP for the fake registry; deliberately no HTTP timeout, so only the reconcile timeout can end a stall.
	cfg := &corev1.Secret{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns.Name, Name: "plain-http"},
		Data: map[string][]byte{v1alpha1.OCMConfigKey: []byte(fmt.Sprintf(`type: generic.config.ocm.software/v1
configurations:
- type: http.config.ocm.software/v1alpha1
  retry:
    maxRetries: 0
  hosts:
    %q:
      plainHTTP: true
`, host))},
	}
	Expect(k8sClient.Create(ctx, cfg)).To(Succeed())

	spec := fmt.Sprintf(`{"type":"OCIRepository/v1","baseUrl":%q}`, host)
	repo := test.SetupRepositoryWithSpecData(ctx, k8sClient, ns.Name, "stalled-registry", []byte(spec))

	comp := &v1alpha1.Component{
		ObjectMeta: metav1.ObjectMeta{Namespace: ns.Name, Name: "stalled"},
		Spec: v1alpha1.ComponentSpec{
			RepositoryRef: corev1.LocalObjectReference{Name: repo.Name},
			Component:     "ocm.software/stalled",
			Semver:        "1.0.0",
			Interval:      metav1.Duration{Duration: 10 * time.Minute},
			OCMConfig:     []v1alpha1.OCMConfiguration{test.SecretOCMConfiguration(cfg)},
		},
	}
	Expect(k8sClient.Create(ctx, comp)).To(Succeed())

	By("the timed-out reconcile persists Ready=False/ReconcileTimeout although its context expired")
	Eventually(func(g Gomega) {
		c := readyCondition(ctx, comp)
		g.Expect(c).NotTo(BeNil())
		g.Expect(c.Status).To(Equal(metav1.ConditionFalse))
		g.Expect(c.Reason).To(Equal(v1alpha1.ReconcileTimeoutReason))
	}, 4*reconcileTimeout, 100*time.Millisecond).Should(Succeed())
	GinkgoWriter.Printf("ready condition after timeout: %+v\n", *readyCondition(ctx, comp))

	By("the stalled fetch through the shared blob cache was canceled, with no HTTP timeout configured")
	Eventually(reg.canceledFetch.Load, 2*reconcileTimeout).Should(BeNumerically(">=", 1))

	By("the retry reaches the registry again instead of rejoining the stalled flight")
	Eventually(reg.digestFetches.Load, 4*reconcileTimeout).Should(BeNumerically(">=", 2))

	By("once the registry answers, the object leaves ReconcileTimeout without a controller restart")
	reg.stall.Store(false)
	Eventually(func(g Gomega) {
		c := readyCondition(ctx, comp)
		g.Expect(c).NotTo(BeNil())
		g.Expect(c.Reason).NotTo(Equal(v1alpha1.ReconcileTimeoutReason))
	}, 30*time.Second, 200*time.Millisecond).Should(Succeed())
	c := readyCondition(ctx, comp)
	reg.mu.Lock()
	GinkgoWriter.Printf("final ready condition: reason=%s message=%s\ndigest fetches=%d canceled=%d\npaths=%v\n",
		c.Reason, c.Message, reg.digestFetches.Load(), reg.canceledFetch.Load(), reg.paths)
	reg.mu.Unlock()
})
