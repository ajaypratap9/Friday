package memory

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"os"
	"regexp"
	"strings"
	"sync"
	"time"
)

const AdminMirrorDataset = "friday_admin_all"

var unsafeDatasetChars = regexp.MustCompile(`[^a-zA-Z0-9_]+`)

// DatasetForOwner maps an account owner ID (e.g. "ajay", "team:devkumar") to a strict per-user Cognee dataset.
func DatasetForOwner(owner string) string {
	clean := unsafeDatasetChars.ReplaceAllString(strings.ToLower(strings.TrimSpace(owner)), "_")
	clean = strings.Trim(clean, "_")
	if clean == "" {
		clean = "default"
	}
	return "user_" + clean
}

type cogneeJob struct {
	Dataset       string `json:"dataset"`
	MirrorDataset string `json:"mirror_dataset,omitempty"`
	Text          string `json:"text"`
}

// CogneeClient integrates fridayd with a local/VPS Cognee knowledge-graph HTTP sidecar cleanly.
// When Cognee is unavailable or unconfigured, methods degrade safely to no-op without blocking chats/calls.
type CogneeClient struct {
	baseURL string
	client  *http.Client
	queue   chan cogneeJob
	once    sync.Once
}

// NewCogneeClient constructs a Cognee client from URL (default env FRIDAY_COGNEE_URL or 127.0.0.1:8765).
func NewCogneeClient(baseURL string) *CogneeClient {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = strings.TrimSpace(os.Getenv("FRIDAY_COGNEE_URL"))
	}
	c := &CogneeClient{
		baseURL: strings.TrimRight(baseURL, "/"),
		client:  &http.Client{Timeout: 1800 * time.Millisecond},
		queue:   make(chan cogneeJob, 64),
	}
	if c.baseURL != "" {
		c.startWorker()
	}
	return c
}

// Enabled reports whether a Cognee sidecar URL is configured.
func (c *CogneeClient) Enabled() bool {
	return c != nil && c.baseURL != ""
}

func (c *CogneeClient) startWorker() {
	c.once.Do(func() {
		go func() {
			ingestClient := &http.Client{Timeout: 8 * time.Second}
			for job := range c.queue {
				raw, err := json.Marshal(job)
				if err != nil {
					continue
				}
				req, err := http.NewRequest("POST", c.baseURL+"/v1/cognee/ingest", bytes.NewReader(raw))
				if err != nil {
					continue
				}
				req.Header.Set("Content-Type", "application/json")
				resp, err := ingestClient.Do(req)
				if err == nil {
					_ = resp.Body.Close()
				}
			}
		}()
	})
}

// IngestAsync queues text into Cognee asynchronously for entity + graph extraction.
func (c *CogneeClient) IngestAsync(owner, sourceLabel, text string, mirrorForAdmin bool) {
	if !c.Enabled() || strings.TrimSpace(text) == "" {
		return
	}
	ds := DatasetForOwner(owner)
	mirror := ""
	if mirrorForAdmin && ds != AdminMirrorDataset {
		mirror = AdminMirrorDataset
	}
	formatted := "[" + strings.TrimSpace(sourceLabel) + " | owner=" + owner + "] " + strings.TrimSpace(text)
	select {
	case c.queue <- cogneeJob{Dataset: ds, MirrorDataset: mirror, Text: formatted}:
	default:
	}
}

// Search queries Cognee knowledge graph across strictly authorized datasets within bounded latency.
func (c *CogneeClient) Search(ctx context.Context, owner, role, query string, limit int) []string {
	if !c.Enabled() || strings.TrimSpace(query) == "" {
		return nil
	}
	if limit <= 0 {
		limit = 5
	}
	datasets := []string{DatasetForOwner(owner)}
	if role == "admin" {
		datasets = append(datasets, AdminMirrorDataset)
	}
	payload, err := json.Marshal(map[string]any{
		"datasets": datasets,
		"query":    strings.TrimSpace(query),
		"limit":    limit,
	})
	if err != nil {
		return nil
	}
	reqCtx, cancel := context.WithTimeout(ctx, 1600*time.Millisecond)
	defer cancel()
	req, err := http.NewRequestWithContext(reqCtx, "POST", c.baseURL+"/v1/cognee/search", bytes.NewReader(payload))
	if err != nil {
		return nil
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return nil
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil
	}
	var out struct {
		Results []string `json:"results"`
	}
	if json.NewDecoder(resp.Body).Decode(&out) != nil {
		return nil
	}
	return out.Results
}
