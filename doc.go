// Package asher is the official Go client library for the Asher API
// (https://asher.cash) — a crypto-to-fiat payment processor for African
// businesses. Merchants integrate this SDK into their servers to create
// payment links and invoices, list transactions and customers, and verify
// inbound webhook deliveries.
//
// # Quickstart
//
//	client := asher.NewClient("sk_test_...")
//
//	link, err := client.PaymentLinks.Create(ctx, &asher.PaymentLinkCreateParams{
//	    Title:    "Consulting invoice",
//	    Currency: "USD",
//	})
//
// Every network-calling method takes a context.Context as its first argument
// so callers can bound or cancel requests.
//
// # Errors
//
// Non-2xx responses are returned as one of the typed errors in errors.go
// (AuthenticationError, PermissionError, NotFoundError, InvalidRequestError,
// RateLimitError, APIError) or, for network-level failures, ConnectionError.
// Use errors.As, or the Is*Error helper functions, to inspect them.
//
// # Idempotency
//
// Every POST method accepts an optional IdempotencyKey field on its params
// struct. When left blank the SDK generates a random UUID v4 automatically,
// so retries of the same logical create/send are always safe.
//
// # Retries
//
// The client automatically retries network errors and HTTP 429/500/502/503/504
// responses with exponential backoff and jitter (see WithMaxRetries).
//
// # Webhooks
//
// See ConstructWebhookEvent for verifying inbound webhook signatures.
package asher
