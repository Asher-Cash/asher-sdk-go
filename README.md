# asher-sdk-go

The official Go client library for the [Asher](https://asher.cash) API — a crypto-to-fiat
payment processor for African businesses. Merchants get paid in stablecoins and settle to
local currency; this SDK lets you create payment links and invoices, list transactions and
customers, and verify inbound webhooks from your Go backend.

## Install

```sh
go get github.com/Asher-Cash/asher-sdk-go
```

Requires Go 1.21 or later. Zero third-party dependencies — the HTTP layer is built entirely
on the standard library (`net/http`, `encoding/json`, `crypto/hmac`, `crypto/sha256`).

## Quickstart

```go
package main

import (
	"context"
	"fmt"
	"log"

	"github.com/Asher-Cash/asher-sdk-go"
)

func main() {
	client := asher.NewClient("sk_test_...")

	link, err := client.PaymentLinks.Create(context.Background(), &asher.PaymentLinkCreateParams{
		Title:    "Consulting invoice",
		Currency: "USD",
		Amount:   asher.Float64(150.00),
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println("created payment link:", link.Slug)
}
```

`asher.Float64`, `asher.String`, `asher.Bool`, `asher.Int`, and `asher.Time` are small helpers
for populating the pointer fields used throughout the SDK for nullable values — see
[Nullable fields](#nullable-fields) below.

Every method that talks to the network takes a `context.Context` as its first argument, so you
can bound or cancel requests the same way you would with `database/sql` or `net/http`:

```go
ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
defer cancel()
links, err := client.PaymentLinks.List(ctx, nil)
```

## Client configuration

```go
client := asher.NewClient(
	"sk_test_...",
	asher.WithBaseURL("https://api.asher.cash"), // default; override for staging/local
	asher.WithMaxRetries(2),                     // default; retries after the first attempt
	asher.WithTimeout(30 * time.Second),         // default per-request timeout
	asher.WithHTTPClient(customHTTPClient),      // bring your own *http.Client
)
```

If you use both `WithTimeout` and `WithHTTPClient`, apply `WithTimeout` first — `WithHTTPClient`
replaces the client wholesale, including its timeout.

## Resources

The client exposes one service per resource:

| Service                 | Methods                                                        |
|--------------------------|-----------------------------------------------------------------|
| `client.PaymentLinks`    | `List`, `ListAutoPaging`, `Create`, `Update`, `Deactivate`       |
| `client.Invoices`        | `List`, `ListAutoPaging`, `Create`, `Update`, `Send`             |
| `client.Transactions`    | `List`, `ListAutoPaging`, `Export` (read-only)                  |
| `client.Customers`       | `List`, `ListAutoPaging`, `Create`, `Update`                     |

All list/create params are pointer structs (`*XxxListParams`, `*XxxCreateParams`) — pass `nil`
to a `List` call to use server defaults (page 1, limit 20, no filters).

### Payment links

```go
// List one page.
result, err := client.PaymentLinks.List(ctx, &asher.PaymentLinkListParams{Page: 1, Limit: 50})
for _, link := range result.Data {
	fmt.Println(link.ID, link.Slug, link.TotalCollected)
}
fmt.Println("total matching:", result.Total)

// Create.
link, err := client.PaymentLinks.Create(ctx, &asher.PaymentLinkCreateParams{
	Title:         "Product X",
	Currency:      "USD",
	IsSingleUse:   true,
})

// Update. This replaces the editable fields: anything left empty is cleared,
// except ProductID, so set every field you want to keep.
link, err = client.PaymentLinks.Update(ctx, link.ID, &asher.PaymentLinkUpdateParams{
	Title:       "New title",
	Description: "New description",
})

// Deactivate.
err = client.PaymentLinks.Deactivate(ctx, link.ID)
```

### Invoices

```go
inv, err := client.Invoices.Create(ctx, &asher.InvoiceCreateParams{
	CustomerName:  "Ada Lovelace",
	CustomerEmail: "ada@example.com",
	Amount:        250.00,
})

// Only DRAFT invoices can be edited — the API returns an *InvalidRequestError otherwise.
inv, err = client.Invoices.Update(ctx, inv.ID, &asher.InvoiceCreateParams{
	CustomerName:  inv.CustomerName,
	CustomerEmail: *inv.CustomerEmail,
	Amount:        300.00,
})

err = client.Invoices.Send(ctx, inv.ID, nil)
```

### Transactions (read-only)

```go
result, err := client.Transactions.List(ctx, &asher.TransactionListParams{
	Status:   "COMPLETED",
	DateFrom: "2026-01-01",
	DateTo:   "2026-01-31",
})

// Export returns the raw CSV bytes for every matching row (no pagination).
csvBytes, err := client.Transactions.Export(ctx, &asher.TransactionExportParams{Status: "COMPLETED"})
os.WriteFile("transactions.csv", csvBytes, 0644)
```

### Customers

```go
result, err := client.Customers.List(ctx, &asher.CustomerListParams{Search: "ada@example.com"})

cust, err := client.Customers.Create(ctx, &asher.CustomerCreateParams{
	Email: "ada@example.com",
	Name:  "Ada Lovelace",
})
```

## Pagination

Every `List` method returns a single page: `Data []T` plus `Total int` (the grand total across
all pages, not just the current one). To walk every page automatically, use the resource's
`ListAutoPaging` method, which invokes a callback once per item and stops when the server
returns an empty page:

```go
err := client.PaymentLinks.ListAutoPaging(ctx, nil, func(link asher.PaymentLink) error {
	fmt.Println(link.ID, link.Title)
	return nil // return a non-nil error to stop iteration early
})
```

If you'd rather drive pagination yourself, just loop and increment `Page`:

```go
params := &asher.PaymentLinkListParams{Page: 1, Limit: 100}
for {
	page, err := client.PaymentLinks.List(ctx, params)
	if err != nil {
		log.Fatal(err)
	}
	if len(page.Data) == 0 {
		break
	}
	for _, link := range page.Data {
		fmt.Println(link.ID)
	}
	params.Page++
}
```

## Idempotency

Every mutating (`POST`) method — `PaymentLinks.Create`, `Invoices.Create`, `Invoices.Send`,
`Customers.Create` — automatically generates a random UUID v4 and sends it as the
`Idempotency-Key` header if you don't supply one. The server caches the first response for a
given key (scoped to your API key) for 24 hours and replays it verbatim on retry, so it's safe
to retry these calls after a network failure or timeout without risking a duplicate operation.

To supply your own key (e.g. one derived from your own order ID, so retries across process
restarts are still deduplicated), set the `IdempotencyKey` field on the params struct:

```go
link, err := client.PaymentLinks.Create(ctx, &asher.PaymentLinkCreateParams{
	Title:          "Order #4821",
	IdempotencyKey: "order-4821-payment-link",
})
```

`PUT` endpoints (`PaymentLinks.Update`, `PaymentLinks.Deactivate`, `Invoices.Update`, `Customers.Update`) are not idempotency-key eligible
per the API and don't send this header.

## Retries

The client automatically retries:

- network/connection-level failures (DNS, connection refused, timeouts, etc.)
- HTTP `429` (rate limited)
- HTTP `500`, `502`, `503`, `504`

It does **not** retry other 4xx responses (400, 401, 403, 404, 422) — those indicate a request
that won't succeed by simply trying again.

Retries use exponential backoff with full jitter: starting around 0.5s, doubling each attempt,
capped at 8s, with the actual delay chosen uniformly at random between 0 and that ceiling. On a
`429` response, the server's `retry_after` value (from the JSON body) is used instead of the
computed backoff, when present.

The default is 2 retries (3 attempts total); configure it with `asher.WithMaxRetries(n)`.
`WithMaxRetries(0)` disables retries entirely.

## Errors

Non-2xx responses are returned as one of the following typed errors, all of which carry
`StatusCode int`, `Message string`, and `Body []byte` (the raw response):

| Type                    | HTTP status | Notes                                             |
|--------------------------|:-----------:|----------------------------------------------------|
| `*asher.AuthenticationError` | 401     | missing/invalid/inactive API key                   |
| `*asher.PermissionError`     | 403     | API key valid but missing the required scope       |
| `*asher.NotFoundError`       | 404     |                                                      |
| `*asher.InvalidRequestError` | 400/422 | server messages are generic, not field-level        |
| `*asher.RateLimitError`      | 429     | also carries `RetryAfter float64` and `Rule string` |
| `*asher.APIError`            | other non-2xx | base type; the others above embed this        |

Network-level failures (after retries are exhausted) return a `*asher.ConnectionError`, which
wraps the underlying error (`errors.Unwrap`-compatible).

Use `errors.As` directly, or the provided helpers:

```go
link, err := client.PaymentLinks.Create(ctx, params)
if err != nil {
	switch {
	case asher.IsRateLimitError(err):
		var rle *asher.RateLimitError
		errors.As(err, &rle)
		log.Printf("rate limited, retry after %.1fs", rle.RetryAfter)
	case asher.IsAuthenticationError(err):
		log.Fatal("check your API key")
	case asher.IsInvalidRequestError(err):
		log.Printf("bad request: %v", err)
	default:
		log.Printf("unexpected error: %v", err)
	}
}
```

Also available: `IsPermissionError`, `IsNotFoundError`, `IsConnectionError`, and `IsAPIError`
(matches `*APIError` or any of its subtypes, since they all embed it).

## Nullable fields

Response fields that the API can return as `null` are typed as Go pointers (`*string`,
`*float64`, `*time.Time`, etc.) — a `nil` pointer means the field was `null` in the response, a
non-nil pointer means it had a value. Use the `asher.Bool`, `asher.Int`, `asher.Float64`,
`asher.String`, and `asher.Time` helpers to populate these when building request params:

```go
params := &asher.PaymentLinkCreateParams{
	Title:  "Pay what you want",
	Amount: nil, // omitted — payer sets the amount at checkout
}

params2 := &asher.PaymentLinkCreateParams{
	Title:  "Fixed price",
	Amount: asher.Float64(49.99),
}
```

## Webhook signature verification

Asher signs webhook deliveries with an `Asher-Signature` header shaped like
`t=<unix-timestamp>,v1=<hex-hmac-sha256>`. Verify it with `asher.ConstructWebhookEvent`, which
implements the same scheme as Stripe: `HMAC-SHA256(secret, "{t}.{raw_body}")`, compared in
constant time, with a default 5-minute timestamp tolerance to guard against replay.

**You must read the raw request body before any JSON decoding** — re-serializing JSON can
reorder or reformat it and break the signature.

```go
package main

import (
	"io"
	"log"
	"net/http"

	"github.com/Asher-Cash/asher-sdk-go"
)

const webhookSecret = "whsec_..." // from the Asher dashboard

func handleWebhook(w http.ResponseWriter, r *http.Request) {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		http.Error(w, "could not read body", http.StatusBadRequest)
		return
	}

	event, err := asher.ConstructWebhookEvent(body, r.Header.Get("Asher-Signature"), webhookSecret, 0)
	if err != nil {
		// err is a *asher.SignatureVerificationError — the message says which
		// check failed (malformed header, signature mismatch, or expired timestamp).
		log.Printf("webhook signature verification failed: %v", err)
		http.Error(w, "invalid signature", http.StatusBadRequest)
		return
	}

	switch event.Type {
	case asher.EventPaymentSucceeded, asher.EventInvoicePaid:
		var data asher.PaymentEventData
		if err := event.DataAs(&data); err != nil {
			http.Error(w, "invalid payload", http.StatusBadRequest)
			return
		}
		symbol := "?"
		if data.AssetSymbol != nil {
			symbol = *data.AssetSymbol
		}
		log.Printf("payment %d succeeded: %.2f %s", data.TransactionID, data.Amount, symbol)
	case asher.EventPaymentFailed:
		var data asher.PaymentEventData
		_ = event.DataAs(&data)
		log.Printf("payment %d failed", data.TransactionID)
	case asher.EventPing:
		var data asher.PingEventData
		_ = event.DataAs(&data)
		log.Printf("ping: %s", data.Message)
	}

	w.WriteHeader(http.StatusOK)
}
```

`tolerance` is the maximum allowed clock skew between the signed timestamp and the current
time; pass `0` to use the default (`asher.DefaultWebhookTolerance`, 300 seconds), or your own
`time.Duration` to override it.

## Scopes

Each API key is granted a fixed subset of scopes when it's created in the Asher dashboard
(there's no key-management endpoint in the public API). A request to a route the key doesn't
have the scope for returns a `*asher.PermissionError` (403):

```
payment_links:read   payment_links:write
invoices:read        invoices:write
transactions:read
customers:read       customers:write
```

## License

MIT
