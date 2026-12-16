/*
Copyright 2019 The OpenEBS Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.

This code was taken from https://github.com/rancher/local-path-provisioner
and modified to work with the configuration options used by OpenEBS
*/

package app

import (
	"context"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	k8serror "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
	"k8s.io/klog/v2"
	"k8s.io/klog/v2/ktesting"
)

func TestConvertToK(t *testing.T) {
	type args struct {
		limit      string
		pvcStorage int64
	}
	tests := map[string]struct {
		name    string
		args    args
		want    string
		wantErr bool
	}{
		"Missing limit grace": {
			args: args{
				limit:      "",
				pvcStorage: 5000000000,
			},
			want:    "0k",
			wantErr: false,
		},
		"Present limit with grace": {
			args: args{
				limit:      "0%",
				pvcStorage: 5000,
			},
			want:    "5k",
			wantErr: false,
		},
		"Present limit grace exceeding 100%": {
			args: args{
				limit:      "200%",
				pvcStorage: 5000000,
			},
			want:    "9766k",
			wantErr: false,
		},
		"Present limit grace with decimal%": {
			args: args{
				limit:      ".5%",
				pvcStorage: 1000,
			},
			want:    "1k", // the final result of limit can't be a float
			wantErr: false,
		},
		"Present limit grace with invalid pattern": {
			args: args{
				limit:      "10",
				pvcStorage: 10000,
			},
			want:    "",
			wantErr: true,
		},
		"Present limit grace with only %": {
			args: args{
				limit:      "%",
				pvcStorage: 10000,
			},
			want:    "",
			wantErr: true,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := convertToK(tt.args.limit, tt.args.pvcStorage)
			if (err != nil) != tt.wantErr {
				t.Errorf("convertToK() error = %v, wantErr %v", err, tt.wantErr)
				return
			}
			if got != tt.want {
				t.Errorf("convertToK() = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestLaunchPodUsesLogsAsTerminationMessageOnError(t *testing.T) {
	p := &Provisioner{
		kubeClient:  fake.NewSimpleClientset(),
		namespace:   "openebs",
		helperImage: "openebs/linux-utils",
	}
	config := podConfig{
		pOpts: &HelperPodOptions{
			name:               "pvc-1",
			cmdsForPath:        []string{"mkdir", "-m", "0777", "-p", "/data/pvc-1"},
			nodeAffinityLabels: map[string]string{k8sNodeLabelKeyHostname: "node-one"},
			serviceAccountName: "openebs-localpv-provisioner",
			imagePullPolicy:    corev1.PullIfNotPresent,
		},
		parentDir: "/var/openebs/local",
		volumeDir: "pvc-1",
		podName:   "init",
	}

	hPod, err := p.launchPod(context.Background(), config)
	if err != nil {
		t.Fatalf("launchPod() error = %v", err)
	}
	if got := hPod.Spec.Containers[0].TerminationMessagePolicy; got != corev1.TerminationMessageFallbackToLogsOnError {
		t.Errorf("TerminationMessagePolicy = %q, want %q", got, corev1.TerminationMessageFallbackToLogsOnError)
	}
}

func TestExitPod(t *testing.T) {
	const podName = "init-pvc-1"

	tests := map[string]struct {
		status corev1.PodStatus
		// deleting marks the helper pod as being deleted.
		deleting bool
		// laterStatus, if set, is the status of the helper pod when it is
		// read again after the first wait.
		laterStatus *corev1.PodStatus
		// laterErr, if set, is returned when the helper pod is read again
		// after the first wait.
		laterErr error
		// hideOutput leaves the output of the helper container out of the error.
		hideOutput bool
		// wantErr lists the substrings expected in the returned error;
		// a nil wantErr expects no error.
		wantErr []string
		// notWantErr lists the substrings that must not be in the returned error.
		notWantErr []string
		// wantLog lists the substrings expected in the provisioner log.
		wantLog []string
	}{
		"helper pod succeeds": {
			status: corev1.PodStatus{Phase: corev1.PodSucceeded},
		},
		"helper pod fails with error output": {
			status: corev1.PodStatus{
				Phase: corev1.PodFailed,
				ContainerStatuses: []corev1.ContainerStatus{{
					Name: "local-path-init",
					State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{
						ExitCode: 1,
						Reason:   "Error",
						Message:  "mkdir: can't create directory '/data/pvc-1': Read-only file system\n",
					}},
				}},
			},
			wantErr: []string{
				"pod init-pvc-1 has failed",
				"phase Failed",
				"container local-path-init terminated with exit code 1: Error: " +
					"mkdir: can't create directory '/data/pvc-1': Read-only file system",
			},
		},
		"helper pod output is left out when asked": {
			hideOutput: true,
			status: corev1.PodStatus{
				Phase: corev1.PodFailed,
				ContainerStatuses: []corev1.ContainerStatus{{
					Name: "local-path-cleanup",
					State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{
						ExitCode: 1,
						Reason:   "Error",
						Message:  "rm: can't remove '/data/pvc-1/tenant-secret.txt'\n",
					}},
				}},
			},
			wantErr: []string{
				"container local-path-cleanup terminated with exit code 1: Error",
			},
			notWantErr: []string{"tenant-secret"},
			wantLog: []string{
				"Helper pod did not succeed",
				"container local-path-cleanup terminated with exit code 1: Error: " +
					"rm: can't remove '/data/pvc-1/tenant-secret.txt'",
			},
		},
		"helper pod init container cannot be pulled": {
			status: corev1.PodStatus{
				Phase: corev1.PodPending,
				InitContainerStatuses: []corev1.ContainerStatus{{
					Name: "injected",
					State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{
						Reason: "ErrImagePull",
					}},
				}},
			},
			wantErr: []string{"init container injected waiting: ErrImagePull"},
		},
		"helper pod keeps running": {
			status: corev1.PodStatus{
				Phase: corev1.PodRunning,
				ContainerStatuses: []corev1.ContainerStatus{{
					Name:  "local-path-init",
					State: corev1.ContainerState{Running: &corev1.ContainerStateRunning{}},
				}},
			},
			wantErr: []string{"phase Running", "node node-one", "container local-path-init running"},
		},
		"helper pod is stuck while being deleted": {
			deleting: true,
			status:   corev1.PodStatus{Phase: corev1.PodRunning},
			wantErr: []string{
				"create process timeout after 1 seconds, pod init-pvc-1 status: " +
					"phase Running; node node-one; pod is being deleted",
			},
		},
		"helper pod succeeds during the last wait": {
			status:      corev1.PodStatus{Phase: corev1.PodPending},
			laterStatus: &corev1.PodStatus{Phase: corev1.PodSucceeded},
		},
		"helper pod fails during the last wait": {
			status: corev1.PodStatus{Phase: corev1.PodPending},
			laterStatus: &corev1.PodStatus{
				Phase: corev1.PodFailed,
				ContainerStatuses: []corev1.ContainerStatus{{
					Name: "local-path-init",
					State: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{
						ExitCode: 1,
						Reason:   "Error",
					}},
				}},
			},
			wantErr: []string{
				"pod init-pvc-1 has failed: phase Failed; node node-one; " +
					"container local-path-init terminated with exit code 1: Error",
			},
		},
		"helper pod disappears while waiting": {
			status: corev1.PodStatus{
				Phase: corev1.PodPending,
				ContainerStatuses: []corev1.ContainerStatus{{
					Name: "local-path-init",
					State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{
						Reason: "ContainerCreating",
					}},
				}},
			},
			laterErr: k8serror.NewNotFound(corev1.Resource("pods"), podName),
			wantErr: []string{
				`pod init-pvc-1 disappeared while waiting (pods "init-pvc-1" not found); last status: ` +
					"phase Pending; node node-one; container local-path-init waiting: ContainerCreating",
			},
		},
		"helper pod cannot be read while waiting": {
			status:   corev1.PodStatus{Phase: corev1.PodPending},
			laterErr: k8serror.NewTimeoutError("request did not complete within requested timeout", 1),
			wantErr: []string{
				"unable to get pod init-pvc-1 while waiting " +
					"(Timeout: request did not complete within requested timeout); last status: phase Pending",
			},
		},
		"helper pod is evicted": {
			status: corev1.PodStatus{
				Phase:   corev1.PodFailed,
				Reason:  "Evicted",
				Message: "The node was low on resource: ephemeral-storage.",
			},
			wantErr: []string{
				"pod init-pvc-1 has failed",
				"pod: Evicted: The node was low on resource: ephemeral-storage.",
			},
		},
		"helper pod cannot be scheduled": {
			status: corev1.PodStatus{
				Phase: corev1.PodPending,
				Conditions: []corev1.PodCondition{{
					Type:    corev1.PodScheduled,
					Status:  corev1.ConditionFalse,
					Reason:  corev1.PodReasonUnschedulable,
					Message: "0/1 nodes are available: 1 node(s) had untolerated taint.",
				}},
			},
			wantErr: []string{
				"create process timeout after 1 seconds, pod init-pvc-1 status: phase Pending",
				"not scheduled: Unschedulable: 0/1 nodes are available: 1 node(s) had untolerated taint.",
			},
		},
		"helper pod image cannot be pulled": {
			status: corev1.PodStatus{
				Phase: corev1.PodPending,
				ContainerStatuses: []corev1.ContainerStatus{{
					Name: "local-path-init",
					State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{
						Reason:  "ImagePullBackOff",
						Message: "Back-off pulling image \"openebs/linux-utils\"",
					}},
				}},
			},
			wantErr: []string{
				"create process timeout after 1 seconds",
				"container local-path-init waiting: ImagePullBackOff: Back-off pulling image \"openebs/linux-utils\"",
			},
		},
	}

	originalTimeout := CmdTimeoutCounts
	CmdTimeoutCounts = 1
	t.Cleanup(func() { CmdTimeoutCounts = originalTimeout })

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			helperPod := &corev1.Pod{
				ObjectMeta: metav1.ObjectMeta{Name: podName, Namespace: "openebs"},
				Spec:       corev1.PodSpec{RestartPolicy: corev1.RestartPolicyNever, NodeName: "node-one"},
				Status:     tc.status,
			}
			if tc.deleting {
				helperPod.DeletionTimestamp = &metav1.Time{Time: time.Now()}
			}
			client := fake.NewSimpleClientset(helperPod.DeepCopy())
			reads := 0
			client.PrependReactor("get", "pods", func(k8stesting.Action) (bool, runtime.Object, error) {
				reads++
				// The second read of the helper pod is the one after the first wait.
				if reads != 2 {
					return false, nil, nil
				}
				if tc.laterErr != nil {
					return true, nil, tc.laterErr
				}
				if tc.laterStatus != nil {
					laterPod := helperPod.DeepCopy()
					laterPod.Status = *tc.laterStatus
					return true, laterPod, nil
				}
				return false, nil, nil
			})
			logger := ktesting.NewLogger(t, ktesting.NewConfig(ktesting.BufferLogs(true)))
			p := &Provisioner{kubeClient: client, namespace: "openebs"}

			err := p.exitPod(klog.NewContext(context.Background(), logger), podName, !tc.hideOutput)
			if tc.wantErr == nil && err != nil {
				t.Fatalf("exitPod() error = %v, want nil", err)
			}
			if tc.wantErr != nil && err == nil {
				t.Fatalf("exitPod() error = nil, want an error containing %q", tc.wantErr)
			}
			for _, want := range tc.wantErr {
				if !strings.Contains(err.Error(), want) {
					t.Errorf("exitPod() error = %q, want it to contain %q", err, want)
				}
			}

			for _, unwanted := range tc.notWantErr {
				if strings.Contains(err.Error(), unwanted) {
					t.Errorf("exitPod() error = %q, want it not to contain %q", err, unwanted)
				}
			}

			logs := logger.GetSink().(ktesting.Underlier).GetBuffer().String()
			for _, want := range tc.wantLog {
				if !strings.Contains(logs, want) {
					t.Errorf("provisioner log = %q, want it to contain %q", logs, want)
				}
			}

			_, getErr := client.Tracker().Get(corev1.SchemeGroupVersion.WithResource("pods"), "openebs", podName)
			if !k8serror.IsNotFound(getErr) {
				t.Errorf("expected the helper pod to be deleted, got error %v", getErr)
			}
		})
	}
}

