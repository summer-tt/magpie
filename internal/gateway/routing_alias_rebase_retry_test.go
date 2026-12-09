package gateway

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"github.com/yetone/magpie/internal/provider"
)

// Ordinary OpenCode Go requests may retry an unavailable free model at
// Zen. A qualified request keeps the credential and endpoint of its
// selected account, so its Go refusal never reaches Zen.

type zenRetryAsk struct{ url, auth, apiKey, model string }

// zenRetryTransport terminates every opencode.ai request at a fake: Go's
// gateway answers the same "Model is unavailable" refusal the real one
// gave on 2026-11-02. Zen's free tier can refuse the user's key before
// answering with a stream saying "from zen".
type zenRetryTransport struct {
	mu        sync.Mutex
	calls     []zenRetryAsk
	refuseKey bool
}

func (f *zenRetryTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	b, _ := io.ReadAll(r.Body)
	r.Body.Close()
	r.Body = io.NopCloser(bytes.NewReader(b))
	var body struct {
		Model string `json:"model"`
	}
	_ = json.Unmarshal(b, &body)
	f.mu.Lock()
	f.calls = append(f.calls, zenRetryAsk{r.URL.Host + r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("x-api-key"), body.Model})
	f.mu.Unlock()
	if strings.HasPrefix(r.URL.Path, "/inference/go/") {
		return &http.Response{StatusCode: 400, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(goUnavailable))}, nil
	}
	if f.refuseKey && r.Header.Get("Authorization") != "Bearer "+provider.OpenCodeAnonymousKey {
		return &http.Response{StatusCode: http.StatusUnauthorized, Header: http.Header{"Content-Type": {"application/json"}},
			Body: io.NopCloser(strings.NewReader(`{"type":"error","error":{"type":"AuthError","message":"Invalid API key."}}`))}, nil
	}
	return &http.Response{StatusCode: 200, Header: http.Header{"Content-Type": {"text/event-stream"}},
		Body: io.NopCloser(strings.NewReader(streamFor(r.URL.Path, "from zen")))}, nil
}

func (f *zenRetryTransport) take() []zenRetryAsk {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := append([]zenRetryAsk(nil), f.calls...)
	f.calls = nil
	return out
}

// zenRetryServer is the OpenCode Go provider as the preset adds it
// (goFreeServer's fixture), with the free Zen model listed and Go serving
// none of its own, so Go answers "Model is unavailable" to it.
func zenRetryServer(t *testing.T, refuseKey bool) (*Server, *zenRetryTransport) {
	t.Helper()
	fresh(t)
	consoleFake(t, `{}`)
	if err := provider.Save(provider.Provider{ID: "go", Name: "OpenCode Go", Preset: "opencode-go", Key: "sk-go-users-own",
		Chat: provider.OpenCodeGoChat, Responses: provider.OpenCodeGoChat, Anthropic: provider.OpenCodeGoAnthropic,
		Models: []string{"deepseek-v4.1-flash-free"}}); err != nil {
		t.Fatal(err)
	}
	tr := &zenRetryTransport{refuseKey: refuseKey}
	s := New()
	s.client = &http.Client{Transport: tr}
	return s, tr
}

// The ordinary route tries Zen with the user's key and signs out if Zen
// refuses that credential. Zen's answer is returned in either case.
func TestRoutingAliasOrdinaryOpenCodeZenRetryStillServes(t *testing.T) {
	for _, tc := range []struct {
		name      string
		refuseKey bool
	}{
		{name: "accepts-key"},
		{name: "refuses-key", refuseKey: true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s, asked := zenRetryServer(t, tc.refuseKey)
			rec := goClaudeAsk(s, "go/deepseek-v4.1-flash-free")
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), "from zen") {
				t.Fatalf("ordinary Zen retry: %d %s", rec.Code, rec.Body)
			}
			a := asked.take()
			wantCalls := 2
			if tc.refuseKey {
				wantCalls = 3
			}
			if len(a) != wantCalls || !strings.HasPrefix(a[0].url, "opencode.ai/inference/go/") ||
				a[1].url != strings.Replace(a[0].url, "/inference/go/", "/inference/", 1) {
				t.Fatalf("ordinary retry attempts: %+v; want Go then Zen's free tier", a)
			}
			for _, call := range a {
				if call.model != "deepseek-v4.1-flash-free" {
					t.Fatalf("upstream model was not the plain base: %+v", a)
				}
			}
			if z := a[1]; z.auth != "Bearer sk-go-users-own" || z.apiKey != "" && z.apiKey != "sk-go-users-own" {
				t.Fatalf("first Zen attempt: %+v; want the user's key", z)
			}
			if tc.refuseKey {
				z := a[2]
				if z.url != a[1].url || z.auth != "Bearer "+provider.OpenCodeAnonymousKey || z.apiKey != "" && z.apiKey != provider.OpenCodeAnonymousKey {
					t.Fatalf("Zen retry after credential refusal: %+v; want the public key on the same endpoint", z)
				}
			}
		})
	}
}

// A qualified reference is bound to its account's key alone. Go's refusal
// of the free model reaches the fake with that key — the dispatch itself
// is legal — but the request is never re-asked at Zen as anonymous: the
// refusal comes back an error and Zen's tier is not called at all.
func TestRoutingAliasQualifiedOpenCodeGoRefusalDoesNotFallBackToZen(t *testing.T) {
	s, asked := zenRetryServer(t, false)
	if err := provider.SetKeyRoutingAlias("go", provider.KeyID("sk-go-users-own"), "work"); err != nil {
		t.Fatal(err)
	}
	rec := goClaudeAsk(s, "go/deepseek-v4.1-flash-free@work")
	a := asked.take()
	if len(a) != 1 || !strings.HasPrefix(a[0].url, "opencode.ai/inference/go/") {
		t.Fatalf("qualified attempts after Go's refusal: %+v; want the initial Go request only", a)
	}
	if !strings.Contains(a[0].auth+a[0].apiKey, "sk-go-users-own") || strings.Contains(a[0].auth+a[0].apiKey, "public") {
		t.Fatalf("initial qualified dispatch did not carry the bound account's key: %+v", a[0])
	}
	if a[0].model != "deepseek-v4.1-flash-free" {
		t.Fatalf("qualified upstream model was not the plain base: %+v", a[0])
	}
	if rec.Code < 400 {
		t.Errorf("qualified request was served after Go's refusal: %d %s; the anonymous Zen fallback is not the bound account", rec.Code, rec.Body)
	}
	if strings.Contains(rec.Body.String(), "from zen") {
		t.Errorf("qualified request was answered by Zen's free tier: %s", rec.Body)
	}
}
