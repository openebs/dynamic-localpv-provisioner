package app

import (
	"context"

	"github.com/pkg/errors"
	v1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/klog/v2"
	pvController "sigs.k8s.io/sig-storage-lib-external-provisioner/v13/controller"

	mconfig "github.com/openebs/dynamic-localpv-provisioner/pkg/apis/openebs.io/v1alpha1"
	"github.com/openebs/dynamic-localpv-provisioner/pkg/kubernetes/api/core/v1/persistentvolume"
	"github.com/openebs/dynamic-localpv-provisioner/pkg/utils"
)

// ProvisionHostPath is invoked by the Provisioner which expect HostPath PV
// to be provisioned and a valid PV spec returned.
func (p *Provisioner) ProvisionHostPath(ctx context.Context, opts pvController.ProvisionOptions, volumeConfig *VolumeConfig, selectedNode *v1.Node) (*v1.PersistentVolume, pvController.ProvisioningState, error) {
	// Get logger from context for contextual logging
	log := klog.FromContext(ctx)

	pvc := opts.PVC
	taints := GetTaints(selectedNode)
	name := opts.PVName
	stgType := volumeConfig.GetStorageType()
	saName := getOpenEBSServiceAccountName()

	// nodeAffinityLabels
	nodeAffinityLabels := make(map[string]string)

	nodeAffinityKeys := volumeConfig.GetNodeAffinityLabelKeys()
	if nodeAffinityKeys == nil {
		nodeAffinityLabels[k8sNodeLabelKeyHostname] = GetNodeLabelValue(selectedNode, k8sNodeLabelKeyHostname)
	} else {
		for _, nodeAffinityKey := range nodeAffinityKeys {
			nodeAffinityLabels[nodeAffinityKey] = GetNodeLabelValue(selectedNode, nodeAffinityKey)
		}
	}

	path, err := volumeConfig.GetPath()
	if err != nil {
		utils.Logger.Errorw("",
			"eventcode", "local.pv.provision.failure",
			"msg", "Failed to provision Local PV",
			"rname", opts.PVName,
			"reason", "Unable to get volume config",
			"storagetype", stgType,
		)
		return nil, pvController.ProvisioningFinished, err
	}

	imagePullSecrets := GetImagePullSecrets(getOpenEBSImagePullSecrets())
	imagePullPolicy := GetImagePullPolicy(getOpenEBSImagePullPolicy())

	hostNetwork := getHelperPodHostNetwork()

	log.Info("Creating volume",
		"volume", name,
		"nodeAffinityLabels", nodeAffinityLabels,
		"path", path,
		"imagePullSecrets", imagePullSecrets,
		"imagePullPolicy", imagePullPolicy,
	)

	//Before using the path for local PV, make sure it is created.
	fsMode := volumeConfig.GetFsMode()
	// Set default value if FilePermissions mode is not specified.
	if len(fsMode) == 0 {
		fsMode = "0777"
	}
	initCmdsForPath := []string{"mkdir", "-m", fsMode, "-p"}
	podOpts := &HelperPodOptions{
		cmdsForPath:        initCmdsForPath,
		name:               name,
		path:               path,
		fsMode:             fsMode,
		nodeAffinityLabels: nodeAffinityLabels,
		serviceAccountName: saName,
		selectedNodeTaints: taints,
		imagePullSecrets:   imagePullSecrets,
		hostNetwork:        hostNetwork,
		imagePullPolicy:    imagePullPolicy,
	}

	var (
		softLimitGrace string
		hardLimitGrace string
		inodeSoftLimit string
		inodeHardLimit string
		pvcStorage     int64
		enableQuota    = false
	)

	if volumeConfig.IsXfsQuotaEnabled() || volumeConfig.IsExt4QuotaEnabled() {
		enableQuota = true
	}

	if enableQuota {
		// Read quota parameters from the correct key based on which quota type is enabled
		quotaKey := KeyXFSQuota
		if volumeConfig.IsExt4QuotaEnabled() {
			quotaKey = KeyEXT4Quota
		}
		softLimitGrace = volumeConfig.getDataField(quotaKey, KeyQuotaSoftLimit)
		hardLimitGrace = volumeConfig.getDataField(quotaKey, KeyQuotaHardLimit)
		inodeSoftLimit = volumeConfig.getDataField(quotaKey, KeyQuotaInodeSoftLimit)
		inodeHardLimit = volumeConfig.getDataField(quotaKey, KeyQuotaInodeHardLimit)
		pvcStorage = opts.PVC.Spec.Resources.Requests.Storage().Value()
		podOpts = &HelperPodOptions{
			cmdsForPath:        initCmdsForPath,
			name:               name,
			path:               path,
			fsMode:             fsMode,
			nodeAffinityLabels: nodeAffinityLabels,
			serviceAccountName: saName,
			selectedNodeTaints: taints,
			imagePullSecrets:   imagePullSecrets,
			softLimitGrace:     softLimitGrace,
			hardLimitGrace:     hardLimitGrace,
			inodeSoftLimit:     inodeSoftLimit,
			inodeHardLimit:     inodeHardLimit,
			pvcStorage:         pvcStorage,
			hostNetwork:        hostNetwork,
			imagePullPolicy:    imagePullPolicy,
		}
	}

	// In node deployment mode, use local operations directly
	// Otherwise, fallback to helper pods

	// By calling the method of creating and initializing a Pod,
	// multiple different operations will occur and there will be asynchronous operation problems.
	// It is recommended to abandon this method
	var iErr error
	if !p.nodeDeployment {
		iErr = p.createInitPod(ctx, podOpts)
	}

	if iErr != nil {
		log.Info("Initialize volume failed", "volume", name, "error", iErr)
		utils.Logger.Errorw("",
			"eventcode", "local.pv.provision.failure",
			"msg", "Failed to provision Local PV",
			"rname", opts.PVName,
			"reason", "Volume initialization failed",
			"storagetype", stgType,
		)
		return nil, pvController.ProvisioningFinished, iErr
	}

	if enableQuota && !p.nodeDeployment {
		iErr := p.createQuotaPod(ctx, podOpts)
		if iErr != nil {
			log.Info("Applying quota failed", "error", iErr)
			utils.Logger.Errorw("",
				"eventcode", "local.pv.provision.failure",
				"msg", "Failed to provision Local PV",
				"rname", opts.PVName,
				"reason", "Quota enforcement failed",
				"storagetype", stgType,
			)
			return nil, pvController.ProvisioningFinished, iErr
		}
		utils.Logger.Infow("",
			"eventcode", "local.pv.quota.success",
			"msg", "Successfully applied quota",
			"rname", opts.PVName,
			"storagetype", stgType,
		)
	}

	// Create volume locally if node deployment is enabled
	if p.nodeDeployment {
		iErr = p.createVolumeLocally(ctx, podOpts, enableQuota)
		if iErr != nil {
			log.Error(iErr, "Create volume locally failed", "volume", name)
			utils.Logger.Errorw("",
				"eventcode", "local.pv.provision.failure",
				"msg", "Failed to provision Local PV",
				"rname", opts.PVName,
				"reason", "Local volume creation failed",
				"storagetype", stgType,
			)
			return nil, pvController.ProvisioningFinished, iErr
		}
	}

	// VolumeMode will always be specified as Filesystem for host path volume,
	// and the value passed in from the PVC spec will be ignored.
	fs := v1.PersistentVolumeFilesystem

	// It is possible that the HostPath doesn't already exist on the node.
	// Set the Local PV to create it.
	//hostPathType := v1.HostPathDirectoryOrCreate

	// TODO initialize the Labels and annotations
	// Use annotations to specify the context using which the PV was created.
	//volAnnotations := make(map[string]string)
	//volAnnotations[string(v1alpha1.CASTypeKey)] = casVolume.Spec.CasType
	//fstype := casVolume.Spec.FSType

	labels := make(map[string]string)
	labels[string(mconfig.CASTypeKey)] = "local-" + stgType
	//labels[string(v1alpha1.StorageClassKey)] = *className

	// Get the reclaim policy, defaulting to Delete if not specified
	reclaimPolicy := v1.PersistentVolumeReclaimDelete
	if opts.StorageClass != nil && opts.StorageClass.ReclaimPolicy != nil {
		reclaimPolicy = *opts.StorageClass.ReclaimPolicy
	}

	//TODO Change the following to a builder pattern
	pvObj, err := persistentvolume.NewBuilder().
		WithName(name).
		WithLabels(labels).
		WithReclaimPolicy(reclaimPolicy).
		WithAccessModes(pvc.Spec.AccessModes).
		WithVolumeMode(fs).
		WithCapacityQty(pvc.Spec.Resources.Requests[v1.ResourceName(v1.ResourceStorage)]).
		WithLocalHostDirectory(path).
		WithNodeAffinity(nodeAffinityLabels).
		Build()

	if err != nil {
		utils.Logger.Errorw("",
			"eventcode", "local.pv.provision.failure",
			"msg", "Failed to provision Local PV",
			"rname", opts.PVName,
			"reason", "failed to build persistent volume",
			"storagetype", stgType,
		)
		return nil, pvController.ProvisioningFinished, err
	}
	utils.Logger.Infow("",
		"eventcode", "local.pv.provision.success",
		"msg", "Successfully provisioned Local PV",
		"rname", opts.PVName,
		"storagetype", stgType,
	)
	return pvObj, pvController.ProvisioningFinished, nil
}

