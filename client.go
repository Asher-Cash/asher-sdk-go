package asher

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"math/rand"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const (
	// defaultBaseURL is the production Asher API host.
	defaultBaseURL = "https://api.asher.cash"
	// apiVersionPath is prefixed onto every request path.
	apiVersionPath = "/v1"
	// defaultMaxRetries is the number of retries attempted after the initial
	// request fails with a retryable error (3 attempts total by default).
	defaultMaxRetries = 2
	// defaultTimeout is the per-request HTTP client timeout.
	defaultTimeout = 30 * time.Second

	minBackoff = 500 * time.Millisecond
	maxBackoff = 8 * time.Second
)

// Client is an Asher API client. Construct one with NewClient. A Client is
// safe for concurrent use by multiple goroutines.
type Client struct {
	secretKey  string
	baseURL    string
	httpClient *http.Client
	maxRetries int

	// PaymentLinks provides access to the payment-links resource.
	PaymentLinks *PaymentLinksService
	// Invoices provides access to the invoices resource.
	Invoices *InvoicesService
	// Transactions provides access to the (read-only) transactions resource.
	Transactions *TransactionsService
	// Customers provides access to the customers resource.
	Customers *CustomersService
}

// ClientOption configures a Client. Pass zero or more to NewClient.
type ClientOption func(*Client)

// WithBaseURL overrides the API base URL (default "https://api.asher.cash").
// Useful for testing against a local or staging server.
func WithBaseURL(baseURL string) ClientOption {
	return func(c *Client) {
		if baseURL != "" {
			c.baseURL = strings.TrimRight(baseURL, "/")
		}
	}
}

// WithMaxRetries sets the maximum number of retries for retryable failures
// (network errors, 429, and 5xx responses). Default is 2 (3 attempts total).
// A value of 0 disables retries.
func WithMaxRetries(n int) ClientOption {
	return func(c *Client) {
		if n >= 0 {
			c.maxRetries = n
		}
	}
}

// WithHTTPClient sets a custom *http.Client, e.g. to configure a custom
// transport, proxy, or TLS settings. If you also call WithTimeout, apply it
// before WithHTTPClient or it will be overwritten by the custom client's own
// timeout.
func WithHTTPClient(hc *http.Client) ClientOption {
	return func(c *Client) {
		if hc != nil {
			c.httpClient = hc
		}
	}
}

// WithTimeout sets the HTTP client's request timeout (default 30s). If used
// together with WithHTTPClient, apply WithTimeout first, since WithHTTPClient
// replaces the client wholesale.
func WithTimeout(d time.Duration) ClientOption {
	return func(c *Client) {
		if d > 0 {
			c.httpClient.Timeout = d
		}
	}
}

// NewClient creates a new Asher API client authenticated with secretKey (an
// "sk_test_..." or "sk_live_..." API key from the Asher dashboard).
//
//	client := asher.NewClient("sk_test_...")
//	client := asher.NewClient("sk_test_...", asher.WithMaxRetries(5))
func NewClient(secretKey string, opts ...ClientOption) *Client {
	c := &Client{
		secretKey:  secretKey,
		baseURL:    defaultBaseURL,
		httpClient: &http.Client{Timeout: defaultTimeout},
		maxRetries: defaultMaxRetries,
	}
	for _, opt := range opts {
		opt(c)
	}

	c.PaymentLinks = &PaymentLinksService{client: c}
	c.Invoices = &InvoicesService{client: c}
	c.Transactions = &TransactionsService{client: c}
	c.Customers = &CustomersService{client: c}

	return c
}

