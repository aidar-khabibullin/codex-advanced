//go:build integration

package httpapi

import (
	"reflect"
	"strings"
	"testing"

	"linkbook/api/internal/link"
	"linkbook/linkprocessing"
)

func TestSummaryIntegrationIndependentFromArchive(t *testing.T) {
	t.Setenv("OPENAI_BASE_URL", "https://example.com/v1")
	t.Setenv("OPENAI_API_KEY", "test-key")
	t.Setenv("OPENAI_MODEL", "test-model")
	f := newRegistrationFixture(t)
	owner, _ := librarySession(t, f)
	other, _ := librarySession(t, f)
	origin := "http://localhost:3000"
	config := linkprocessing.SummaryConfigFromEnv()
	doc := linkprocessing.Document{SchemaVersion: 1, Blocks: []linkprocessing.Block{{Kind: "paragraph", Text: "Archived text."}}}
	publish := func(url string, result linkprocessing.Result) string {
		t.Helper()
		card := decodeLibrary[libraryResult](t, libraryPost(f, owner, url), 201).Link
		job, err := linkprocessing.Claim(t.Context(), f.db)
		if err != nil || job == nil || job.LinkID != card.ID {
			t.Fatalf("claim: %v %v", job, err)
		}
		if ok, err := linkprocessing.Publish(t.Context(), f.db, *job, result); !ok || err != nil {
			t.Fatalf("publish: %v %v", ok, err)
		}
		return "/api/links/" + card.ID
	}
	legacy := publish("https://example.com/legacy", linkprocessing.Result{Document: &doc})
	failed := publish("https://example.com/failed", linkprocessing.Result{Reason: "article_unavailable", SummaryConfigID: config.ID()})
	path := publish("https://example.com/article", linkprocessing.Result{Document: &doc, SummaryConfigID: config.ID()})
	readCard := func(path string) link.Card {
		t.Helper()
		return decodeLibrary[link.Card](t, libraryRequest(f, "GET", path, owner, "", ""), 200)
	}
	readDoc := func() link.DocumentResponse {
		t.Helper()
		return decodeLibrary[link.DocumentResponse](t, libraryRequest(f, "GET", path+"/document", owner, "", ""), 200)
	}
	if readCard(legacy).Summary != nil || readCard(failed).Summary != nil {
		t.Fatal("ineligible archive has summary")
	}
	card, article := readCard(path), readDoc()
	if !card.CanRead || card.Summary == nil || card.Summary.State != "processing" || !reflect.DeepEqual(card.Summary, article.Summary) || !reflect.DeepEqual(doc, article.Document) {
		t.Fatalf("queued archive: %+v %+v", card, article)
	}
	page := decodeLibrary[link.Page](t, libraryRequest(f, "GET", "/api/links/statuses", owner, "", ""), 200)
	if len(page.Links) != 1 || page.Links[0].ID != card.ID {
		t.Fatalf("active summaries: %+v", page)
	}

	patchState := func(state string, bullets any) {
		t.Helper()
		if _, err := f.db.Exec(`UPDATE snapshots SET summary_state=$2,summary_bullets=$3 WHERE link_id=$1`, card.ID, state, bullets); err != nil {
			t.Fatal(err)
		}
	}
	patchState("failed", nil)
	if article := readDoc(); article.Summary == nil || article.Summary.State != "failed" {
		t.Fatalf("failed summary: %+v", article)
	}
	retry := func(path, token, requestedOrigin string) int {
		return libraryRequest(f, "POST", path+"/summary/retry", token, `{"attempt":1}`, requestedOrigin).Code
	}
	if retry(path, other, origin) != 404 || retry(path, owner, "https://elsewhere.example") != 403 || retry(legacy, owner, origin) != 409 {
		t.Fatal("invalid retry accepted")
	}
	if retry(path, owner, origin) != 200 || retry(path, owner, origin) != 200 {
		t.Fatal("retry failed or lost idempotency")
	}
	if summary := readCard(path).Summary; summary == nil || summary.State != "processing" || summary.Attempt != 2 {
		t.Fatalf("retried summary: %+v", summary)
	}
	patchState("ready", `["One.","Two.","Three."]`)
	if summary := readCard(path).Summary; summary == nil || len(summary.Bullets) != 3 || !reflect.DeepEqual(summary, readDoc().Summary) {
		t.Fatalf("ready summary: %+v", summary)
	}
	if _, err := f.db.Exec(`INSERT INTO summary_provider_status VALUES($1,true,clock_timestamp())`, config.ID()); err != nil {
		t.Fatal(err)
	}
	if readCard(path).Summary != nil || readDoc().Summary != nil {
		t.Fatal("cached summary exposed under rejected provider configuration")
	}
	if _, err := f.db.Exec(`DELETE FROM summary_provider_status WHERE config_id=$1`, config.ID()); err != nil {
		t.Fatal(err)
	}
	patchState("disabled", nil)
	if readCard(path).Summary != nil || readDoc().Summary != nil || retry(path, owner, origin) != 409 {
		t.Fatal("rejected provider configuration was exposed")
	}
	patchState("ready", `["One.","Two.","Three."]`)
	t.Setenv("OPENAI_API_KEY", "")
	f.handler = NewHandler(f.db)
	raw := libraryRequest(f, "GET", path, owner, "", "")
	if raw.Code != 200 || strings.Contains(raw.Body.String(), `"summary"`) || readDoc().Summary != nil || retry(path, owner, origin) != 409 {
		t.Fatal("summary exposed while disabled")
	}
}
