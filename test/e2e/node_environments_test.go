//go:build e2e

package e2e

import (
	"context"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"

	execkube "github.com/nebari-dev/javo/internal/executor/kube"
	"github.com/nebari-dev/javo/internal/pixienv"
)

// envInstallLog reads the log of the pod's environment install step.
func envInstallLog(pod *corev1.Pod) func(t *testing.T) string {
	return func(t *testing.T) string {
		t.Helper()
		return kubectl(t, "-n", pod.Namespace, "logs", pod.Name, "-c", pixienv.InstallContainer)
	}
}

// hasEnvsVolume reports whether the pod has the node volume for environments.
func hasEnvsVolume(pod *corev1.Pod) bool {
	for _, v := range pod.Spec.Volumes {
		if v.Name == pixienv.EnvsVolume {
			return true
		}
	}
	return false
}

// sampleApp starts the streamlit sample, the way its card does, and deletes it
// at the end of the test.
func sampleApp(t *testing.T, s *session) app {
	t.Helper()
	var a app
	s.json(http.MethodPost, "/api/samples/streamlit", nil, http.StatusCreated, &a)
	t.Cleanup(func() { s.do(http.MethodDelete, "/api/workspaces/"+a.Name, nil) })
	return a
}

// appContainerIndex is the index of the pod's "app" container.
func appContainerIndex(t *testing.T, pod *corev1.Pod) int {
	t.Helper()
	for i, ct := range pod.Spec.Containers {
		if ct.Name == "app" {
			return i
		}
	}
	t.Fatalf("pod %s has no app container", pod.Name)
	return 0
}

// podReady reports whether the pod's Ready condition is True.
func podReady(pod *corev1.Pod) bool {
	for _, cd := range pod.Status.Conditions {
		if cd.Type == corev1.PodReady {
			return cd.Status == corev1.ConditionTrue
		}
	}
	return false
}

