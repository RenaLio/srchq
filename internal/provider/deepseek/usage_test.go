package deepseek

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestUsageSnapshotMapsBalance(t *testing.T) {
	var gotPath, gotAuth string

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotAuth = r.Header.Get("Authorization")
		io.WriteString(w, `{"is_available":true,"balance_infos":[{"currency":"CNY","total_balance":"110.00","granted_balance":"10.00","topped_up_balance":"100.00"}]}`)
	}))
	defer srv.Close()

	p := newTestProvider(srv.URL)

	snap, err := p.UsageSnapshot(context.Background())
	if err != nil {
		t.Fatalf("UsageSnapshot returned error: %v", err)
	}
	if gotPath != "/user/balance" {
		t.Errorf("path = %q, want /user/balance", gotPath)
	}
	if gotAuth != "Bearer sk_test" {
		t.Errorf("auth = %q", gotAuth)
	}
	if snap.Provider != "deepseek" || snap.PlanName != "prepaid" || snap.Unit != "CNY" {
		t.Errorf("snapshot header = %+v", snap)
	}
	if snap.Remaining == nil || *snap.Remaining != 110.0 {
		t.Errorf("remaining = %v, want 110", snap.Remaining)
	}
	if snap.Used != nil || snap.Total != nil {
		t.Errorf("used/total must be nil for a balance-only provider: %+v", snap)
	}
	if len(snap.Segments) != 2 {
		t.Fatalf("segments = %d, want 2 (granted + topped_up)", len(snap.Segments))
	}
	if snap.Segments[0].Name != "granted" || *snap.Segments[0].Balance != 10.0 {
		t.Errorf("granted segment = %+v", snap.Segments[0])
	}
	if snap.Segments[1].Name != "topped_up" || *snap.Segments[1].Balance != 100.0 {
		t.Errorf("topped_up segment = %+v", snap.Segments[1])
	}
}

func TestUsageSnapshotKeylessNote(t *testing.T) {
	p := New("") // no key

	snap, err := p.UsageSnapshot(context.Background())
	if err != nil {
		t.Fatalf("UsageSnapshot returned error: %v", err)
	}
	if snap.PlanName != "keyless" || snap.Note == "" {
		t.Errorf("snapshot = %+v, want keyless note snapshot", snap)
	}
}

func TestUsageSnapshotNotAvailableNote(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, `{"is_available":false,"balance_infos":[{"currency":"CNY","total_balance":"0.00","granted_balance":"0.00","topped_up_balance":"0.00"}]}`)
	}))
	defer srv.Close()

	p := newTestProvider(srv.URL)

	snap, err := p.UsageSnapshot(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if snap.Note == "" || !strings.Contains(snap.Note, "not available") {
		t.Errorf("note = %q, want unavailability note", snap.Note)
	}
}

func TestUsageReportsHTTPError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		io.WriteString(w, `{"error":{"message":"auth failed","code":"invalid_request_error"}}`)
	}))
	defer srv.Close()

	p := newTestProvider(srv.URL)

	_, err := p.UsageSnapshot(context.Background())
	if err == nil || !strings.Contains(err.Error(), "401") {
		t.Fatalf("err = %v, want HTTP 401", err)
	}
}
