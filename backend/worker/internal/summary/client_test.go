package summary

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"linkbook/linkprocessing"
)

func TestGenerateChatCompletion(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "POST" || r.URL.Path != "/compatible/v1/chat/completions" || r.Header.Get("Authorization") != "Bearer test-key" {
			t.Error("unexpected provider request")
		}
		var request struct {
			Model    string
			Messages []struct{ Role, Content string }
		}
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil || request.Model != "test-model" || len(request.Messages) != 2 {
			t.Errorf("unexpected request body: %+v (%v)", request, err)
			w.WriteHeader(400)
			return
		}
		if request.Messages[0].Role != "system" || request.Messages[1].Role != "user" || !strings.Contains(request.Messages[1].Content, "Le texte.") {
			t.Errorf("unexpected messages: %+v", request.Messages)
		}
		_, _ = w.Write([]byte(`{"choices":[{"finish_reason":"stop","message":{"content":"[\"Premier point.\",\"Deuxième point.\",\"Troisième point.\"]"}}]}`))
	}))
	defer server.Close()
	t.Setenv("OPENAI_BASE_URL", server.URL+"/compatible/v1/")
	t.Setenv("OPENAI_API_KEY", "test-key")
	t.Setenv("OPENAI_MODEL", "test-model")
	got, err := generate(t.Context(), linkprocessing.SummaryConfigFromEnv(), "Titre", "Le texte.")
	want := []string{"Premier point.", "Deuxième point.", "Troisième point."}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, %v", got, err)
	}
}

func TestGenerateProviderErrors(t *testing.T) {
	for _, tc := range []struct {
		name     string
		status   int
		body     string
		disabled bool
	}{
		{"bad key", 401, "", true},
		{"bad model", 400, `{"error":{"code":"model_not_found"}}`, true},
		{"bad endpoint", 404, "", true},
		{"provider failure", 503, "", false},
		{"rate limit", 429, "", false},
		{"incomplete summary", 200, `{"choices":[{"message":{"content":"[\"One point.\"]"}}]}`, false},
		{"truncated completion", 200, `{"choices":[{"finish_reason":"length","message":{"content":"[\"One.\",\"Two.\",\"Three.\"]"}}]}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			t.Setenv("OPENAI_BASE_URL", server.URL)
			t.Setenv("OPENAI_API_KEY", "test-key")
			t.Setenv("OPENAI_MODEL", "test-model")
			got, err := generate(t.Context(), linkprocessing.SummaryConfigFromEnv(), "Titre", "Le texte.")
			if got != nil || err == nil || errors.Is(err, errProviderConfig) != tc.disabled {
				t.Fatalf("got %v, %v", got, err)
			}
		})
	}
}

func TestSummaryConfigDisabled(t *testing.T) {
	t.Setenv("OPENAI_BASE_URL", "https://example.com/v1")
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("OPENAI_MODEL", "test-model")
	if linkprocessing.SummaryConfigFromEnv().Enabled() {
		t.Fatal("missing key enabled summaries")
	}
	t.Setenv("OPENAI_API_KEY", "test-key")
	t.Setenv("OPENAI_BASE_URL", "https://user@example.com/v1")
	if linkprocessing.SummaryConfigFromEnv().Enabled() {
		t.Fatal("invalid base URL enabled summaries")
	}
}
