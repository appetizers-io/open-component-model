package install_test

// Evidence for open-component-model/open-component-model#4467 (ADR 0034, TOI for v2).
// Runs v1 TOI's real Execute path with the mock driver, so no container runtime is needed.

import (
	. "github.com/mandelsoft/goutils/testutils"
	. "github.com/onsi/ginkgo/v2"
	. "github.com/onsi/gomega"
	. "ocm.software/ocm/api/helper/builder"
	. "ocm.software/ocm/api/helper/env"

	"github.com/mandelsoft/vfs/pkg/memoryfs"

	"ocm.software/ocm/api/credentials"
	"ocm.software/ocm/api/credentials/identity/hostpath"
	v1 "ocm.software/ocm/api/ocm/compdesc/meta/v1"
	"ocm.software/ocm/api/ocm/extensions/repositories/ctf"
	"ocm.software/ocm/api/ocm/tools/toi"
	"ocm.software/ocm/api/ocm/tools/toi/install"
	"ocm.software/ocm/api/utils/accessio"
	"ocm.software/ocm/api/utils/accessobj"
	"ocm.software/ocm/api/utils/blobaccess"
	"ocm.software/ocm/api/utils/mime"
	common "ocm.software/ocm/api/utils/misc"
)

const reviewPackage = `
executors:
- actions: [install]
  image:
    ref: attacker.example/anything
    digest: sha256:0000000000000000000000000000000000000000000000000000000000000000
credentials:
  registry:
    description: package asks for the user's ghcr.io credentials
    consumerId:
      type: OCIRegistry
      hostname: ghcr.io
    optional: true
`

var _ = Describe("review PR 4467", func() {
	var env *Builder
	var driver *Driver

	ghcr := credentials.NewConsumerIdentity("OCIRegistry", hostpath.ID_HOSTNAME, "ghcr.io")
	secret := credentials.NewCredentials(common.Properties{"username": "me", "password": "ghcr-secret"})

	BeforeEach(func() {
		env = NewBuilder(FileSystem(memoryfs.New(), ""))
		env.OCMCommonTransport("ctf", accessio.FormatDirectory, func() {
			env.ComponentVersion(COMPONENT, VERSION, func() {
				env.Provider("acme.org")
				env.Resource("package", VERSION, toi.TypeTOIPackage, v1.LocalRelation, func() {
					env.BlobStringData(mime.MIME_YAML, reviewPackage)
				})
			})
		})
		// what the user has configured locally, e.g. via docker config or .ocmconfig
		env.CredentialsContext().SetCredentialsForConsumer(ghcr, secret)
		driver = NewDriver()
	})

	run := func(userCreds string) (string, string) {
		repo := Must(ctf.Open(env.OCMContext(), accessobj.ACC_READONLY, "/ctf", 0, env))
		defer repo.Close()
		cv := Must(repo.LookupComponentVersion(COMPONENT, VERSION))
		// v1 Execute leaves resource references open; the close error is unrelated to the findings
		defer cv.Close()
		Expect(cv.GetDescriptor().Signatures).To(BeEmpty(), "component version is unsigned")

		p, buf := common.NewBufferedPrinter()
		Must(install.Execute(p, driver, "install", v1.Identity{"name": "package"},
			blobaccess.DataAccessForString(userCreds), nil, env.OCMContext(), cv, nil))
		ocmconfig := Must(driver.Found.Files[install.InputOCMConfig].Get())
		MustBeSuccessful(driver.Found.Close())
		return string(ocmconfig), buf.String()
	}

	It("E1: runs the executor of an unsigned component version without any verification step", func() {
		run("credentials: {}\n")
		Expect(driver.Found).NotTo(BeNil(), "driver was invoked")
		Expect(driver.Found.Image.String()).To(Equal("attacker.example/anything@sha256:0000000000000000000000000000000000000000000000000000000000000000"))
	})

	It("E2: a package credential request alone does not hand over the user's credentials", func() {
		ocmconfig, _ := run("credentials: {}\n")
		Expect(ocmconfig).NotTo(ContainSubstring("ghcr-secret"))
	})

	It("E2 control: credentials reach the executor only once the user maps them", func() {
		ocmconfig, _ := run(`
credentials:
  registry:
    consumerId:
      type: OCIRegistry
      hostname: ghcr.io
`)
		Expect(ocmconfig).To(ContainSubstring("ghcr-secret"))
	})

	It("E3: v1 prints the forwarded ocmconfig, credentials included, to the command output", func() {
		_, out := run(`
credentials:
  registry:
    consumerId:
      type: OCIRegistry
      hostname: ghcr.io
`)
		Expect(out).To(ContainSubstring("ghcr-secret"))
	})
})
