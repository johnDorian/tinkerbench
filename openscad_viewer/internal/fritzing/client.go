package fritzing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// ErrNotFound is returned for a sketch the Fritzing workbench doesn't have.
var ErrNotFound = errors.New("Fritzing sketch not found")

// Client talks to the Fritzing workbench at BaseURL (for example http://localhost:8030).
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// New returns a client with a timeout on every request.
func New(baseURL string) *Client {
	return &Client{BaseURL: strings.TrimRight(baseURL, "/"), HTTP: &http.Client{Timeout: 30 * time.Second}}
}

// Enclosure fetches the hand-off of a sketch (project name in Fritzing).
func (c *Client) Enclosure(ctx context.Context, sketch string) (Handoff, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/api/projects/"+url.PathEscape(sketch)+"/enclosure", nil)
	if err != nil {
		return Handoff{}, err
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return Handoff{}, fmt.Errorf("Fritzing workbench: %w", err)
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return Handoff{}, ErrNotFound
	default:
		return Handoff{}, fmt.Errorf("Fritzing workbench: %s", res.Status)
	}
	var h Handoff
	if err := json.NewDecoder(io.LimitReader(res.Body, 8<<20)).Decode(&h); err != nil {
		return Handoff{}, fmt.Errorf("Fritzing workbench: bad hand-off: %w", err)
	}
	if h.Format != FormatVersion {
		return Handoff{}, fmt.Errorf("Fritzing workbench: hand-off format %d, want %d", h.Format, FormatVersion)
	}
	return h, nil
}
