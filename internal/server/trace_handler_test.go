package server

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestTraceEndpointsRespectAccessToken(t *testing.T) {
	ts, _ := setupTestServer(t, "trace-secret")

	resp, err := ts.Client().Get(ts.URL + "/api/traces")
	if err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("GET /api/traces without token = %d, want 401", resp.StatusCode)
	}
	resp.Body.Close()

	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/traces", nil)
	req.Header.Set("Authorization", "Bearer trace-secret")
	resp, err = ts.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET /api/traces with token = %d, want 200", resp.StatusCode)
	}
	var env struct {
		Data struct {
			Traces []any `json:"traces"`
			Total  int   `json:"total"`
		} `json:"data"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatal(err)
	}
	if env.Data.Total != 0 || env.Data.Traces == nil {
		t.Fatalf("unexpected empty trace list payload: %+v", env.Data)
	}
}
