package adaptive

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/blang/semver"
	p "github.com/pulumi/pulumi-go-provider"
	"github.com/pulumi/pulumi-go-provider/integration"
	"github.com/pulumi/pulumi/sdk/v3/go/property"
	"github.com/stretchr/testify/require"
)

const overridePath = "/api/v1/terraform/workspace/account/timeout/overrides"

func overrideServer(t *testing.T, handler http.HandlerFunc) integration.Server {
	t.Helper()
	api := httptest.NewServer(handler)
	t.Cleanup(api.Close)
	t.Setenv("ADAPTIVE_URL", api.URL)
	t.Setenv("ADAPTIVE_SVC_TOKEN", "synthetic-token")
	provider, err := Provider()
	require.NoError(t, err)
	srv, err := integration.NewServer(context.Background(), "adaptive", semver.MustParse(Version), integration.WithProvider(provider))
	require.NoError(t, err)
	return srv
}

func overrideInputs() property.Map {
	return property.NewMap(map[string]property.Value{
		"subjectType": property.New("user"), "subjectId": property.New("subject-1"),
		"timeout": property.New("30m"), "reason": property.New("automation"),
	})
}

func TestServiceAccountTimeoutOverrideLifecycle(t *testing.T) {
	const id = "override-1"
	var row map[string]any
	srv := overrideServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "synthetic-token" {
			t.Error("missing service-token auth")
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == "POST" && r.URL.Path == overridePath, r.Method == "PUT" && r.URL.Path == overridePath+"/"+id:
			var body map[string]any
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
				w.WriteHeader(400)
				return
			}
			for _, k := range []string{"subjectType", "subjectId", "endpointId", "timeout", "expiresAt", "reason"} {
				if _, ok := body[k]; !ok {
					t.Errorf("write missing %s", k)
				}
			}
			if len(body) != 6 {
				t.Errorf("unexpected write fields: %v", body)
			}
			row = body
			row["id"] = id
			if row["expiresAt"] != nil {
				row["expiresAt"] = "2099-01-01T00:00:00.123456Z"
			}
			if r.Method == "POST" {
				w.WriteHeader(201)
			}
		case r.Method == "GET" && r.URL.Path == overridePath+"/"+id:
		case r.Method == "DELETE" && r.URL.Path == overridePath+"/"+id:
			if row != nil {
				row = nil
				w.WriteHeader(204)
				return
			}
		default:
			t.Errorf("unexpected request %s %s", r.Method, r.URL.Path)
			w.WriteHeader(500)
			return
		}
		if row == nil {
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"code":"timeout_override_not_found","error":"not found"}`))
			return
		}
		_ = json.NewEncoder(w).Encode(row)
	})
	urn := urnFor(overrideToken)
	program := overrideInputs().Set("expiresAt", property.New("2098-12-31T19:00:00.123456789-05:00")).Set("endpointId", property.New(" "))
	check, err := srv.Check(p.CheckRequest{Urn: urn, Inputs: program})
	require.NoError(t, err)
	require.Empty(t, check.Failures)
	gotID, state := create(t, srv, overrideToken, check.Inputs)
	require.Equal(t, id, gotID)
	require.Equal(t, "2099-01-01T00:00:00.123456Z", check.Inputs.Get("expiresAt").AsString())
	require.Equal(t, "2099-01-01T00:00:00.123456Z", state.Get("expiresAt").AsString())
	observed, current, changed := cycle(t, srv, overrideToken, id, check.Inputs, state)
	require.False(t, changed)
	for _, key := range []string{"subjectType", "subjectId", "endpointId"} {
		value := "different"
		if key == "subjectType" {
			value = "team"
		}
		diff, err := srv.Diff(p.DiffRequest{ID: id, Urn: urn, State: current, OldInputs: observed, Inputs: check.Inputs.Set(key, property.New(value))})
		require.NoError(t, err)
		kind := diff.DetailedDiff[key].Kind
		require.Contains(t, []p.DiffKind{p.AddReplace, p.UpdateReplace}, kind, key)
	}
	newInputs := overrideInputs().Set("timeout", property.New("1d"))
	diff, err := srv.Diff(p.DiffRequest{ID: id, Urn: urn, State: current, OldInputs: observed, Inputs: newInputs})
	require.NoError(t, err)
	require.Equal(t, p.Update, diff.DetailedDiff["timeout"].Kind)
	update, err := srv.Update(p.UpdateRequest{ID: id, Urn: urn, State: current, Inputs: newInputs})
	require.NoError(t, err)
	imported, err := srv.Read(p.ReadRequest{ID: id, Urn: urn})
	require.NoError(t, err)
	require.Equal(t, "1d", imported.Inputs.Get("timeout").AsString())
	require.True(t, imported.Inputs.Get("expiresAt").IsNull())
	_, _, changed = cycle(t, srv, overrideToken, id, newInputs, update.Properties)
	require.False(t, changed)
	require.NoError(t, srv.Delete(p.DeleteRequest{ID: id, Urn: urn, Properties: update.Properties}))
	require.NoError(t, srv.Delete(p.DeleteRequest{ID: id, Urn: urn, Properties: update.Properties}))
	gone, err := srv.Read(p.ReadRequest{ID: id, Urn: urn, Inputs: newInputs, Properties: update.Properties})
	require.NoError(t, err)
	require.Empty(t, gone.ID)
	_, err = srv.Read(p.ReadRequest{ID: id, Urn: urn})
	require.ErrorContains(t, err, id)
}

func TestServiceAccountTimeoutOverrideCheck(t *testing.T) {
	srv := overrideServer(t, func(w http.ResponseWriter, r *http.Request) {
		t.Errorf("unexpected request: %s %s", r.Method, r.URL.Path)
		w.WriteHeader(500)
	})
	urn := urnFor(overrideToken)
	for _, tc := range []struct{ key, value string }{
		{"subjectType", "group"}, {"subjectId", " "}, {"reason", " "},
		{"timeout", "9m59s"}, {"timeout", "366d"}, {"timeout", "9999999999999999999d"}, {"timeout", "1.5d"},
		{"expiresAt", "2020-01-01"}, {"expiresAt", ""},
	} {
		t.Run(tc.key+"/"+tc.value, func(t *testing.T) {
			check, err := srv.Check(p.CheckRequest{Urn: urn, Inputs: overrideInputs().Set(tc.key, property.New(tc.value))})
			require.NoError(t, err)
			require.Len(t, check.Failures, 1)
			require.Equal(t, tc.key, check.Failures[0].Property)
		})
	}
	for _, timeout := range []string{"10m", "365d", "8760h"} {
		check, err := srv.Check(p.CheckRequest{Urn: urn, Inputs: overrideInputs().Set("timeout", property.New(timeout))})
		require.NoError(t, err)
		require.Empty(t, check.Failures)
	}
	for _, key := range []string{"subjectType", "subjectId", "endpointId", "timeout", "expiresAt", "reason"} {
		check, err := srv.Check(p.CheckRequest{Urn: urn, Inputs: overrideInputs().Set(key, property.New(property.Computed).WithSecret(true))})
		require.NoError(t, err)
		require.Empty(t, check.Failures)
		require.True(t, check.Inputs.Get(key).IsComputed(), key)
		require.True(t, check.Inputs.Get(key).Secret(), key)
	}
	program := overrideInputs().Set("reason", property.New("  automation ").WithSecret(true))
	check, err := srv.Check(p.CheckRequest{Urn: urn, Inputs: program})
	require.NoError(t, err)
	require.Empty(t, check.Failures)
	require.True(t, check.Inputs.Get("reason").Secret())
	require.Equal(t, "automation", check.Inputs.Get("reason").AsString())
	_, err = srv.Create(p.CreateRequest{Urn: urn, Properties: check.Inputs, DryRun: true})
	require.NoError(t, err)
	_, err = srv.Update(p.UpdateRequest{Urn: urn, State: check.Inputs, Inputs: check.Inputs, DryRun: true})
	require.NoError(t, err)
}

func TestServiceAccountTimeoutOverrideReadRejectsUnusableResponses(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"unavailable route", 404, "404 page not found"},
		{"uncoded 404", 404, `{"error":"not found"}`},
		{"malformed coded 404", 404, `{"error":{},"code":"timeout_override_not_found"}`},
		{"forbidden", 403, `{"code":"timeout_override_not_found"}`},
		{"server error", 500, "internal server error"},
		{"malformed", 200, `{`},
		{"missing identity", 200, `{"subjectType":"user","subjectId":"subject-1","reason":"automation","timeout":"30m"}`},
		{"wrong identity", 200, `{"id":"other","subjectType":"user","subjectId":"subject-1","reason":"automation","timeout":"30m"}`},
		{"incomplete record", 200, `{"id":"override-1","subjectType":"user","subjectId":"subject-1","reason":"automation"}`},
		{"missing endpoint", 200, `{"id":"override-1","subjectType":"user","subjectId":"subject-1","reason":"automation","timeout":"30m","expiresAt":null}`},
		{"null endpoint", 200, `{"id":"override-1","subjectType":"user","subjectId":"subject-1","reason":"automation","timeout":"30m","endpointId":null,"expiresAt":null}`},
		{"missing expiry", 200, `{"id":"override-1","subjectType":"user","subjectId":"subject-1","reason":"automation","timeout":"30m","endpointId":"endpoint-1"}`},
		{"invalid expiry", 200, `{"id":"override-1","subjectType":"user","subjectId":"subject-1","reason":"automation","timeout":"30m","endpointId":"","expiresAt":"yesterday"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := overrideServer(t, func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			})
			urn := urnFor(overrideToken)
			for _, prior := range []property.Map{{}, overrideInputs()} {
				_, err := srv.Read(p.ReadRequest{ID: "override-1", Urn: urn, Inputs: prior, Properties: prior})
				require.ErrorContains(t, err, "override-1")
			}
			if tc.status != 200 {
				require.ErrorContains(t, srv.Delete(p.DeleteRequest{ID: "override-1", Urn: urn, Properties: overrideInputs()}), "override-1")
			}
		})
	}
}