func TestFormatReason(t *testing.T) {
	longOutput := strings.Repeat("x", maxHelperPodMessageLen+10)

	tests := map[string]struct {
		reason  string
		message string
		want    string
	}{
		"no reason or message": {
			want: "prefix",
		},
		"reason only": {
			reason: "Error",
			want:   "prefix: Error",
		},
		"multi-line message is collapsed into one line": {
			reason:  "Error",
			message: "\n+ set -e\n  mkdir: can't create directory\t'/data/pvc-1'\n\n",
			want:    "prefix: Error: + set -e mkdir: can't create directory '/data/pvc-1'",
		},
		"long message keeps both ends": {
			message: "head " + longOutput + " tail",
			want: "prefix: head " + longOutput[:maxHelperPodMessageLen/2-5] + "..." +
				longOutput[len(longOutput)-maxHelperPodMessageLen/2+5:] + " tail",
		},
		"long message is not cut inside a multi-byte character": {
			// Both cuts fall on the second byte of an "é", which is dropped whole.
			message: strings.Repeat("x", maxHelperPodMessageLen/2-1) + "éé" +
				strings.Repeat("x", maxHelperPodMessageLen/2-1),
			want: "prefix: " + strings.Repeat("x", maxHelperPodMessageLen/2-1) + "..." +
				strings.Repeat("x", maxHelperPodMessageLen/2-1),
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := formatReason("prefix", tc.reason, tc.message); got != tc.want {
				t.Errorf("formatReason() = %q, want %q", got, tc.want)
			}
		})
	}
}
