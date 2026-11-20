//go:build integration

package worker

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"linkbook/worker/internal/safehttp"
)

type summaryArticleFetcher struct{ html []byte }

func (f summaryArticleFetcher) Fetch(_ context.Context, target string) (safehttp.Page, error) {
	html := f.html
	if target == "https://example.com/unavailable" {
		html = []byte("<html><body></body></html>")
	}
	return safehttp.Page{HTML: html, FinalURL: target}, nil
}

func TestSummaryIntegrationWorker(t *testing.T) {
	db := recoveryDB(t)
	html, err := os.ReadFile("../../../../web/tests/fixtures/article.html")
	if err != nil {
		t.Fatal(err)
	}
	entered, release := make(chan struct{}), make(chan struct{})
	var calls atomic.Int32
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch calls.Add(1) {
		case 1:
			close(entered)
			select {
			case <-release:
				w.WriteHeader(http.StatusServiceUnavailable)
			case <-r.Context().Done():
			}
		case 2:
			_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"[\"One.\",\"Two.\",\"Three.\"]"}}]}`))
		case 3:
			w.WriteHeader(http.StatusUnauthorized)
		default:
			t.Error("unexpected provider request")
			w.WriteHeader(http.StatusInternalServerError)
		}
	}))
	defer provider.Close()
	t.Setenv("OPENAI_BASE_URL", provider.URL+"/v1")
	t.Setenv("OPENAI_API_KEY", "test-key")
	t.Setenv("OPENAI_MODEL", "test-model")
	var schema, owner string
	if err := db.QueryRow(`SELECT current_schema()`).Scan(&schema); err != nil {
		t.Fatal(err)
	}
	if err := db.QueryRow(`INSERT INTO users(id,email,password_hash) VALUES(gen_random_uuid(),'summary@example.com','hash') RETURNING id`).Scan(&owner); err != nil {
		t.Fatal(err)
	}
	save := func(path string) string {
		t.Helper()
		var id string
		err := db.QueryRow(`WITH saved AS (
 INSERT INTO links(user_id,submitted_url,fetch_url,dedup_key,dedup_digest,dedup_slot)
 VALUES($1,$2,$2,$2,sha256(convert_to($2,'UTF8')),0) RETURNING id,generation,deadline_at
 ) INSERT INTO processing_jobs(link_id,generation,deadline_at)
 SELECT id,generation,deadline_at FROM saved RETURNING link_id`, owner, "https://example.com/"+path).Scan(&id)
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	article := save("article")
	dsn, err := url.Parse(os.Getenv("TEST_DATABASE_URL"))
	if err != nil {
		t.Fatal(err)
	}
	query := dsn.Query()
	query.Set("search_path", schema)
	dsn.RawQuery = query.Encode()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- RunWith(ctx, dsn.String(), summaryArticleFetcher{html}) }()
	defer func() {
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("worker did not call provider")
	}
	waitState := func(id, wantArticle, wantSummary string) []byte {
		t.Helper()
		until := time.Now().Add(10 * time.Second)
		for {
			var state, summary string
			var bullets []byte
			err := db.QueryRow(`SELECT l.state,COALESCE(s.summary_state,''),s.summary_bullets
 FROM links l LEFT JOIN snapshots s ON s.link_id=l.id WHERE l.id=$1`, id).Scan(&state, &summary, &bullets)
			if err != nil || time.Now().After(until) {
				t.Fatalf("got %s/%s, %v; want %s/%s", state, summary, err, wantArticle, wantSummary)
			}
			if state == wantArticle && summary == wantSummary {
				return bullets
			}
			time.Sleep(25 * time.Millisecond)
		}
	}
	waitState(article, "ready", "processing")
	// The archive worker remains available while the provider is blocked.
	waitState(save("unavailable"), "unavailable", "")
	close(release)
	waitState(article, "ready", "failed")
	if _, err = db.Exec(`UPDATE snapshots SET summary_state='processing',summary_attempt=summary_attempt+1 WHERE link_id=$1`, article); err != nil {
		t.Fatal(err)
	}
	raw := waitState(article, "ready", "ready")
	var bullets []string
	if err = json.Unmarshal(raw, &bullets); err != nil || !reflect.DeepEqual(bullets, []string{"One.", "Two.", "Three."}) {
		t.Fatalf("bullets %s: %v", raw, err)
	}
	waitState(save("invalid-provider"), "ready", "disabled")
	var rejected bool
	if err = db.QueryRow(`SELECT rejected FROM summary_provider_status`).Scan(&rejected); err != nil || !rejected {
		t.Fatalf("provider rejection not recorded: %v", err)
	}
}