// TestNodeEnvironments proves config.environments.location end to end. With
// home (the default) the second start of an app reuses the environment the
// first one installed in the home. With node the environments live on a
// volume on the node: apps and jobs carry it, nothing lands in the home, the
// app sees it read-only, and a restarted pod installs again. It upgrades the
// release and restores it at the end, so it runs only when
// TAPAS_E2E_NODE_ENVS=1 (make e2e-full runs it alone after TestNamespaceModes).
func TestNodeEnvironments(t *testing.T) {
	if os.Getenv("TAPAS_E2E_NODE_ENVS") != "1" {
		t.Skip("set TAPAS_E2E_NODE_ENVS=1; it reconfigures the deployment")
	}
	c := kube(t)
	s := newUser(t)
	me := s.me()
	ensureHomeClaim(t, c, me.ID)
	ownerUID(t, s, c, me.ID)

	t.Run("home keeps the environment across restarts", func(t *testing.T) {
		s := s.with(t)
		a := sampleApp(t, s)
		s.waitFor(a.Name, 8*time.Minute, running(t))
		s.json(http.MethodPost, "/api/workspaces/"+a.Name+"/stop", nil, http.StatusOK, nil)
		s.waitFor(a.Name, 2*time.Minute, func(a app) bool { return a.Phase == "Stopped" })
		s.json(http.MethodPost, "/api/workspaces/"+a.Name+"/start", nil, http.StatusOK, nil)
		s.waitFor(a.Name, 5*time.Minute, running(t))
		pod := appPod(t, c, me.ID, a.Name)
		if hasEnvsVolume(pod) {
			t.Fatalf("the home-location app pod has a %q volume", pixienv.EnvsVolume)
		}
		log := envInstallLog(pod)(t)
		t.Logf("env-install log of the second start:\n%s", log)
		if !strings.Contains(log, "installed before") {
			t.Fatalf("the second start did not reuse the home's environment:\n%s", log)
		}
	})

	// The node volume counts inside storage.scratch.diskLimit. The chart
	// defaults (scratch 20Gi + tmp 2Gi + node 8Gi) fit its 30Gi exactly, so
	// nothing else is set.
	// Registered before the upgrade so a partial upgrade is restored too. Not
	// helm rollback, for the reason TestNamespaceModes gives.
	t.Cleanup(func() {
		helm(t, "upgrade", "javo", "deploy/helm/javo", "--reuse-values", "--set", "config.environments.location=home", "--wait", "--timeout", "3m")
		waitRelease(t, c)
	})
	helm(t, "upgrade", "javo", "deploy/helm/javo", "--reuse-values", "--set", "config.environments.location=node", "--wait", "--timeout", "3m")
	waitRelease(t, c)

	t.Run("node puts environments on the node volume", func(t *testing.T) {
		// A person of their own: the home phase left an environment in the
		// first one's home, which would hide a node install writing there.
		s := newUser(t)
		me := s.me()
		ensureHomeClaim(t, c, me.ID)
		ownerUID(t, s, c, me.ID)
		a := sampleApp(t, s)
		s.waitFor(a.Name, 8*time.Minute, running(t))
		pod := appPod(t, c, me.ID, a.Name)
		if !hasEnvsVolume(pod) {
			t.Fatalf("the app pod has no %q volume", pixienv.EnvsVolume)
		}
		// The positive control: $HOME is the home mount and writable, so a
		// failing ls can only mean ~/.javo/envs is absent.
		out := kubectl(t, "-n", pod.Namespace, "exec", pod.Name, "-c", "app", "--", "sh", "-c", `echo HOME=$HOME; test -w "$HOME" && echo home-writable; ls ~/.javo/envs 2>&1; echo rc=$?`)
		t.Logf("the home in the app container:\n%s", out)
		if !strings.Contains(out, "HOME=/home/user\n") || !strings.Contains(out, "home-writable") {
			t.Fatalf("the home is not the writable mount the check assumes:\n%s", out)
		}
		if strings.Contains(out, "rc=0") || !strings.Contains(out, "No such file or directory") {
			t.Fatalf("the home holds ~/.javo/envs with the node location:\n%s", out)
		}
		envsPath := pixienv.NodeEnvsRoot + "/envs"
		found := false
		for _, m := range pod.Spec.Containers[appContainerIndex(t, pod)].VolumeMounts {
			if m.MountPath == envsPath {
				found = true
				if !m.ReadOnly || m.Name != pixienv.EnvsVolume {
					t.Fatalf("mount at %s = %+v, want read-only volume %q", envsPath, m, pixienv.EnvsVolume)
				}
			}
		}
		if !found {
			t.Fatalf("the app container has no mount at %s", envsPath)
		}
		out = kubectl(t, "-n", pod.Namespace, "exec", pod.Name, "-c", "app", "--", "sh", "-c", "touch "+envsPath+"/e2e-write 2>&1; echo rc=$?")
		t.Logf("write to the read-only mount:\n%s", out)
		if strings.Contains(out, "rc=0") || !strings.Contains(out, "Read-only file system") {
			t.Fatalf("a write to %s did not fail with a read-only error:\n%s", envsPath, out)
		}

		var job struct{ Name string }
		s.json(http.MethodPost, "/api/job-samples/jobs-python", nil, http.StatusCreated, &job)
		t.Cleanup(func() { s.do(http.MethodDelete, "/api/jobs/"+job.Name, nil) })
		_, k8sJob := runToEnd(t, s, job.Name)
		var pods corev1.PodList
		if err := c.List(context.Background(), &pods, client.InNamespace(appsNS), client.MatchingLabels{execkube.LabelJobName: k8sJob}); err != nil {
			t.Fatal(err)
		}
		if len(pods.Items) == 0 {
			t.Fatalf("no pod for run %s", k8sJob)
		}
		for i := range pods.Items {
			if !hasEnvsVolume(&pods.Items[i]) {
				t.Errorf("job pod %s has no %q volume", pods.Items[i].Name, pixienv.EnvsVolume)
			}
		}

		// A new pod starts with an empty node volume: it installs again.
		old := pod.UID
		if err := c.Delete(context.Background(), pod); err != nil {
			t.Fatal(err)
		}
		var fresh *corev1.Pod
		for deadline := time.Now().Add(2 * time.Minute); ; time.Sleep(2 * time.Second) {
			var p corev1.Pod
			if err := c.Get(context.Background(), client.ObjectKeyFromObject(pod), &p); err == nil && p.UID != old {
				fresh = &p
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("the app pod was not recreated after it was deleted")
			}
		}
		for deadline := time.Now().Add(8 * time.Minute); ; time.Sleep(2 * time.Second) {
			var p corev1.Pod
			if err := c.Get(context.Background(), client.ObjectKeyFromObject(pod), &p); err == nil && p.UID == fresh.UID && podReady(&p) {
				fresh = &p
				break
			}
			if time.Now().After(deadline) {
				t.Fatal("the recreated app pod did not become Ready")
			}
		}
		s.waitFor(a.Name, 2*time.Minute, running(t))
		log := envInstallLog(fresh)(t)
		t.Logf("env-install log of the recreated pod, first line: %s", strings.SplitN(log, "\n", 2)[0])
		if !strings.Contains(log, "Installing") {
			t.Fatalf("the recreated pod did not install its environment:\n%.2000s", log)
		}
	})
}
