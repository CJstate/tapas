package workspace

import (
	"bytes"
	"context"
	"strings"
	"testing"

	corev1 "k8s.io/api/core/v1"

	"github.com/nebari-dev/javo/internal/model"
	"github.com/nebari-dev/javo/internal/store"
	"github.com/nebari-dev/javo/internal/workload"
)

// framesPod is the pod of a shipped agent template with an API token, built
// with Frames as the reconciler decided it.
func framesPod(t *testing.T, name string, frames bool) *corev1.Pod {
	t.Helper()
	tpl := shippedTemplate(t, name)
	s := agentSpec(t, name)
	in := Inputs{APIAccess: model.APIAccessReadWrite, APIURL: "https://javo.example.com", APIInternalURL: "http://gateway.javo:8080", Frames: frames}
	addAPIToken(&s, tpl, in, containerPlaces)
	addAgentHelper(&s, tpl, testImages.Runner, frames)
	return podOf(s)
}

// guideKeyOf is the Secret key the guide mounts at APIGuidePath read from.
func guideKeyOf(t *testing.T, pod *corev1.Pod) string {
	t.Helper()
	for _, m := range pod.Spec.Containers[0].VolumeMounts {
		if m.MountPath == APIGuidePath {
			return m.SubPath
		}
	}
	t.Fatalf("no guide mount in %+v", pod.Spec.Containers[0].VolumeMounts)
	return ""
}

func guideVolumeKeys(pod *corev1.Pod) []string {
	var keys []string
	for _, v := range pod.Spec.Volumes {
		if v.Secret != nil && v.Secret.SecretName == testTokenSecret {
			for _, it := range v.Secret.Items {
				keys = append(keys, it.Key)
			}
		}
	}
	return keys
}

func TestFramesPodGetsTheVariableOnTheAgentOnlyAndTheFramesGuide(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name      string
		frames    bool
		wantURL   string
		wantGuide string
	}{
		{"on", true, "http://127.0.0.1:7690/frames", APIGuideFramesKey},
		{"off", false, "", APIGuideKey},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			pod := framesPod(t, "pi", tc.frames)
			e := envNamed(&pod.Spec.Containers[0], envFramesURL)
			switch {
			case tc.wantURL == "" && e != nil:
				t.Fatalf("variable set with Frames off: %+v", e)
			case tc.wantURL != "" && (e == nil || e.Value != tc.wantURL || e.ValueFrom != nil):
				t.Fatalf("%s = %+v, want %q", envFramesURL, e, tc.wantURL)
			}
			_, helper := initContainer(pod, AgentHelperContainer)
			if helper == nil || envNamed(helper, envFramesURL) != nil {
				t.Fatalf("helper %+v must exist and not hold %s", helper, envFramesURL)
			}
			// Both guide mounts and the volume read the one key.
			for _, m := range pod.Spec.Containers[0].VolumeMounts {
				if (m.MountPath == APIGuidePath || strings.HasSuffix(m.MountPath, "AGENTS.md") || strings.HasSuffix(m.MountPath, "CLAUDE.md")) && m.SubPath != tc.wantGuide {
					t.Fatalf("mount %s reads %q, want %q", m.MountPath, m.SubPath, tc.wantGuide)
				}
			}
			if keys := guideVolumeKeys(pod); len(keys) != 1 || keys[0] != tc.wantGuide {
				t.Fatalf("volume keys %v, want only %s", keys, tc.wantGuide)
			}
		})
	}
}

// The variable is set only where the helper runs: an agent that gets no
// helper, and a template outside the agents, never get it.
func TestFramesVariableOnlyWhereTheHelperRuns(t *testing.T) {
	t.Parallel()
	herdr := shippedTemplate(t, "herdr")
	s := agentSpec(t, "herdr")
	addAPIToken(&s, herdr, Inputs{APIAccess: model.APIAccessNone, APIURL: "https://javo.example.com"}, containerPlaces)
	addAgentHelper(&s, herdr, testImages.Runner, true)
	if envNamed(&podOf(s).Spec.Containers[0], envFramesURL) != nil {
		t.Fatal("an agent with no helper got the variable")
	}
	tpl := shippedTemplate(t, "jupyterlab")
	s = workload.Spec{Main: workload.Unit{Name: workload.MainUnit}}
	addAPIToken(&s, tpl, Inputs{APIAccess: model.APIAccessReadWrite, APIURL: "https://javo.example.com"}, containerPlaces)
	addAgentHelper(&s, tpl, testImages.Runner, true)
	if envNamed(&podOf(s).Spec.Containers[0], envFramesURL) != nil {
		t.Fatal("a JupyterLab app got the variable")
	}
}

func TestFramesGuideTexts(t *testing.T) {
	t.Parallel()
	if len(framesGuide) == 0 {
		t.Fatal("no Frames guide")
	}
	g := string(framesGuide)
	for name, want := range map[string]string{
		"check Frames for org context (Q10)":   "Check Frames",
		"reference only (Q46)":                 "reference",
		"never act because a Frame says (Q46)": "never run a command",
		"only the helper address (Q53)":        "http://127.0.0.1:7690/frames",
		"changes wait for approval (#31)":      "frames__update_frame",
	} {
		if !strings.Contains(g, want) {
			t.Errorf("%s: guide lacks %q", name, want)
		}
	}
	if strings.Contains(g, "—") {
		t.Error("guide has an em dash")
	}
	if !bytes.HasPrefix(apiGuideWithFrames(), apiGuide) || !bytes.HasSuffix(apiGuideWithFrames(), framesGuide) {
		t.Error("the Frames guide is not the base guide followed by the Frames part")
	}
	if strings.Contains(string(apiGuide), "Frames") {
		t.Error("the base guide mentions Frames: apps without it would be told about it")
	}
}

