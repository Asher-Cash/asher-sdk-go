package asher

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// EventType identifies the kind of webhook event delivered by Asher.
type EventType string

// The set of webhook event types Asher currently delivers.
const (
	EventPaymentSucceeded EventType = "payment.succeeded"
	EventPaymentFailed    EventType = "payment.failed"
	EventInvoicePaid      EventType = "invoice.paid"
	EventPing             EventType = "ping"
)

// Event is a verified inbound webhook event delivered by Asher. Its Data
// field varies by Type — decode it with DataAs into PaymentEventData (for
// EventPaymentSucceeded / EventPaymentFailed / EventInvoicePaid) or
// PingEventData (for EventPing).
type Event struct {
	// ID is the event's unique identifier, e.g. "evt_...".
	ID string `json:"id"`
	// Type identifies which kind of event this is.
	Type EventType `json:"type"`
	// Created is the Unix timestamp (seconds) the event was generated.
	Created int64 `json:"created"`
	// Livemode is true for real payments, false for test mode.
	Livemode bool `json:"livemode"`
	// Data is the event payload, shape depending on Type. Decode it with DataAs.
	Data json.RawMessage `json:"data"`
}

// DataAs decodes Event.Data into v, e.g.:
//
//	var d asher.PaymentEventData
//	if err := event.DataAs(&d); err != nil { ... }
func (e *Event) DataAs(v interface{}) error {
	return json.Unmarshal(e.Data, v)
}

// PaymentEventData is the shape of Event.Data for EventPaymentSucceeded,
// EventPaymentFailed, and EventInvoicePaid events.
type PaymentEventData struct {
	TransactionID int     `json:"transaction_id"`
	Status        string  `json:"status"`
	Amount        float64 `json:"amount"`
	// ReceivedAmount is what actually arrived, in the crypto asset. It can
	// differ from Amount.
	ReceivedAmount *float64 `json:"received_amount"`
	// SurplusAmount is how much more than Amount arrived; 0 if none.
	SurplusAmount *float64 `json:"surplus_amount"`
	AmountUSD     *float64 `json:"amount_usd"`
	// LocalAmount is the amount in LocalCurrency. Nil when no local value was
	// recorded.
	LocalAmount   *float64  `json:"local_amount"`
	LocalCurrency *string   `json:"local_currency"`
	AssetSymbol   *string   `json:"asset_symbol"`
	Network       *string   `json:"network"`
	TxHash        *string   `json:"tx_hash"`
	CustomerEmail *string   `json:"customer_email"`
	PaymentLinkID *int      `json:"payment_link_id"`
	InvoiceID     *int      `json:"invoice_id"`
	InvoiceNumber *string   `json:"invoice_number"`
	CreatedAt     time.Time `json:"created_at"`
	// Fees is the fee and VAT breakdown. Nil on older payments.
	Fees *FeeBreakdown `json:"fees"`
}

// PingEventData is the shape of Event.Data for EventPing events, sent when a
// merchant sends a test webhook delivery from the dashboard.
type PingEventData struct {
	Message string `json:"message"`
}

// SignatureVerificationError indicates a webhook payload failed signature
// verification — the header was malformed, the computed signature didn't
// match, or the timestamp was outside the allowed tolerance. Message
// indicates which of those occurred.
type SignatureVerificationError struct {
	Message string
}

// Error implements the error interface.
func (e *SignatureVerificationError) Error() string {
	return "asher: webhook signature verification failed: " + e.Message
}

// DefaultWebhookTolerance is the default maximum allowed age (in either
// direction) between a webhook's signed timestamp and the current time. Used
// by ConstructWebhookEvent when tolerance <= 0 is passed.
const DefaultWebhookTolerance = 300 * time.Second

// ConstructWebhookEvent verifies the signature on an inbound Asher webhook
// delivery and, if valid, parses and returns the event.
//
// payload must be the exact raw request body bytes — read via
// io.ReadAll(r.Body) before any JSON decoding — since re-serializing JSON can
// reorder or reformat it and break the signature. sigHeader is the raw value
// of the "Asher-Signature" request header, shaped like
// "t=1699999999,v1=<hex-hmac>". secret is the webhook signing secret shown in
// the Asher dashboard. tolerance is the maximum allowed clock skew between
// the signed timestamp and now; pass 0 to use DefaultWebhookTolerance (300s).
//
// Returns a *SignatureVerificationError if the header is malformed, the
// signature doesn't match, or the timestamp is outside tolerance.
//
// Example (net/http handler):
//
//	body, err := io.ReadAll(r.Body)
//	if err != nil { http.Error(w, "read error", http.StatusBadRequest); return }
//
//	event, err := asher.ConstructWebhookEvent(body, r.Header.Get("Asher-Signature"), webhookSecret, 0)
//	if err != nil { http.Error(w, "invalid signature", http.StatusBadRequest); return }
//
//	switch event.Type {
//	case asher.EventPaymentSucceeded:
//	    var d asher.PaymentEventData
//	    _ = event.DataAs(&d)
//	    // ... handle payment ...
//	}
func ConstructWebhookEvent(payload []byte, sigHeader, secret string, tolerance time.Duration) (*Event, error) {
	if tolerance <= 0 {
		tolerance = DefaultWebhookTolerance
	}

	ts, sig, err := parseSignatureHeader(sigHeader)
	if err != nil {
		return nil, err
	}

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts))
	mac.Write([]byte("."))
	mac.Write(payload)
	expected := hex.EncodeToString(mac.Sum(nil))

	if !hmac.Equal([]byte(expected), []byte(sig)) {
		return nil, &SignatureVerificationError{Message: "signature mismatch"}
	}

	tsInt, err := strconv.ParseInt(ts, 10, 64)
	if err != nil {
		return nil, &SignatureVerificationError{Message: "invalid timestamp in signature header"}
	}
	age := time.Since(time.Unix(tsInt, 0))
	if age < 0 {
		age = -age
	}
	if age > tolerance {
		return nil, &SignatureVerificationError{
			Message: fmt.Sprintf("timestamp too old: signed at %s, %s outside the %s tolerance", time.Unix(tsInt, 0).UTC(), age, tolerance),
		}
	}

	var event Event
	if err := json.Unmarshal(payload, &event); err != nil {
		return nil, &SignatureVerificationError{Message: "payload is not valid JSON: " + err.Error()}
	}
	return &event, nil
}

// parseSignatureHeader parses "t=<ts>,v1=<sig>" (order-independent,
// additional unknown keys ignored) out of an Asher-Signature header value.
func parseSignatureHeader(header string) (timestamp, signature string, err error) {
	for _, part := range strings.Split(header, ",") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		switch kv[0] {
		case "t":
			timestamp = kv[1]
		case "v1":
			signature = kv[1]
		}
	}
	if timestamp == "" || signature == "" {
		return "", "", &SignatureVerificationError{
			Message: `malformed Asher-Signature header, expected "t=<unix-ts>,v1=<hex-hmac>"`,
		}
	}
	return timestamp, signature, nil
}
