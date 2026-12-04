package kube

import (
	"reflect"
	"testing"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	"k8s.io/utils/ptr"

	"github.com/nebari-dev/javo/internal/model"
	"github.com/nebari-dev/javo/internal/pixienv"
	"github.com/nebari-dev/javo/internal/podspec"
	"github.com/nebari-dev/javo/internal/storage/podstorage"
	"github.com/nebari-dev/javo/internal/workload"
)

func laidOut(in podstorage.Input) *corev1.Pod {
	s := workload.Spec{Ref: workload.Ref{Owner: "alice"}, Main: workload.Unit{Name: workload.MainUnit}}
	podstorage.Build("alice", in).AddTo(&s)
	return Render(s, podspec.Isolation{})
}

func TestCoLocationNeedsTheOwnersOtherPodsOnTheSameNode(t *testing.T) {
	aff := laidOut(podstorage.Input{CoLocate: true}).Spec.Affinity
	if aff == nil || aff.PodAffinity == nil || len(aff.PodAffinity.RequiredDuringSchedulingIgnoredDuringExecution) != 1 {
		t.Fatalf("affinity = %+v", aff)
	}
	term := aff.PodAffinity.RequiredDuringSchedulingIgnoredDuringExecution[0]
	if term.TopologyKey != corev1.LabelHostname || term.LabelSelector.MatchLabels[model.LabelOwner] != "alice" {
		t.Errorf("term = %+v", term)
	}
	if got := laidOut(podstorage.Input{}).Spec.Affinity; got != nil {
		t.Errorf("shared mode must not constrain placement, affinity = %+v", got)
	}
}

func TestScratchIsNodeLocalAndSafeToEvict(t *testing.T) {
	pod := laidOut(podstorage.Input{ScratchMax: resource.MustParse("20Gi")})
	if got := pod.Annotations[SafeToEvictAnnotation]; got != "scratch,tmp" {
		t.Errorf("safe-to-evict = %q", got)
	}
	for _, v := range pod.Spec.Volumes {
		if v.Name != "scratch" && v.Name != "tmp" {
			continue
		}
		if v.EmptyDir == nil || v.EmptyDir.SizeLimit == nil || v.EmptyDir.SizeLimit.Cmp(resource.MustParse("20Gi")) != 0 {
			t.Errorf("%s volume = %+v", v.Name, v)
		}
	}
}

func TestEvictableListsTheLocalVolumesItHas(t *testing.T) {
	limit := resource.MustParse("8Gi")
	tests := []struct {
		name    string
		volumes []workload.Volume
		want    string
	}{
		{"scratch and tmp only", nil, "scratch,tmp"},
		{"with the node's environments", []workload.Volume{{Name: pixienv.EnvsVolume, Limit: &limit}}, "scratch,tmp,envs"},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			s := workload.Spec{Ref: workload.Ref{Owner: "alice"}, Main: workload.Unit{Name: workload.MainUnit}}
			podstorage.Build("alice", podstorage.Input{}).AddTo(&s)
			s.Volumes = append(s.Volumes, tc.volumes...)
			if got := Render(s, podspec.Isolation{}).Annotations[SafeToEvictAnnotation]; got != tc.want {
				t.Errorf("safe-to-evict = %q, want %q", got, tc.want)
			}
		})
	}
}

// One person's pod cannot fill the node's disk (and with it the database and
// everyone else's pods): the app container has a limit on all it writes to
// node-local disk. The request stays zero so the limit does not reserve disk
// on a small node.
func TestTheContainersDiskIsLimited(t *testing.T) {
	r := laidOut(podstorage.Input{DiskMax: resource.MustParse("30Gi")}).Spec.Containers[0].Resources
	if lim := r.Limits[corev1.ResourceEphemeralStorage]; lim.Cmp(resource.MustParse("30Gi")) != 0 {
		t.Fatalf("ephemeral-storage limit = %s", lim.String())
	}
	if req, ok := r.Requests[corev1.ResourceEphemeralStorage]; !ok || !req.IsZero() {
		t.Fatalf("ephemeral-storage request = %v (set %v), want an explicit 0", req.String(), ok)
	}
}

func TestAConfigMapVolumeMountsItsKeys(t *testing.T) {
	for _, tc := range []struct {
		name     string
		optional bool
		want     *bool
	}{
		{"required when not asked otherwise", false, nil},
		{"optional only when asked", true, ptr.To(true)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := volume(workload.Volume{Name: "trust", ConfigMap: &workload.ConfigMapFiles{
				Name: "nebari-trust-bundle", Keys: []string{"ca-certificates.crt", "other"}, Optional: tc.optional,
			}})
			if got.Name != "trust" || got.ConfigMap == nil || got.EmptyDir != nil || got.Secret != nil || got.PersistentVolumeClaim != nil {
				t.Fatalf("volume = %+v, want only a ConfigMap source", got)
			}
			if got.ConfigMap.Name != "nebari-trust-bundle" {
				t.Errorf("name = %q", got.ConfigMap.Name)
			}
			wantItems := []corev1.KeyToPath{{Key: "ca-certificates.crt", Path: "ca-certificates.crt"}, {Key: "other", Path: "other"}}
			if !reflect.DeepEqual(got.ConfigMap.Items, wantItems) {
				t.Errorf("items = %+v, want %+v", got.ConfigMap.Items, wantItems)
			}
			if !reflect.DeepEqual(got.ConfigMap.Optional, tc.want) {
				t.Errorf("optional = %v, want %v", got.ConfigMap.Optional, tc.want)
			}
		})
	}
}