// call performs an HTTP request against the API and returns the raw response
// body and headers on success (any 2xx status). On a non-2xx status it
// returns a typed error from errors.go. On a network-level failure (after
// exhausting retries) it returns a *ConnectionError.
//
// If method is POST, idempotencyKey is sent as the Idempotency-Key header,
// auto-generating a UUID v4 if idempotencyKey is empty.
func (c *Client) call(ctx context.Context, method, path string, query url.Values, body interface{}, idempotencyKey string) ([]byte, http.Header, error) {
	var bodyBytes []byte
	if body != nil {
		var err error
		bodyBytes, err = json.Marshal(body)
		if err != nil {
			return nil, nil, fmt.Errorf("asher: encoding request body: %w", err)
		}
	}

	if method == http.MethodPost && idempotencyKey == "" {
		idempotencyKey = newUUIDv4()
	}

	reqURL := c.baseURL + apiVersionPath + path
	if len(query) > 0 {
		reqURL += "?" + query.Encode()
	}

	var lastErr error
	for attempt := 0; attempt <= c.maxRetries; attempt++ {
		var reader io.Reader
		if bodyBytes != nil {
			reader = bytes.NewReader(bodyBytes)
		}

		req, err := http.NewRequestWithContext(ctx, method, reqURL, reader)
		if err != nil {
			return nil, nil, fmt.Errorf("asher: building request: %w", err)
		}
		req.Header.Set("Authorization", "Bearer "+c.secretKey)
		req.Header.Set("Accept", "application/json")
		if bodyBytes != nil {
			req.Header.Set("Content-Type", "application/json")
		}
		if method == http.MethodPost && idempotencyKey != "" {
			req.Header.Set("Idempotency-Key", idempotencyKey)
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			connErr := &ConnectionError{Message: err.Error(), Err: err}
			lastErr = connErr
			if ctx.Err() != nil || attempt >= c.maxRetries {
				return nil, nil, connErr
			}
			c.sleepBeforeRetry(ctx, attempt, 0)
			continue
		}

		respBody, err := io.ReadAll(resp.Body)
		_ = resp.Body.Close()
		if err != nil {
			connErr := &ConnectionError{Message: "reading response body: " + err.Error(), Err: err}
			lastErr = connErr
			if ctx.Err() != nil || attempt >= c.maxRetries {
				return nil, nil, connErr
			}
			c.sleepBeforeRetry(ctx, attempt, 0)
			continue
		}

		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return respBody, resp.Header, nil
		}

		apiErr := newAPIError(resp.StatusCode, respBody)
		lastErr = apiErr

		if isRetryableStatus(resp.StatusCode) && attempt < c.maxRetries {
			c.sleepBeforeRetry(ctx, attempt, retryAfterSeconds(apiErr))
			continue
		}
		return respBody, resp.Header, apiErr
	}

	return nil, nil, lastErr
}

// isRetryableStatus reports whether a response status should be retried.
func isRetryableStatus(status int) bool {
	switch status {
	case http.StatusTooManyRequests, http.StatusInternalServerError, http.StatusBadGateway, http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	default:
		return false
	}
}

// retryAfterSeconds extracts the server-suggested retry delay from a
// *RateLimitError, or 0 if err isn't one / doesn't specify one.
func retryAfterSeconds(err error) float64 {
	if rle, ok := err.(*RateLimitError); ok {
		return rle.RetryAfter
	}
	return 0
}

// sleepBeforeRetry blocks until the backoff delay elapses or ctx is done,
// whichever comes first.
func (c *Client) sleepBeforeRetry(ctx context.Context, attempt int, retryAfter float64) {
	delay := backoffDelay(attempt, retryAfter)
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
	case <-timer.C:
	}
}

// backoffDelay computes the delay before the next retry attempt (0-indexed
// attempt number of the failed try). If retryAfter (seconds) is positive, it
// takes precedence over the computed exponential backoff — this lets the
// server's 429 retry_after value override our own schedule. Otherwise it's
// exponential backoff starting at 0.5s, doubling each attempt, capped at 8s,
// with full jitter applied.
func backoffDelay(attempt int, retryAfter float64) time.Duration {
	if retryAfter > 0 {
		return time.Duration(retryAfter * float64(time.Second))
	}

	base := float64(minBackoff) * math.Pow(2, float64(attempt))
	if base > float64(maxBackoff) {
		base = float64(maxBackoff)
	}
	// Full jitter: uniformly random in [0, base].
	return time.Duration(rand.Float64() * base) //nolint:gosec // jitter, not security-sensitive
}
