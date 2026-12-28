package upstream

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestListModelsOpenAI(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("Authorization") != "Bearer key" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"b"},{"id":"a"},{"id":"a"}]}`))
	}))
	defer srv.Close()
	got, err := ListModels(t.Context(), srv.Client(), &Upstream{
		Name: "u", BaseURL: srv.URL, APIKey: "key", Kind: KindOpenAI})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "a,b" {
		t.Errorf("got %v", got)
	}
}

func TestListModelsAnthropicAndGemini(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/models":
			if r.Header.Get("x-api-key") != "key" || r.Header.Get("anthropic-version") == "" {
				http.Error(w, "bad auth", http.StatusUnauthorized)
				return
			}
			if r.URL.Query().Get("after_id") == "" {
				_, _ = w.Write([]byte(`{"data":[{"id":"claude-a"}],"has_more":true,"last_id":"claude-a"}`))
			} else {
				_, _ = w.Write([]byte(`{"data":[{"id":"claude-b"}],"has_more":false}`))
			}
		case "/models":
			if r.Header.Get("x-goog-api-key") != "key" {
				http.Error(w, "bad auth", http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"models":[{"name":"models/gemini-b"},{"name":"gemini-a"}]}`))
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	got, err := ListModels(t.Context(), srv.Client(), &Upstream{
		Name: "anthropic", BaseURL: srv.URL, APIKey: "key", Kind: KindAnthropic})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "claude-a,claude-b" {
		t.Errorf("anthropic got %v", got)
	}

	got, err = ListModels(t.Context(), srv.Client(), &Upstream{
		Name: "gemini", BaseURL: srv.URL, APIKey: "key", Kind: KindGemini})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "gemini-a,gemini-b" {
		t.Errorf("gemini got %v", got)
	}
}

func TestListModelsCloudflare(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/ai/models/search" || r.Header.Get("Authorization") != "Bearer key" {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		_, _ = w.Write([]byte(`{"result":[{"name":"@cf/a"},{"name":"@cf/b"}],"result_info":{"total_pages":1}}`))
	}))
	defer srv.Close()
	got, err := ListModels(t.Context(), srv.Client(), &Upstream{
		Name: "cf", BaseURL: srv.URL, APIKey: "key", Kind: KindCloudflare})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(got, ",") != "@cf/a,@cf/b" {
		t.Errorf("got %v", got)
	}
}

func TestListModelsError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":"nope"}`, http.StatusUnauthorized)
	}))
	defer srv.Close()
	_, err := ListModels(t.Context(), srv.Client(), &Upstream{
		Name: "u", BaseURL: srv.URL, APIKey: "key", Kind: KindOpenAI})
	if err == nil || !strings.Contains(err.Error(), "HTTP 401") {
		t.Fatalf("expected HTTP 401 error, got %v", err)
	}
}