// GetNodeObjectFromLabels returns the Node Object with matching label key and value
func (p *Provisioner) GetNodeObjectFromLabels(nodeLabels map[string]string) (*v1.Node, error) {
	labelSelector := metav1.LabelSelector{MatchLabels: nodeLabels}
	listOptions := metav1.ListOptions{
		LabelSelector: labels.Set(labelSelector.MatchLabels).String(),
	}
	nodeList, err := p.kubeClient.CoreV1().Nodes().List(context.TODO(), listOptions)
	if err != nil || len(nodeList.Items) == 0 {
		// After the PV is created and node affinity is set
		// based on kubernetes.io/hostname label, either:
		// - hostname label changed on the node or
		// - the node is deleted from the cluster.
		return nil, errors.Errorf("Unable to get the Node with the Node Labels {%v}", nodeLabels)
	}
	if len(nodeList.Items) != 1 {
		// After the PV is created and node affinity is set
		// on a custom affinity label, there may be a transitory state
		// with two nodes matching (old and new) label.
		return nil, errors.Errorf("Unable to determine the Node. Found multiple nodes matching the labels {%v}", nodeLabels)
	}
	return &nodeList.Items[0], nil

}

// DeleteHostPath is invoked by the PVC controller to perform clean-up
//
//	activities before deleting the PV object. If reclaim policy is
//	set to not-retain, then this function will create a helper pod
//	to delete the host path from the node.
func (p *Provisioner) DeleteHostPath(ctx context.Context, pv *v1.PersistentVolume) (err error) {
	// Get logger from context for contextual logging
	log := klog.FromContext(ctx)

	defer func() {
		err = errors.Wrapf(err, "failed to delete volume %v", pv.Name)
	}()

	saName := getOpenEBSServiceAccountName()
	//Determine the path and node of the Local PV.
	pvObj := persistentvolume.NewForAPIObject(pv)
	path := pvObj.GetPath()
	if path == "" {
		return errors.Errorf("no HostPath set")
	}

	nodeAffinityLabels := pvObj.GetAffinitedNodeLabels()
	if len(nodeAffinityLabels) == 0 {
		return errors.Errorf("cannot find affinited node details")
	}
	utils.Logger.Infof("Get the Node Object with label {%v}", nodeAffinityLabels)

	//Get the node Object once again to get updated Taints.
	nodeObject, err := p.GetNodeObjectFromLabels(nodeAffinityLabels)
	if err != nil {
		return err
	}
	taints := GetTaints(nodeObject)

	imagePullSecrets := GetImagePullSecrets(getOpenEBSImagePullSecrets())
	imagePullPolicy := GetImagePullPolicy(getOpenEBSImagePullPolicy())

	hostNetwork := getHelperPodHostNetwork()

	//Initiate clean up only when reclaim policy is not retain.
	log.Info("Deleting volume",
		"pv", pv.Name,
		"node", GetNodeHostname(nodeObject),
		"path", path)

	podOpts := &HelperPodOptions{
		cmdsForPath:        nil,
		name:               pv.Name,
		path:               path,
		nodeAffinityLabels: nodeAffinityLabels,
		serviceAccountName: saName,
		selectedNodeTaints: taints,
		imagePullSecrets:   imagePullSecrets,
		hostNetwork:        hostNetwork,
		imagePullPolicy:    imagePullPolicy,
	}

	// In node deployment mode, use local operations directly
	// Otherwise, fallback to helper pods
	var cleanupErr error
	if p.nodeDeployment {
		cleanupErr = p.deleteVolumeLocally(ctx, podOpts)
	} else {
		cleanupErr = p.createCleanupPod(ctx, podOpts)
	}

	if cleanupErr != nil {
		return errors.Wrapf(cleanupErr, "clean up volume %v failed", pv.Name)
	}
	return nil
}
