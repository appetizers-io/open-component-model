package deployer

import (
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"

	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"ocm.software/open-component-model/bindings/go/kubernetes/controller/api/v1alpha1"
	"ocm.software/open-component-model/bindings/go/kubernetes/controller/internal/serviceaccount"
	"ocm.software/open-component-model/bindings/go/kubernetes/controller/internal/test"
)

// Since the watch authorization runs before the apply, every spec whose service account lacks a permission stops at
// the watch check. This spec grants list and watch but no write access, so only the impersonated apply can stop it.
var _ = Describe("NamespacedDeployer Controller (review PR 4212)", func() {
	It("applies as the service account even when the service account may watch", func(ctx SpecContext) {
		namespace := test.NamespaceForTest(ctx)
		Expect(k8sClient.Create(ctx, namespace)).To(Succeed())

		createServiceAccount(ctx, namespace.GetName(), false)
		role := &rbacv1.Role{
			ObjectMeta: metav1.ObjectMeta{Name: namespacedDeployerSA, Namespace: namespace.GetName()},
			Rules: []rbacv1.PolicyRule{{
				APIGroups: []string{""},
				Resources: []string{"configmaps"},
				Verbs:     []string{"get", "list", "watch"},
			}},
		}
		Expect(k8sClient.Create(ctx, role)).To(Succeed())
		Expect(k8sClient.Create(ctx, &rbacv1.RoleBinding{
			ObjectMeta: metav1.ObjectMeta{Name: namespacedDeployerSA, Namespace: namespace.GetName()},
			RoleRef:    rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Kind: "Role", Name: role.GetName()},
			Subjects:   []rbacv1.Subject{{Kind: rbacv1.ServiceAccountKind, Name: namespacedDeployerSA, Namespace: namespace.GetName()}},
		})).To(Succeed())
		resourceObj := mockYAMLResource(ctx, namespace.GetName(), `apiVersion: v1
kind: ConfigMap
metadata:
  name: nd-read-only-cm
`)

		deployer := createNamespacedDeployer(ctx, namespace.GetName(), resourceObj.GetName(), nil)
		test.WaitForNotReadyObjectWithMessage(ctx, k8sClient, deployer, v1alpha1.ApplyFailed,
			serviceaccount.Username(namespace.GetName(), namespacedDeployerSA))
		cm := &corev1.ConfigMap{ObjectMeta: metav1.ObjectMeta{Name: "nd-read-only-cm", Namespace: namespace.GetName()}}
		Expect(errors.IsNotFound(k8sClient.Get(ctx, client.ObjectKeyFromObject(cm), cm))).To(BeTrue())
	})
})
