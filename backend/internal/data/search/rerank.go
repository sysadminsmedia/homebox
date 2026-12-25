package search

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/google/uuid"
	"github.com/sysadminsmedia/homebox/backend/internal/sys/config"
	"github.com/sysadminsmedia/homebox/backend/pkgs/httputil"
)

// Cohere-compatible cross-encoder reranking. The experimental OpenRouter
// profile uses the same configured inference service with privacy routing.
type rerankClient struct {
	url, model, key string
	minScore        float64
	openRouter      bool
	client          *http.Client
}

func newRerankClient(c config.EmbeddingConf) *rerankClient {
	c = c.EffectiveRerank()
	if !c.RobustSearch() || c.RobustRerankEndpoint == "" {
		return nil
	}
	timeout := c.QueryTimeout
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	client := httputil.NewHardenedClient(c.RobustRerankEndpoint, timeout, config.IsLocalNetworkIP)
	if !c.RobustRerankAllowRemote {
		transport := client.Transport.(*http.Transport)
		dialer := &net.Dialer{Timeout: timeout, Control: httputil.RejectNonLocalNetwork(config.IsLocalNetworkIP)}
		transport.DialContext = dialer.DialContext
		transport.Proxy = func(*http.Request) (*url.URL, error) { return nil, nil }
	}
	return &rerankClient{url: c.RobustRerankEndpoint, model: c.RobustRerankModel, key: c.RobustRerankAPIKey, minScore: c.RobustRerankMinScore, openRouter: c.RobustRerankEndpoint == config.OpenRouterRerankEndpoint, client: client}
}

const rerankWindow = 40

type rerankProviderPrivacy struct {
	DataCollection string `json:"data_collection"`
	ZDR            bool   `json:"zdr"`
}

type rerankRequest struct {
	Model     string                 `json:"model"`
	Query     string                 `json:"query"`
	Documents []string               `json:"documents"`
	TopN      int                    `json:"top_n"`
	Provider  *rerankProviderPrivacy `json:"provider,omitempty"`
}

func (c *rerankClient) rank(ctx context.Context, query string, ids []uuid.UUID, docs map[uuid.UUID]experimentalDoc) ([]uuid.UUID, error) {
	query = boundedText(query, 2048)
	if query == "" {
		return ids, nil
	}
	n := min(rerankWindow, len(ids))
	documents := make([]string, n)
	for j, id := range ids[:n] {
		documents[j] = boundedText(docs[id].rich(), 4096)
	}
	request := rerankRequest{Model: c.model, Query: query, Documents: documents, TopN: n}
	if c.openRouter {
		request.Provider = &rerankProviderPrivacy{DataCollection: "deny", ZDR: true}
	}
	body, err := json.Marshal(request)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.url, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	if c.key != "" {
		req.Header.Set("Authorization", "Bearer "+c.key)
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("reranker response status %d", resp.StatusCode)
	}
	const maxResponse = 128 << 10
	payload, err := io.ReadAll(io.LimitReader(resp.Body, maxResponse+1))
	if err != nil || len(payload) > maxResponse {
		return nil, fmt.Errorf("invalid reranker response size")
	}
	var result struct {
		Results []struct {
			Index *int     `json:"index"`
			Score *float64 `json:"relevance_score"`
		} `json:"results"`
	}
	if err = json.Unmarshal(payload, &result); err != nil || len(result.Results) != n {
		return nil, fmt.Errorf("incomplete reranker response")
	}
	seen := map[int]bool{}
	scores := make([]rankedScore, 0, n)
	for _, r := range result.Results {
		if r.Index == nil || r.Score == nil || *r.Index < 0 || *r.Index >= n || seen[*r.Index] || math.IsNaN(*r.Score) || math.IsInf(*r.Score, 0) || *r.Score < 0 || *r.Score > 1 {
			return nil, fmt.Errorf("invalid reranker result")
		}
		j := *r.Index
		seen[j] = true
		if *r.Score >= c.minScore {
			// Retain a small deterministic retrieval prior for near ties.
			scores = append(scores, rankedScore{ids[j], .9*(*r.Score) + .1/(1+float64(j)/10)})
		}
	}
	ranked := descending(scores)
	// With calibrated rejection, only return candidates the cross-encoder
	// actually evaluated; otherwise retain the tail in first-stage order.
	if c.minScore == 0 {
		ranked = append(ranked, ids[n:]...)
	}
	return ranked, nil
}
