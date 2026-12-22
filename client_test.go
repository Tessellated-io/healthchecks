package healthchecks

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/tessellated-io/pickaxe/log"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(req *http.Request) (*http.Response, error) {
	return f(req)
}

func newTestClient(create bool, transport roundTripFunc) HealthClient {
	hc := NewHealthClient(log.Default(), "api-key", "ping-key", create, 5*time.Minute, 90*time.Second)
	hc.(*healthClient).client.Transport = transport
	return hc
}

func TestPing(t *testing.T) {
	for _, tt := range []struct {
		name    string
		send    func(HealthClient, context.Context, string) error
		path    string
		status  int
		wantErr bool
	}{
		{"success", HealthClient.SendSuccess, "/ping-key/backup", http.StatusOK, false},
		{"failure", HealthClient.SendFailure, "/ping-key/backup/fail", http.StatusCreated, false},
		{"missing check", HealthClient.SendSuccess, "/ping-key/backup", http.StatusNotFound, true},
		{"ambiguous slug", HealthClient.SendFailure, "/ping-key/backup/fail", http.StatusConflict, true},
		{"rate limited", HealthClient.SendSuccess, "/ping-key/backup", http.StatusTooManyRequests, true},
		{"server error", HealthClient.SendFailure, "/ping-key/backup/fail", http.StatusInternalServerError, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			calls := 0
			hc := newTestClient(false, func(req *http.Request) (*http.Response, error) {
				calls++
				if req.Method != http.MethodGet || req.URL.String() != "https://hc-ping.com"+tt.path {
					t.Fatalf("unexpected ping: %s %s", req.Method, req.URL)
				}
				if req.Header.Get("X-Api-Key") != "" {
					t.Fatal("management API key sent to ping endpoint")
				}
				return &http.Response{StatusCode: tt.status, Body: http.NoBody}, nil
			})

			err := tt.send(hc, t.Context(), "backup")
			if calls != 1 {
				t.Fatalf("got %d requests, want one ping", calls)
			}
			if !tt.wantErr {
				if err != nil {
					t.Fatal(err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), strconv.Itoa(tt.status)) || !strings.Contains(err.Error(), "backup") {
				t.Fatalf("expected error with status %d and slug, got %v", tt.status, err)
			}
			if strings.Contains(err.Error(), "ping-key") {
				t.Fatal("status error exposed the ping key")
			}
		})
	}
}

func TestUpsertBeforePing(t *testing.T) {
	calls := 0
	hc := newTestClient(true, func(req *http.Request) (*http.Response, error) {
		calls++
		if calls == 2 {
			if req.Method != http.MethodGet || req.URL.String() != "https://hc-ping.com/ping-key/backup" {
				t.Fatalf("unexpected ping: %s %s", req.Method, req.URL)
			}
			return &http.Response{StatusCode: http.StatusOK, Body: http.NoBody}, nil
		}
		if req.Method != http.MethodPost || req.URL.String() != "https://healthchecks.io/api/v3/checks/" {
			t.Fatalf("unexpected upsert: %s %s", req.Method, req.URL)
		}
		defer req.Body.Close()
		if req.Header.Get("X-Api-Key") != "api-key" || req.Header.Get("Content-Type") != "application/json" {
			t.Fatal("missing or incorrect upsert headers")
		}
		var payload map[string]any
		if err := json.NewDecoder(req.Body).Decode(&payload); err != nil {
			t.Fatal(err)
		}
		if _, ok := payload["api_key"]; ok {
			t.Fatal("management API key included in JSON")
		}
		if payload["slug"] != "backup" || payload["timeout"] != float64(300) || payload["grace"] != float64(90) {
			t.Fatalf("unexpected upsert payload: %v", payload)
		}
		return &http.Response{StatusCode: http.StatusCreated, Body: http.NoBody}, nil
	})

	if err := hc.SendSuccess(t.Context(), "backup"); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("got %d requests, want an upsert followed by a ping", calls)
	}
}

func TestCancellation(t *testing.T) {
	for _, method := range []string{http.MethodPost, http.MethodGet} {
		t.Run(method, func(t *testing.T) {
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			hc := newTestClient(method == http.MethodPost, func(req *http.Request) (*http.Response, error) {
				if req.Body != nil {
					defer req.Body.Close()
				}
				if req.Method != method {
					t.Fatalf("got %s, want only %s", req.Method, method)
				}
				cancel()
				if err := req.Context().Err(); err != nil {
					return nil, err
				}
				return nil, errors.New("caller cancellation did not reach the in-flight request")
			})

			if err := hc.SendFailure(ctx, "backup"); !errors.Is(err, context.Canceled) {
				t.Fatalf("expected cancellation, got %v", err)
			}
		})
	}
}
