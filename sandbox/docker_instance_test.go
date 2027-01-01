package sandbox

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestValidateInstance(t *testing.T) {
	for _, ok := range []string{"", "oleaobscura", "b2"} {
		if err := ValidateInstance(ok); err != nil {
			t.Errorf("%q: %v", ok, err)
		}
	}
	for _, bad := range []string{"2b", "Olea", "a-b", "a b", "a/b", strings.Repeat("a", 33)} {
		if ValidateInstance(bad) == nil {
			t.Errorf("%q was accepted", bad)
		}
	}
}

func TestInstanceNames(t *testing.T) {
	plain := NewDockerBackend(DockerConfig{})
	named := NewDockerBackend(DockerConfig{Instance: "olea"})
	if plain.managedBy() != ManagedByRunner || plain.containerName("artex-worker-", "1") != "artex-worker-1" ||
		plain.cfg.TaskNetPrefix != DefaultTaskNetPrefix || plain.mcpContainerName("1", "x") != mcpContainerName("1", "x") {
		t.Error("an unset instance changed a label or a name")
	}
	if named.managedBy() != "artex-runner-olea" || named.containerName("artex-worker-", "1") != "artex-worker-olea-1" ||
		named.cfg.TaskNetPrefix != "artex-task-olea-" || named.mcpContainerName("1", "x") == mcpContainerName("1", "x") {
		t.Error("the instance does not separate every label and name")
	}
	if custom := NewDockerBackend(DockerConfig{Instance: "olea", TaskNetPrefix: "mine-"}); custom.cfg.TaskNetPrefix != "mine-" {
		t.Errorf("operator's network prefix replaced by %q", custom.cfg.TaskNetPrefix)
	}
}

// Both installs have a task 1. Recovery removes the proxies it finds, so it must
// see its own only, in both directions, even if the engine ignores the filter.
func TestRecoverLeavesOtherInstanceAlone(t *testing.T) {
	for instance, own := range map[string]string{"": "original", "olea": "branded"} {
		var deleted []string
		b := newFakeDockerBackendWithConfig(t, DockerConfig{Instance: instance}, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/containers/json"):
				if f, _ := url.QueryUnescape(r.URL.RawQuery); instance != "" && !strings.Contains(f, LabelManagedBy+"="+ManagedByRunner+"-"+instance) {
					t.Errorf("unexpected filter: %s", f)
				}
				_ = json.NewEncoder(w).Encode([]any{
					map[string]any{"Id": "original", "Labels": map[string]string{LabelManagedBy: ManagedByRunner, LabelTask: "1", LabelComponent: ComponentProxy}},
					map[string]any{"Id": "branded", "Labels": map[string]string{LabelManagedBy: ManagedByRunner + "-olea", LabelTask: "1", LabelComponent: ComponentProxy}},
				})
			case r.Method == http.MethodGet && strings.HasSuffix(r.URL.Path, "/networks"):
				_, _ = w.Write([]byte("[]"))
			case r.Method == http.MethodDelete:
				deleted = append(deleted, r.URL.Path[strings.LastIndex(r.URL.Path, "/")+1:])
				w.WriteHeader(http.StatusNoContent)
			default:
				http.NotFound(w, r)
			}
		}))
		if _, err := b.Recover(context.Background()); err != nil {
			t.Fatal(err)
		}
		if len(deleted) != 1 || deleted[0] != own {
			t.Errorf("instance %q removed %v, want only %s", instance, deleted, own)
		}
	}
}