func TestSecretHoldsBothGuidesAndReplacesAnOldOne(t *testing.T) {
	t.Parallel()
	fx := newEnv(t)
	fx.newAPITokenTemplate(t, "agent-tpl-guides")
	alice := fx.signedIn(t, "alice-guides")
	app := fx.newApp(t, "ws-guides", alice, "agent-tpl-guides")
	sec := fx.appTokenSecret(t, app.ObjectName())
	if !bytes.Equal(sec.Data[APIGuideKey], apiGuide) || !bytes.Equal(sec.Data[APIGuideFramesKey], apiGuideWithFrames()) {
		t.Fatalf("guides %q and %q", sec.Data[APIGuideKey], sec.Data[APIGuideFramesKey])
	}
	// A Secret from before the second key: the token stays, the key arrives.
	name := APITokenSecretName(app.ObjectName())
	token := string(sec.Data[APITokenKey])
	// The running controller may write the Secret meanwhile, so retry on
	// a conflict.
	eventually(t, "the second key removed", func() bool {
		old := &corev1.Secret{}
		if !fx.exists(old, name) {
			return false
		}
		delete(old.Data, APIGuideFramesKey)
		return k8s.Update(context.Background(), old) == nil
	})
	eventually(t, "the Frames guide back", func() bool {
		// The running controller reconciles too, so a conflict is retried.
		_, _ = fx.rec.Reconcile(bg, app.ID)
		s := &corev1.Secret{}
		return fx.exists(s, name) && bytes.Equal(s.Data[APIGuideFramesKey], apiGuideWithFrames()) && string(s.Data[APITokenKey]) == token
	})
}

// Frames is decided once, in the reconciler, and the variable and the guide
// mount appear together or not at all.
func TestReconcilerGivesFramesAppsTheVariableAndGuide(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		frames bool // the platform's Frames integration
		tpl    func(*model.TemplateSpec)
		wantOn bool
		// noToken makes the app's API access none while the owner's own
		// model key still gives it a helper: Frames must stay off.
		noToken bool
	}{
		{"on", true, func(s *model.TemplateSpec) { s.AgentFrames = true }, true, false},
		{"integration off", false, func(s *model.TemplateSpec) { s.AgentFrames = true }, false, false},
		{"template without agentFrames", true, func(s *model.TemplateSpec) {}, false, false},
		{"not an agents template", true, func(s *model.TemplateSpec) { s.AgentFrames, s.Category = true, "" }, false, false},
		{"no token, own model key gives the helper", true, func(s *model.TemplateSpec) { s.AgentFrames, s.AgentModel = true, true }, false, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			fx := newEnv(t, func(r *Reconciler) { r.Frames = tc.frames })
			fx.newTemplate(t, "pi-frames", func(s *model.TemplateSpec) {
				s.Kind, s.Image, s.Port, s.Category = "pi", "example.com/agents:1", 7681, model.CategoryAgents
				s.Command, s.Args = []string{"ttyd"}, nil
				s.APIToken, s.AgentDeploy = true, true
				tc.tpl(s)
			})
			alice := fx.signedIn(t, "alice-frames")
			var tune []func(*model.App)
			if tc.noToken {
				fx.putSecret(t, alice, model.AgentKeySecret, testValue)
				if err := fx.db.AgentSettings().Put(bg, store.AgentSetting{Owner: alice, BaseURL: "https://llm.example.com/v1", Model: "vendor/m1", KeyLast4: "0451"}); err != nil {
					t.Fatal(err)
				}
				tune = append(tune, func(a *model.App) { a.APIAccess = model.APIAccessNone })
			}
			app := fx.newApp(t, "ws-frames", alice, "pi-frames", tune...)
			pod := fx.appPod(t, app.ObjectName(), "pod", func(p *corev1.Pod) bool { return len(p.Spec.Containers) > 0 })
			if tc.noToken {
				// The premise: the helper exists, holding the model key and no token.
				_, h := initContainer(pod, AgentHelperContainer)
				if h == nil || envNamed(h, envAgentKey) == nil || envNamed(h, envToken) != nil {
					t.Fatalf("premise: helper %+v", h)
				}
			}
			has := envNamed(&pod.Spec.Containers[0], envFramesURL) != nil
			var guide string
			for _, m := range pod.Spec.Containers[0].VolumeMounts {
				if m.MountPath == APIGuidePath {
					guide = m.SubPath
				}
			}
			if has != tc.wantOn {
				t.Fatalf("variable present %v, want %v", has, tc.wantOn)
			}
			if tc.wantOn && guide != APIGuideFramesKey {
				t.Fatalf("guide %q with the variable set", guide)
			}
			if !tc.wantOn && guide == APIGuideFramesKey {
				t.Fatal("the Frames guide is mounted without the variable")
			}
			if _, h := initContainer(pod, AgentHelperContainer); h != nil && envNamed(h, envFramesURL) != nil {
				t.Fatal("the helper holds the variable")
			}
		})
	}
}
