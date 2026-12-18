package main

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// testGraph serves handler under /beta and returns a client pointed at it.
func testGraph(t *testing.T, handler http.HandlerFunc) (*GraphClient, *httptest.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	return &GraphClient{http: srv.Client(), token: "test-token", base: srv.URL + "/beta"}, srv
}

func TestListAllFollowsNextLink(t *testing.T) {
	var srvURL string
	g, srv := testGraph(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("missing bearer token")
		}
		switch r.URL.Path {
		case "/beta/things":
			fmt.Fprintf(w, `{"value":[{"id":"1"},{"id":"2"}],"@odata.nextLink":"%s/beta/things/page2"}`, srvURL)
		case "/beta/things/page2":
			fmt.Fprint(w, `{"value":[{"id":"3"}]}`)
		default:
			http.NotFound(w, r)
		}
	})
	srvURL = srv.URL
	items, err := g.ListAll(t.Context(), "/things")
	if err != nil || len(items) != 3 {
		t.Fatalf("got %d items, err %v", len(items), err)
	}
}

func TestForeignNextLinkGetsNoToken(t *testing.T) {
	var foreignHits atomic.Int32
	foreign := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { foreignHits.Add(1) }))
	t.Cleanup(foreign.Close)
	g, _ := testGraph(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprintf(w, `{"value":[{"id":"1"}],"@odata.nextLink":"%s/beta/steal"}`, foreign.URL)
	})
	if _, err := g.ListAll(t.Context(), "/things"); err == nil || !strings.Contains(err.Error(), "refusing a request outside") {
		t.Fatalf("a nextLink to another host was not refused: %v", err)
	}
	if foreignHits.Load() != 0 {
		t.Fatal("the foreign host was contacted")
	}
}

func TestRetriesThrottledRequests(t *testing.T) {
	var calls atomic.Int32
	g, _ := testGraph(t, func(w http.ResponseWriter, r *http.Request) {
		if calls.Add(1) == 1 {
			w.Header().Set("Retry-After", "0")
			w.WriteHeader(http.StatusTooManyRequests)
			return
		}
		fmt.Fprint(w, `{"value":[{"id":"1"}]}`)
	})
	items, err := g.ListAll(t.Context(), "/things")
	if err != nil || len(items) != 1 || calls.Load() != 2 {
		t.Fatalf("items %d, calls %d, err %v", len(items), calls.Load(), err)
	}
}

func TestRetryBackoffStopsOnCancel(t *testing.T) {
	g, _ := testGraph(t, func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Retry-After", "30")
		w.WriteHeader(http.StatusServiceUnavailable)
	})
	ctx, cancel := context.WithTimeout(t.Context(), 200*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := g.ListAll(ctx, "/things")
	if !errors.Is(err, context.DeadlineExceeded) || time.Since(start) > 5*time.Second {
		t.Fatalf("back-off did not stop on cancel: %v after %s", err, time.Since(start))
	}
}

func TestGraphErrorsKeepTheStatus(t *testing.T) {
	g, _ := testGraph(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `{"error":{"code":"Forbidden","message":"{\"_version\": 3}"}}`)
	})
	_, err := g.ListAll(t.Context(), "/things")
	var ge *GraphError
	if !errors.As(err, &ge) || ge.Status != 403 || ge.Message != "Forbidden" {
		t.Fatalf("got %v", err)
	}
	if hint := PermissionHint(ResourceType{ListPath: "/deviceManagement/roleScopeTags"}, err); !strings.HasPrefix(hint, "403") || !strings.Contains(hint, "DeviceManagementRBAC.Read.All") {
		t.Fatalf("hint %q", hint)
	}
}

func TestDiscoverSkipsUnsupportedSubtypes(t *testing.T) {
	g, _ := testGraph(t, func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"value":[
			{"id":"a_Windows10EnrollmentCompletionPageConfiguration","displayName":"ESP","@odata.type":"#microsoft.graph.windows10EnrollmentCompletionPageConfiguration"},
			{"id":"b_WindowsRestore","displayName":"All users and all devices","@odata.type":"#microsoft.graph.windowsRestoreDeviceEnrollmentConfiguration"}]}`)
	})
	types := SelectTypes(false, map[string]bool{"device_enrollment_configuration": true})
	objects, results := Discover(t.Context(), g, types, func(int, int, string) {})
	if len(objects) != 1 || objects[0].GraphID != "a_Windows10EnrollmentCompletionPageConfiguration" {
		t.Fatalf("objects %+v", objects)
	}
	if len(results) != 1 || len(results[0].Skipped) != 1 || results[0].Skipped[0].ID != "b_WindowsRestore" {
		t.Fatalf("results %+v", results)
	}
}
