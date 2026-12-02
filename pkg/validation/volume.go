package validation

import (
	"context"
	"fmt"

	corev1 "k8s.io/api/core/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/utils/ptr"
	cdiv1beta1 "kubevirt.io/containerized-data-importer-api/pkg/apis/core/v1beta1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func (v *ValidationRun) createVolume(ctx context.Context) error {

	storageProfile, err := v.GetStorageProfile(ctx)
	if err != nil {
		return err
	}

	pvc := &corev1.PersistentVolumeClaim{
		ObjectMeta: metav1.ObjectMeta{
			GenerateName: "pvc-storage-validation-",
			Namespace:    v.Configuration.Namespace,
			Labels: map[string]string{
				baselinePVCLabelKey: "true",
			},
		},
		Spec: corev1.PersistentVolumeClaimSpec{
			AccessModes:      v.accessModes(),
			StorageClassName: ptr.To(v.Configuration.StorageClass),
			Resources: corev1.VolumeResourceRequirements{
				Requests: map[corev1.ResourceName]resource.Quantity{
					corev1.ResourceStorage: resource.MustParse(DefaultPVCSize),
				},
			},
		},
	}

	if storageProfile != nil && len(storageProfile.Status.ClaimPropertySets) > 0 {
		// override pvc access modes and volume mode based on first element of storage profile ClaimPropertySets
		pvc.Spec.AccessModes = storageProfile.Status.ClaimPropertySets[0].AccessModes
		pvc.Spec.VolumeMode = storageProfile.Status.ClaimPropertySets[0].VolumeMode
	}

	// need to create pvc
	err = v.clients.runtimeClient.Create(ctx, pvc)
	if err != nil {
		return fmt.Errorf("error creating pvc: %w", err)
	}

	// store for cleanup later on
	v.createdObjects = append(v.createdObjects, pvc)
	v.pvcName = pvc.Name
	// attach pvc to pod to ensure creation
	pod := &corev1.Pod{
		ObjectMeta: metav1.ObjectMeta{
			GenerateName: "pvc-storage-validation-",
			Namespace:    v.Configuration.Namespace,
		},
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{
				{
					Name:  "nginx",
					Image: "registry.suse.com/suse/nginx:1.21",
					VolumeMounts: []corev1.VolumeMount{
						{
							Name:      "pvc-storage-validation",
							MountPath: "/data",
						},
					},
				},
			},
			Volumes: []corev1.Volume{
				{
					Name: "pvc-storage-validation",
					VolumeSource: corev1.VolumeSource{
						PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{
							ClaimName: pvc.Name,
						},
					},
				},
			},
		},
	}

	err = v.clients.runtimeClient.Create(ctx, pod)
	if err != nil {
		return fmt.Errorf("error creating pvc: %w", err)
	}
	v.createdObjects = append(v.createdObjects, pod)

	if err := v.waitUntilObjectIsReady(ctx, pod, verifyPodIsReady); err != nil {
		return err
	}

	if err := v.waitUntilObjectIsReady(ctx, pvc, verifyPVCIsBound); err != nil {
		return err
	}
	return nil
}

// reconcile until pod is running and ensure pvc is bound
func verifyPodIsReady(obj client.Object) (bool, error) {
	podObj, ok := obj.(*corev1.Pod)
	if !ok {
		return false, fmt.Errorf("error asserting object %v to pod", client.ObjectKeyFromObject(obj))
	}
	if podObj.Status.Phase == corev1.PodRunning {
		return true, nil
	}
	return false, nil
}

// verify PVC is Bound
func verifyPVCIsBound(obj client.Object) (bool, error) {
	pvcObj, ok := obj.(*corev1.PersistentVolumeClaim)
	if !ok {
		return false, fmt.Errorf("error asserting object %v to pvc", client.ObjectKeyFromObject(obj))
	}
	if pvcObj.Status.Phase == corev1.ClaimBound {
		return true, nil
	}
	return false, nil
}

func (v *ValidationRun) GetStorageProfile(ctx context.Context) (*cdiv1beta1.StorageProfile, error) {
	storageProfile := &cdiv1beta1.StorageProfile{}
	err := v.clients.runtimeClient.Get(ctx, client.ObjectKey{Name: v.Configuration.StorageClass}, storageProfile)

	if err != nil {
		if apierrors.IsNotFound(err) {
			return nil, nil
		} else {
			return nil, fmt.Errorf("error getting storage profile: %w", err)
		}

	}

	return storageProfile, nil
}
