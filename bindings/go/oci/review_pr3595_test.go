package oci_test

import (
	"bytes"
	"io"
	"os"
	"testing"

	ociImageSpecV1 "github.com/opencontainers/image-spec/specs-go/v1"
	"github.com/oras-project/oras-go/v3"
	"github.com/oras-project/oras-go/v3/content"
	"github.com/stretchr/testify/require"

	"ocm.software/open-component-model/bindings/go/blob"
	"ocm.software/open-component-model/bindings/go/blob/filesystem"
	"ocm.software/open-component-model/bindings/go/ctf"
	descriptor "ocm.software/open-component-model/bindings/go/descriptor/runtime"
	"ocm.software/open-component-model/bindings/go/oci"
	ocictf "ocm.software/open-component-model/bindings/go/oci/ctf"
	v1 "ocm.software/open-component-model/bindings/go/oci/spec/access/v1"
	"ocm.software/open-component-model/bindings/go/runtime"
)

const reviewPR3595Qcow2MediaType = "application/vnd.ocm.software.vm.disk.qcow2.v1"

// reviewPR3595Setup publishes a qcow2 disk the way ADR 0034 Flow C describes ("published with ORAS"):
// one OCI manifest whose only layer is the disk, tagged ghcr.io/acme/vm-images/ubuntu:24.04.
func reviewPR3595Setup(t *testing.T) (*oci.Repository, []byte, ociImageSpecV1.Descriptor) {
	t.Helper()
	r := require.New(t)
	ctx := t.Context()

	fs, err := filesystem.NewFS(t.TempDir(), os.O_RDWR)
	r.NoError(err)
	store := ocictf.NewFromCTF(ctf.NewFileSystemCTF(fs))

	imgStore, err := store.StoreForReference(ctx, "ghcr.io/acme/vm-images/ubuntu:24.04")
	r.NoError(err)

	disk := []byte("QFI\xfb fake qcow2 disk bytes")
	layer := content.NewDescriptorFromBytes(reviewPR3595Qcow2MediaType, disk)
	r.NoError(imgStore.Push(ctx, layer, bytes.NewReader(disk)))
	manifest, err := oras.PackManifest(ctx, imgStore, oras.PackManifestVersion1_1, reviewPR3595Qcow2MediaType, oras.PackManifestOptions{
		Layers: []ociImageSpecV1.Descriptor{layer},
	})
	r.NoError(err)
	r.NoError(imgStore.Tag(ctx, manifest, "24.04"))

	return Repository(t, ocictf.WithCTF(store)), disk, layer
}

func reviewPR3595ReadAll(t *testing.T, b blob.ReadOnlyBlob) []byte {
	t.Helper()
	rc, err := b.ReadCloser()
	require.NoError(t, err)
	defer rc.Close()
	data, err := io.ReadAll(rc)
	require.NoError(t, err)
	return data
}

// ADR 0034 decision 8 says `ocm download resource` streams the disk blob. For Flow C (OCIImage
// access) the repository returns an OCI layout of the whole artifact, built by Materialize(),
// which decision 6 names as the anti-pattern for VM images.
func TestReviewPR3595_FlowC_OCIImageDownloadYieldsDiskBytes(t *testing.T) {
	r := require.New(t)
	repo, disk, _ := reviewPR3595Setup(t)

	res := &descriptor.Resource{
		ElementMeta: descriptor.ElementMeta{ObjectMeta: descriptor.ObjectMeta{Name: "disk", Version: "24.4.1"}},
		Type:        "VirtualMachineImage",
		Access: &v1.OCIImage{
			Type:           runtime.NewVersionedType(v1.OCIImageType, v1.Version),
			ImageReference: "ghcr.io/acme/vm-images/ubuntu:24.04",
		},
	}

	b, err := repo.DownloadResource(t.Context(), res)
	r.NoError(err)
	mediaTypeAware, ok := b.(blob.MediaTypeAware)
	r.True(ok)
	got, _ := mediaTypeAware.MediaType()
	r.Equal(reviewPR3595Qcow2MediaType, got, "consumer should receive the disk media type")
	r.Equal(disk, reviewPR3595ReadAll(t, b), "downloaded bytes should be the qcow2 disk")
}

// Control: an OCIImageLayer access to the same layer delivers the disk bytes.
func TestReviewPR3595_FlowC_OCIImageLayerDownloadYieldsDiskBytes(t *testing.T) {
	r := require.New(t)
	repo, disk, layer := reviewPR3595Setup(t)

	res := &descriptor.Resource{
		ElementMeta: descriptor.ElementMeta{ObjectMeta: descriptor.ObjectMeta{Name: "disk", Version: "24.4.1"}},
		Type:        "VirtualMachineImage",
		Access: &v1.OCIImageLayer{
			Type:      runtime.NewVersionedType(v1.OCIImageLayerType, v1.Version),
			Reference: "ghcr.io/acme/vm-images/ubuntu",
			MediaType: reviewPR3595Qcow2MediaType,
			Digest:    layer.Digest,
			Size:      layer.Size,
		},
	}

	b, err := repo.DownloadResource(t.Context(), res)
	r.NoError(err)
	r.Equal(disk, reviewPR3595ReadAll(t, b))
}
