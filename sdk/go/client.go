// Package ledger is a synchronous HTTP client for the Ledger & Control Plane
// API. Standard library only.
//
// Requests are sent directly and failures are returned as errors (an *APIError
// for non-2xx HTTP responses, or the underlying transport error), so callers
// such as an Execution Worker can enforce fail-closed order recording and
// durable fill retry/dead-letter handling.
package ledger

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	defaultTimeout    = 5 * time.Second
	maxResponseBytes  = 4 << 20
	maxErrorBodyChars = 512
)

// APIError is a non-2xx HTTP response from the ledger API.
type APIError struct {
	StatusCode int
	Body       string
}

func (e *APIError) Error() string {
	if e.Body == "" {
		return fmt.Sprintf("ledger api: status %d", e.StatusCode)
	}
	return fmt.Sprintf("ledger api: status %d: %s", e.StatusCode, e.Body)
}

// Config configures a Client. BaseURL is required.
type Config struct {
	// BaseURL is the ledger service root, e.g. "http://ledger:8000".
	BaseURL string
	// Timeout is the per-request timeout (default 5s).
	Timeout time.Duration
	// HTTPClient optionally overrides the HTTP client; the per-request
	// timeout still applies via context.
	HTTPClient *http.Client
}

// Client is a synchronous client for the ledger API.
type Client struct {
	baseURL    string
	timeout    time.Duration
	httpClient *http.Client
}

// NewClient builds a Client. It returns an error when BaseURL is empty.
func NewClient(cfg Config) (*Client, error) {
	baseURL := strings.TrimRight(strings.TrimSpace(cfg.BaseURL), "/")
	if baseURL == "" {
		return nil, errors.New("ledger sdk: base_url is required")
	}
	timeout := cfg.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	httpClient := cfg.HTTPClient
	if httpClient == nil {
		httpClient = &http.Client{}
	}
	return &Client{baseURL: baseURL, timeout: timeout, httpClient: httpClient}, nil
}

// NewClientFromEnv builds a Client from LEDGER_URL and LEDGER_TIMEOUT.
// LEDGER_TIMEOUT accepts Go duration syntax ("2s", "500ms") or plain seconds
// ("2.5"); an empty value uses the default 5s.
func NewClientFromEnv() (*Client, error) {
	timeout := defaultTimeout
	if raw := strings.TrimSpace(os.Getenv("LEDGER_TIMEOUT")); raw != "" {
		d, err := parseTimeout(raw)
		if err != nil {
			return nil, fmt.Errorf("LEDGER_TIMEOUT: %w", err)
		}
		timeout = d
	}
	return NewClient(Config{BaseURL: os.Getenv("LEDGER_URL"), Timeout: timeout})
}

func parseTimeout(raw string) (time.Duration, error) {
	if d, err := time.ParseDuration(raw); err == nil {
		if d <= 0 {
			return 0, errors.New("must be positive")
		}
		return d, nil
	}
	seconds, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, fmt.Errorf("invalid timeout %q", raw)
	}
	if seconds <= 0 {
		return 0, errors.New("must be positive")
	}
	return time.Duration(seconds * float64(time.Second)), nil
}

// RecordOrder records or updates order state (POST /ledger/orders).
func (c *Client) RecordOrder(ctx context.Context, req OrderRequest) (*Order, error) {
	var out Order
	if err := c.doJSON(ctx, http.MethodPost, "/ledger/orders", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RecordFill appends a fill (POST /ledger/fills), idempotent on exec_id.
func (c *Client) RecordFill(ctx context.Context, req FillRequest) (*Fill, error) {
	var out Fill
	if err := c.doJSON(ctx, http.MethodPost, "/ledger/fills", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// SyncPositions replaces the full position snapshot for one account
// (POST /ledger/positions/sync).
func (c *Client) SyncPositions(ctx context.Context, accountID string, positions []PositionInput) (*PositionSyncResult, error) {
	if strings.TrimSpace(accountID) == "" {
		return nil, errors.New("ledger sdk: account_id is required")
	}
	if positions == nil {
		positions = []PositionInput{}
	}
	body := struct {
		AccountID string          `json:"account_id"`
		Positions []PositionInput `json:"positions"`
	}{AccountID: accountID, Positions: positions}
	var out PositionSyncResult
	if err := c.doJSON(ctx, http.MethodPost, "/ledger/positions/sync", body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RecordSnapshot appends an account snapshot (POST /ledger/snapshots).
func (c *Client) RecordSnapshot(ctx context.Context, req SnapshotRequest) (*Snapshot, error) {
	var out Snapshot
	if err := c.doJSON(ctx, http.MethodPost, "/ledger/snapshots", req, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// Health checks GET /health.
func (c *Client) Health(ctx context.Context) (*Health, error) {
	var out Health
	if err := c.doJSON(ctx, http.MethodGet, "/health", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// PortfolioSummary fetches GET /ledger/portfolio/summary.
func (c *Client) PortfolioSummary(ctx context.Context) (*PortfolioSummary, error) {
	var out PortfolioSummary
	if err := c.doJSON(ctx, http.MethodGet, "/ledger/portfolio/summary", nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// AccountDetail fetches GET /ledger/accounts/{id}/detail.
func (c *Client) AccountDetail(ctx context.Context, accountID string) (*AccountDetail, error) {
	if strings.TrimSpace(accountID) == "" {
		return nil, errors.New("ledger sdk: account_id is required")
	}
	path := "/ledger/accounts/" + url.PathEscape(accountID) + "/detail"
	var out AccountDetail
	if err := c.doJSON(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) doJSON(ctx context.Context, method, path string, body, out any) error {
	reqCtx, cancel := context.WithTimeout(ctx, c.timeout)
	defer cancel()

	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("ledger sdk: encode request: %w", err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(reqCtx, method, c.baseURL+path, reader)
	if err != nil {
		return fmt.Errorf("ledger sdk: build request: %w", err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxResponseBytes))
	if err != nil {
		return fmt.Errorf("ledger sdk: read response: %w", err)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return &APIError{
			StatusCode: resp.StatusCode,
			Body:       truncate(strings.TrimSpace(string(data)), maxErrorBodyChars),
		}
	}
	if out != nil {
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("ledger sdk: decode response: %w", err)
		}
	}
	return nil
}

// truncate returns at most max bytes of s without splitting a UTF-8 rune,
// followed by "...".
func truncate(s string, max int) string {
	if len(s) <= max {
		return s
	}
	cut := max
	for cut > 0 && !utf8.RuneStart(s[cut]) {
		cut--
	}
	return s[:cut] + "..."
}
