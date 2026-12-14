//go:build integration

package integration

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	adaptive "github.com/adaptive-scale/pulumi-adaptive/sdk/go/adaptive"
	"github.com/adaptive-scale/pulumi-adaptive/tests/integration/internal/harness"
	"github.com/pulumi/pulumi/sdk/v3/go/auto/optimport"
	"github.com/pulumi/pulumi/sdk/v3/go/pulumi"
	"github.com/stretchr/testify/require"
)

// Uses the real Pulumi engine, generated Go SDK, and locally built plugin.
// All writes target a disposable loopback fixture, never an Adaptive workspace.
func TestServiceAccountTimeoutOverrideEngine(t *testing.T) {
	const token = "adaptive:index:ServiceAccountTimeoutOverride"
	const path = "/api/v1/terraform/workspace/account/timeout/overrides"
	plugin, err := filepath.Abs("../../provider/bin/pulumi-resource-adaptive")
	require.NoError(t, err)
	require.FileExists(t, plugin, "run make build before this test")
	t.Setenv("PATH", filepath.Dir(plugin)+string(os.PathListSeparator)+os.Getenv("PATH"))
	chosen, err := exec.LookPath("pulumi-resource-adaptive")
	require.NoError(t, err)
	require.Equal(t, plugin, chosen)
	t.Setenv("PULUMI_HOME", t.TempDir())
	t.Setenv("PULUMI_DISABLE_AUTOMATIC_PLUGIN_ACQUISITION", "true")
	t.Setenv("PULUMI_IGNORE_AMBIENT_PLUGINS", "")
	t.Setenv("PULUMI_SKIP_UPDATE_CHECK", "true")

	var mu sync.Mutex
	seed := func(id, subject string) map[string]any {
		return map[string]any{"id": id, "subjectType": "user", "subjectId": subject,
			"endpointId": "", "timeout": "1h", "reason": "preexisting", "expiresAt": nil}
	}
	unmanaged := seed("unmanaged", "outside-stack")
	rows := map[string]map[string]any{"unmanaged": seed("unmanaged", "outside-stack"), "existing": seed("existing", "import-subject")}
	created := 0
	writes := 0
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Authorization") != "synthetic-override-test-token" {
			t.Error("unexpected authorization")
			w.WriteHeader(401)
			return
		}
		id := strings.TrimPrefix(r.URL.Path, path+"/")
		if r.Method == http.MethodPost && r.URL.Path == path {
			created++
			id = fmt.Sprintf("managed-%d", created)
		} else if id == r.URL.Path {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
			w.WriteHeader(500)
			return
		}
		if r.Method != http.MethodPost && rows[id] == nil {
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"code":"timeout_override_not_found","error":"not found"}`))
			return
		}
		switch r.Method {
		case http.MethodPost, http.MethodPut:
			var data map[string]any
			if err := json.NewDecoder(r.Body).Decode(&data); err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			if _, ok := data["expiresAt"]; !ok {
				t.Error("write must include expiresAt even to clear it")
			}
			for _, key := range []string{"subjectType", "subjectId", "endpointId"} {
				if r.Method == http.MethodPut && rows[id][key] != data[key] {
					t.Errorf("immutable field %s changed by PUT", key)
					w.WriteHeader(400)
					return
				}
			}
			data["id"] = id
			rows[id] = data
			writes++
			if r.Method == http.MethodPost {
				w.WriteHeader(201)
			}
		case http.MethodGet:
		case http.MethodDelete:
			delete(rows, id)
			writes++
			w.WriteHeader(204)
			return
		default:
			t.Errorf("unexpected method %s", r.Method)
			w.WriteHeader(500)
			return
		}
		_ = json.NewEncoder(w).Encode(rows[id])
	}))
	t.Cleanup(api.Close)

	args := adaptive.ServiceAccountTimeoutOverrideArgs{
		SubjectType: pulumi.String("user"), SubjectId: pulumi.String("managed-subject"),
		EndpointId: pulumi.String(" "), Timeout: pulumi.String("30m"), Reason: pulumi.String("managed"),
		ExpiresAt: pulumi.String("2098-12-31T19:00:00-05:00"),
	}
	declareImported := false
	cfg := harness.Config{URL: api.URL, ServiceToken: "synthetic-override-test-token"}
	_, stack := harness.DeployStack(t, cfg, "timeout-override-engine", func(ctx *pulumi.Context) error {
		if _, err := adaptive.NewServiceAccountTimeoutOverride(ctx, "managed", &args); err != nil {
			return err
		}
		if !declareImported {
			return nil
		}
		_, err := adaptive.NewServiceAccountTimeoutOverride(ctx, "existing", &adaptive.ServiceAccountTimeoutOverrideArgs{
			SubjectType: pulumi.String("user"), SubjectId: pulumi.String("import-subject"),
			Timeout: pulumi.String("1h"), Reason: pulumi.String("preexisting"),
		})
		return err
	})
	snapshot := func(id string) map[string]any {
		mu.Lock()
		defer mu.Unlock()
		if rows[id] == nil {
			return nil
		}
		out := make(map[string]any, len(rows[id]))
		for k, v := range rows[id] {
			out[k] = v
		}
		return out
	}
	require.Equal(t, "2099-01-01T00:00:00Z", snapshot("managed-1")["expiresAt"])
	assertClean := func() {
		t.Helper()
		harness.AssertRefreshClean(t, stack)
		for op, n := range harness.Preview(t, stack) {
			if op != "same" {
				require.Zero(t, n, op)
			}
		}
	}
	assertClean()
	args.Timeout, args.Reason, args.ExpiresAt = pulumi.String("1d"), pulumi.String("updated reason"), nil
	require.Equal(t, 1, harness.Preview(t, stack)["update"])
	harness.Up(t, stack)
	require.Equal(t, "1d", snapshot("managed-1")["timeout"])
	require.Nil(t, snapshot("managed-1")["expiresAt"])
	require.Equal(t, "updated reason", snapshot("managed-1")["reason"])

	mu.Lock()
	rows["managed-1"]["timeout"] = "90m"
	mu.Unlock()
	harness.Refresh(t, stack)
	require.Equal(t, 1, harness.Preview(t, stack)["update"])
	harness.Up(t, stack)
	require.Equal(t, "1d", snapshot("managed-1")["timeout"])
	assertClean()

	args.EndpointId = pulumi.String("endpoint-2")
	require.Equal(t, 1, harness.Preview(t, stack)["replace"])
	harness.Up(t, stack)
	require.Nil(t, snapshot("managed-1"))
	require.Equal(t, "endpoint-2", snapshot("managed-2")["endpointId"])

	mu.Lock()
	beforeImport := writes
	mu.Unlock()
	result, err := stack.ImportResources(context.Background(),
		optimport.Resources([]*optimport.ImportResource{{Type: token, Name: "existing", ID: "existing"}}),
		optimport.GenerateCode(true), optimport.Protect(false))
	require.NoError(t, err)
	require.Contains(t, result.GeneratedCode, "ServiceAccountTimeoutOverride")
	mu.Lock()
	afterImport := writes
	mu.Unlock()
	require.Equal(t, beforeImport, afterImport, "import must be read-only")
	declareImported = true
	assertClean()
	harness.Destroy(t, stack)
	require.Nil(t, snapshot("managed-2"))
	require.Nil(t, snapshot("existing"))
	require.Equal(t, unmanaged, snapshot("unmanaged"))
}