func TestServiceAccountTimeoutOverrideExpiredRowCanBeImported(t *testing.T) {
	srv := overrideServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("import wrote to API: %s", r.Method)
		}
		_, _ = w.Write([]byte(`{"id":"override-1","subjectType":"user","subjectId":"subject-1","reason":"automation","timeout":"30m","endpointId":"","expiresAt":"2020-01-01T00:00:00Z"}`))
	})
	urn := urnFor(overrideToken)
	imported, err := srv.Read(p.ReadRequest{ID: "override-1", Urn: urn})
	require.NoError(t, err)
	require.Equal(t, "2020-01-01T00:00:00Z", imported.Inputs.Get("expiresAt").AsString())
	checked, err := srv.Check(p.CheckRequest{Urn: urn, Inputs: imported.Inputs})
	require.NoError(t, err)
	require.Empty(t, checked.Failures)
	_, _, changed := cycle(t, srv, overrideToken, imported.ID, checked.Inputs, imported.Properties)
	require.False(t, changed)
}

func TestServiceAccountTimeoutOverrideConflictDoesNotAdopt(t *testing.T) {
	requests := make(chan string, 3)
	srv := overrideServer(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case requests <- r.Method + " " + r.URL.Path:
		default:
			t.Error("unexpected repeated requests")
		}
		w.WriteHeader(409)
		_, _ = w.Write([]byte(`{"error":"duplicate override"}`))
	})
	resp, err := srv.Create(p.CreateRequest{Urn: urnFor(overrideToken), Properties: overrideInputs()})
	require.ErrorContains(t, err, "import it by its Adaptive override ID")
	require.Empty(t, resp.ID)
	require.Len(t, requests, 1)
	require.Equal(t, "POST "+overridePath, <-requests)
}
