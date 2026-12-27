package app

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	corev1 "k8s.io/api/core/v1"
	storagev1 "k8s.io/api/storage/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes/fake"
	pvController "sigs.k8s.io/sig-storage-lib-external-provisioner/v13/controller"

	mconfig "github.com/openebs/dynamic-localpv-provisioner/pkg/apis/openebs.io/v1alpha1"
)

// TestProvisionUsesDefaultBasePath provisions through Provision() with a
// StorageClass that sets StorageType and nothing else, which is the shape of
// the custom StorageClass template in docs/quickstart.md and of the examples
// in deploy/kubectl/openebs-hostpath-sc.yaml.
//
// doc.go documents that such a volume lands under /var/openebs/local, and that
// the location can be moved with OPENEBS_IO_BASE_PATH. The provisioner reads
// that variable in NewProvisioner, so the test drives the real constructor and
// asserts on the directory that actually gets created.
func TestProvisionUsesDefaultBasePath(t *testing.T) {
	const (
		scName   = "custom-hostpath"
		pvName   = "pvc-default-basepath"
		nodeName = "node-one"
		basePath = "/var/openebs/default-basepath"
	)

	// Stand in for the host root that the node DaemonSet mounts at /host.
	hostRoot := t.TempDir()
	originalPrefix := HostPathPrefix
	HostPathPrefix = hostRoot
	t.Cleanup(func() { HostPathPrefix = originalPrefix })

	t.Setenv(OpenebsNamespace, "openebs")
	t.Setenv(ProvisionerBasePath, basePath)

	sc := &storagev1.StorageClass{
		ObjectMeta: metav1.ObjectMeta{
			Name: scName,
			Annotations: map[string]string{
				string(mconfig.CASConfigKey): "- name: StorageType\n  value: \"hostpath\"\n",
			},
		},
		Provisioner: "openebs.io/local",
	}
	node := &corev1.Node{
		ObjectMeta: metav1.ObjectMeta{
			Name:   nodeName,
			Labels: map[string]string{k8sNodeLabelKeyHostname: nodeName},
		},
	}

	p, err := NewProvisioner(fake.NewSimpleClientset(sc, node))
	if err != nil {
		t.Fatalf("NewProvisioner() error = %v", err)
	}
	// Mirror what Start() does for the node DaemonSet, so the volume
	// directory is created locally instead of by a helper pod.
	p.nodeDeployment = true
	p.nodeName = nodeName

	scNameForPVC := scName
	opts := pvController.ProvisionOptions{
		PVName: pvName,
		PVC: &corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{Name: "claim", Namespace: "default"},
			Spec: corev1.PersistentVolumeClaimSpec{
				AccessModes:      []corev1.PersistentVolumeAccessMode{corev1.ReadWriteOnce},
				StorageClassName: &scNameForPVC,
				Resources: corev1.VolumeResourceRequirements{
					Requests: corev1.ResourceList{
						corev1.ResourceStorage: resource.MustParse("64Mi"),
					},
				},
			},
		},
		SelectedNodeName: nodeName,
	}

	pv, state, err := p.Provision(context.Background(), opts)
	if err != nil {
		t.Fatalf("Provision() error = %v, state %v", err, state)
	}
	if pv == nil {
		t.Fatalf("Provision() returned a nil PV, state %v", state)
	}

	wantPath := filepath.Join(basePath, pvName)
	if got := pv.Spec.Local.Path; got != wantPath {
		t.Errorf("PV hostpath = %q, want %q", got, wantPath)
	}
	if _, err := os.Stat(filepath.Join(hostRoot, wantPath)); err != nil {
		t.Errorf("expected the volume directory under the default base path: %v", err)
	}
}

// TestGetVolumeConfigPVCBasePathStillWins keeps the default from shadowing the
// two layers above it. With --allow-insecure-pvc-basepath-override the PVC may
// set BasePath, and a StorageClass value must win over the provisioner default.
func TestGetVolumeConfigPVCBasePathStillWins(t *testing.T) {
	const (
		scName   = "custom-hostpath"
		pvName   = "pvc-override"
		defPath  = "/var/openebs/default-basepath"
		scPath   = "/var/openebs/from-sc"
		pvcPath  = "/var/openebs/from-pvc"
		scConfig = "- name: StorageType\n  value: \"hostpath\"\n"
	)

	t.Setenv(OpenebsNamespace, "openebs")
	t.Setenv(ProvisionerBasePath, defPath)

	newSC := func(annotation string) *storagev1.StorageClass {
		return &storagev1.StorageClass{
			ObjectMeta: metav1.ObjectMeta{
				Name:        scName,
				Annotations: map[string]string{string(mconfig.CASConfigKey): annotation},
			},
			Provisioner: "openebs.io/local",
		}
	}
	newPVC := func(annotation string) *corev1.PersistentVolumeClaim {
		scNameForPVC := scName
		pvc := &corev1.PersistentVolumeClaim{
			ObjectMeta: metav1.ObjectMeta{Name: "claim", Namespace: "default"},
			Spec:       corev1.PersistentVolumeClaimSpec{StorageClassName: &scNameForPVC},
		}
		if annotation != "" {
			pvc.Annotations = map[string]string{string(mconfig.CASConfigKey): annotation}
		}
		return pvc
	}

	tests := map[string]struct {
		scAnnotation  string
		pvcAnnotation string
		allowOverride bool
		wantPath      string
	}{
		"storageclass base path wins over the default": {
			scAnnotation: scConfig + "- name: BasePath\n  value: \"" + scPath + "\"\n",
			wantPath:     scPath,
		},
		"pvc base path wins over the default when the override is allowed": {
			scAnnotation:  scConfig,
			pvcAnnotation: "- name: BasePath\n  value: \"" + pvcPath + "\"\n",
			allowOverride: true,
			wantPath:      pvcPath,
		},
		"default is used when the pvc override is not allowed": {
			scAnnotation:  scConfig,
			pvcAnnotation: "- name: BasePath\n  value: \"" + pvcPath + "\"\n",
			wantPath:      defPath,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			p, err := NewProvisioner(fake.NewSimpleClientset(newSC(tc.scAnnotation)))
			if err != nil {
				t.Fatalf("NewProvisioner() error = %v", err)
			}
			p.allowInsecurePvcBasePathOverride = tc.allowOverride

			volumeConfig, err := p.GetVolumeConfig(context.Background(), pvName, newPVC(tc.pvcAnnotation))
			if err != nil {
				t.Fatalf("GetVolumeConfig() error = %v", err)
			}
			path, err := volumeConfig.GetPath()
			if err != nil {
				t.Fatalf("GetPath() error = %v", err)
			}
			if want := filepath.Join(tc.wantPath, pvName); path != want {
				t.Errorf("GetPath() = %q, want %q", path, want)
			}
		})
	}
}
