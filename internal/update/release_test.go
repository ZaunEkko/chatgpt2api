package update

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

type fixtureTransport func(*http.Request) (*http.Response, error)

func (f fixtureTransport) RoundTrip(req *http.Request) (*http.Response, error) { return f(req) }

func TestReleaseSelectionAndIntegrity(t *testing.T) {
	ctx := context.Background()
	m := New(t.TempDir(), "1.0.0")
	const original = "test release binary"
	data := original
	size := len(original)
	m.Client.Transport = fixtureTransport(func(req *http.Request) (*http.Response, error) {
		if req.Header.Get("Authorization") != "" || req.Method != "GET" {
			t.Fatal("expected public GET")
		}
		var body string
		switch req.URL.String() {
		case repositoryURL + "?per_page=50":
			body = fmt.Sprintf(`[
                {"tag_name":"v3.0.0","draft":true},
                {"tag_name":"v2.1.0-beta.1","prerelease":true},
                {"tag_name":"v2.0.0","assets":[{"id":42,"name":"%s","size":%d,"digest":"sha256:%x"}]},
                {"tag_name":"v1.2.0"}
            ]`, assetName(), size, sha256.Sum256([]byte(original)))
		case repositoryURL + "/assets/42":
			if req.Header.Get("Accept") != "application/octet-stream" {
				t.Fatal("expected binary")
			}
			body = data
		default:
			t.Fatalf("unexpected URL %s", req.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	r, err := m.Latest(ctx, true)
	if err != nil || r.Version != "2.0.0" || !m.Available(r) {
		t.Fatalf("stable selection: %#v %v", r, err)
	}
	m.Current = "2.0.0-beta.1"
	beta, err := m.Latest(ctx, true)
	if err != nil || beta.Version != "2.1.0-beta.1" || m.Available(beta) {
		t.Fatal("missing platform should disable download")
	}
	m.Current = "1.0.0"
	if _, err = m.Stage(ctx, "1.2.0"); err == nil {
		t.Fatal("accepted stale version")
	}
	size++
	if _, err = m.Stage(ctx, r.Version); err == nil {
		t.Fatal("accepted mismatched size")
	}
	size--
	data = strings.ToUpper(data)
	if _, err = m.Stage(ctx, r.Version); err == nil || m.Pending() != "" {
		t.Fatal("accepted mismatched SHA")
	}
	data = original
	if _, err = m.Stage(ctx, r.Version); err != nil || m.Pending() != r.Version {
		t.Fatal("could not stage", err)
	}
	if err = os.WriteFile(m.binary(r), []byte("modified"), 0700); err != nil {
		t.Fatal(err)
	}
	if m.ReserveRestart(r.Version) == nil || m.Pending() != "" {
		t.Fatal("accepted modified binary")
	}
	if _, err = m.Stage(ctx, r.Version); err != nil {
		t.Fatal(err)
	}
	if m.ReserveRestart("1.0.0") == nil || m.ReserveRestart(r.Version) != nil || m.ReserveRestart(r.Version) == nil {
		t.Fatal("restart lock")
	}
	if _, err = m.Stage(ctx, r.Version); err == nil {
		t.Fatal("download while restarting")
	}
}

func TestReleaseChecksReuseResultsAndRespectLimit(t *testing.T) {
	m := New(t.TempDir(), "1.0.0")
	calls := 0
	m.Client.Transport = fixtureTransport(func(req *http.Request) (*http.Response, error) {
		calls++
		resp := &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(strings.NewReader("[]"))}
		if calls > 1 {
			resp.StatusCode = 403
			resp.Header.Set("X-RateLimit-Remaining", "0")
		}
		return resp, nil
	})
	for range 2 {
		if _, err := m.Latest(t.Context(), false); err != nil {
			t.Fatal(err)
		}
	}
	if calls != 1 {
		t.Fatal("automatic checks not cached")
	}
	for range 2 {
		if _, err := m.Latest(t.Context(), true); err == nil {
			t.Fatal("expected rate limit")
		} else if until := RetryAt(err); until.IsZero() || !until.Equal(m.retryAt) {
			t.Fatal("reported retry deadline differs from the limit")
		}
	}
	if calls != 2 {
		t.Fatal("retried during rate limit")
	}
}
