package memory

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"
)

func TestCogneeClientDatasetIsolationAndRoundTrip(t *testing.T) {
	var mu sync.Mutex
	var ingested []cogneeJob
	var searchedDatasets [][]string

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/cognee/ingest":
			var job cogneeJob
			_ = json.NewDecoder(r.Body).Decode(&job)
			mu.Lock()
			ingested = append(ingested, job)
			mu.Unlock()
			w.WriteHeader(http.StatusOK)
		case "/v1/cognee/search":
			var body struct {
				Datasets []string `json:"datasets"`
				Query    string   `json:"query"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			mu.Lock()
			searchedDatasets = append(searchedDatasets, body.Datasets)
			mu.Unlock()
			_ = json.NewEncoder(w).Encode(map[string]any{
				"results": []string{"Dev Kumar said bike keys are on the hall table."},
			})
		}
	}))
	defer ts.Close()

	c := NewCogneeClient(ts.URL)
	c.IngestAsync("team:devkumar", "Voice Call", "Bike keys are on hall table", true)
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		mu.Lock()
		n := len(ingested)
		mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(15 * time.Millisecond)
	}
	mu.Lock()
	if len(ingested) != 1 || ingested[0].Dataset != "user_team_devkumar" || ingested[0].MirrorDataset != AdminMirrorDataset {
		t.Fatalf("unexpected ingested job: %+v", ingested)
	}
	mu.Unlock()

	// Admin searches both own dataset and friday_admin_all; teammate searches strictly own dataset.
	admHits := c.Search(context.Background(), "ajay", "admin", "bike keys", 4)
	if len(admHits) != 1 {
		t.Fatalf("expected 1 hit for admin, got %v", admHits)
	}
	tmHits := c.Search(context.Background(), "team:devkumar", "teammate", "bike keys", 4)
	if len(tmHits) != 1 {
		t.Fatalf("expected 1 hit for teammate, got %v", tmHits)
	}

	mu.Lock()
	defer mu.Unlock()
	if len(searchedDatasets[0]) != 2 || searchedDatasets[0][0] != "user_ajay" || searchedDatasets[0][1] != AdminMirrorDataset {
		t.Fatalf("admin datasets wrong: %v", searchedDatasets[0])
	}
	if len(searchedDatasets[1]) != 1 || searchedDatasets[1][0] != "user_team_devkumar" {
		t.Fatalf("teammate must only search own dataset: %v", searchedDatasets[1])
	}
}
