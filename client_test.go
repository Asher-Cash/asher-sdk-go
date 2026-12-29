package asher

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"sync/atomic"
	"testing"
	"time"
)

func TestPaymentLinksCreateSetsIdempotencyKey(t *testing.T) {
	var gotKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("Idempotency-Key")
		if r.Header.Get("Authorization") != "Bearer sk_test_123" {
			t.Errorf("unexpected auth header: %s", r.Header.Get("Authorization"))
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":true,"message":"ok","payment_link":{"id":1,"title":"t","slug":"s","currency":"USD","payment_count":0,"total_collected":0,"created_at":"2026-01-01T00:00:00Z"}}`))
	}))
	defer srv.Close()

	c := NewClient("sk_test_123", WithBaseURL(srv.URL))
	link, err := c.PaymentLinks.Create(context.Background(), &PaymentLinkCreateParams{Title: "t"})
	if err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	if link.ID != 1 {
		t.Errorf("expected id 1, got %d", link.ID)
	}
	if gotKey == "" {
		t.Error("expected auto-generated Idempotency-Key header, got none")
	}
}

func TestPaymentLinksCreateRespectsExplicitIdempotencyKey(t *testing.T) {
	var gotKey string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotKey = r.Header.Get("Idempotency-Key")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":true,"message":"ok","payment_link":{"id":1,"title":"t","slug":"s","currency":"USD","payment_count":0,"total_collected":0,"created_at":"2026-01-01T00:00:00Z"}}`))
	}))
	defer srv.Close()

	c := NewClient("sk_test_123", WithBaseURL(srv.URL))
	_, err := c.PaymentLinks.Create(context.Background(), &PaymentLinkCreateParams{Title: "t", IdempotencyKey: "my-key-1"})
	if err != nil {
		t.Fatalf("Create returned error: %v", err)
	}
	if gotKey != "my-key-1" {
		t.Errorf("expected explicit idempotency key to be sent, got %q", gotKey)
	}
}

func TestDeactivateDoesNotSendIdempotencyKey(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Idempotency-Key") != "" {
			t.Errorf("PUT request should not have an Idempotency-Key header, got %q", r.Header.Get("Idempotency-Key"))
		}
		if r.Method != http.MethodPut {
			t.Errorf("expected PUT, got %s", r.Method)
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":true,"message":"deactivated"}`))
	}))
	defer srv.Close()

	c := NewClient("sk_test_123", WithBaseURL(srv.URL))
	if err := c.PaymentLinks.Deactivate(context.Background(), 5); err != nil {
		t.Fatalf("Deactivate returned error: %v", err)
	}
}

func TestErrorTypesByStatusCode(t *testing.T) {
	cases := []struct {
		status int
		body   string
		check  func(error) bool
	}{
		{401, `{"status":false,"message":"Missing authorization header."}`, IsAuthenticationError},
		{403, `{"status":false,"message":"This API key does not have the 'payment_links:write' permission."}`, IsPermissionError},
		{404, `{"status":false,"message":"not found"}`, IsNotFoundError},
		{400, `{"status":false,"message":"Bad request."}`, IsInvalidRequestError},
		{422, `{"status":false,"message":"Bad request."}`, IsInvalidRequestError},
		{429, `{"rule":"burst","error":"RATE_LIMIT_EXCEEDED","retry_after":0.01,"message":"Too many requests. Please retry later."}`, IsRateLimitError},
	}

	for _, tc := range cases {
		t.Run(strconv.Itoa(tc.status), func(t *testing.T) {
			var calls int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				atomic.AddInt32(&calls, 1)
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()

			c := NewClient("sk_test_123", WithBaseURL(srv.URL), WithMaxRetries(0))
			_, err := c.Customers.List(context.Background(), nil)
			if err == nil {
				t.Fatal("expected error, got nil")
			}
			if !tc.check(err) {
				t.Errorf("error %v (%T) did not match expected type for status %d", err, err, tc.status)
			}
		})
	}
}

func TestRetriesOn503ThenSucceeds(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		n := atomic.AddInt32(&calls, 1)
		if n < 3 {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"status":false,"message":"unavailable"}`))
			return
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"status":true,"message":"ok","total":0,"customers":[]}`))
	}))
	defer srv.Close()

	c := NewClient("sk_test_123", WithBaseURL(srv.URL), WithMaxRetries(2))
	list, err := c.Customers.List(context.Background(), nil)
	if err != nil {
		t.Fatalf("expected eventual success, got error: %v", err)
	}
	if list.Total != 0 {
		t.Errorf("unexpected total: %d", list.Total)
	}
	if calls != 3 {
		t.Errorf("expected 3 attempts, got %d", calls)
	}
}

func TestRetriesExhaustedReturnsAPIError(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusServiceUnavailable)
		_, _ = w.Write([]byte(`{"status":false,"message":"unavailable"}`))
	}))
	defer srv.Close()

	c := NewClient("sk_test_123", WithBaseURL(srv.URL), WithMaxRetries(2))
	_, err := c.Customers.List(context.Background(), nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if !IsAPIError(err) {
		t.Errorf("expected APIError, got %T", err)
	}
	if calls != 3 {
		t.Errorf("expected 3 total attempts (1 + 2 retries), got %d", calls)
	}
}

func TestDoesNotRetryOn400(t *testing.T) {
	var calls int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&calls, 1)
		w.WriteHeader(http.StatusBadRequest)
		_, _ = w.Write([]byte(`{"status":false,"message":"Bad request."}`))
	}))
	defer srv.Close()

	c := NewClient("sk_test_123", WithBaseURL(srv.URL), WithMaxRetries(2))
	_, err := c.Customers.List(context.Background(), nil)
	if err == nil {
		t.Fatal("expected error")
	}
	if calls != 1 {
		t.Errorf("expected exactly 1 attempt for non-retryable 400, got %d", calls)
	}
}

func TestConnectionErrorAfterRetries(t *testing.T) {
	// Point at a closed port so every attempt fails at the transport level.
	c := NewClient("sk_test_123", WithBaseURL("http://127.0.0.1:1"), WithMaxRetries(1))
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, err := c.Customers.List(ctx, nil)
	if err == nil {
		t.Fatal("expected connection error")
	}
	if !IsConnectionError(err) {
		t.Errorf("expected ConnectionError, got %T: %v", err, err)
	}
}

func TestListAutoPagingWalksAllPages(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		page := r.URL.Query().Get("page")
		var body string
		switch page {
		case "1":
			body = `{"status":true,"message":"ok","total":3,"customers":[{"id":1,"email":"a@x.com"},{"id":2,"email":"b@x.com"}]}`
		case "2":
			body = `{"status":true,"message":"ok","total":3,"customers":[{"id":3,"email":"c@x.com"}]}`
		default:
			body = `{"status":true,"message":"ok","total":3,"customers":[]}`
		}
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()

	c := NewClient("sk_test_123", WithBaseURL(srv.URL))
	var ids []int
	err := c.Customers.ListAutoPaging(context.Background(), &CustomerListParams{Limit: 2}, func(cust Customer) error {
		ids = append(ids, cust.ID)
		return nil
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(ids) != 3 || ids[0] != 1 || ids[1] != 2 || ids[2] != 3 {
		t.Errorf("unexpected ids collected: %v", ids)
	}
}

func TestTransactionsExportReturnsRawBytes(t *testing.T) {
	const csv = "id,status\n1,COMPLETED\n"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/csv")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(csv))
	}))
	defer srv.Close()

	c := NewClient("sk_test_123", WithBaseURL(srv.URL))
	data, err := c.Transactions.Export(context.Background(), nil)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if string(data) != csv {
		t.Errorf("expected raw csv bytes, got %q", string(data))
	}
}

func signPayload(secret string, ts int64, payload []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(fmt.Sprintf("%d.", ts)))
	mac.Write(payload)
	return hex.EncodeToString(mac.Sum(nil))
}

func TestConstructWebhookEventSuccess(t *testing.T) {
	secret := "whsec_test"
	payload, _ := json.Marshal(Event{
		ID:      "evt_1",
		Type:    EventPaymentSucceeded,
		Created: time.Now().Unix(),
		Data:    json.RawMessage(`{"transaction_id":123,"status":"COMPLETED","amount":25}`),
	})
	ts := time.Now().Unix()
	sig := signPayload(secret, ts, payload)
	header := fmt.Sprintf("t=%d,v1=%s", ts, sig)

	event, err := ConstructWebhookEvent(payload, header, secret, 0)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if event.ID != "evt_1" || event.Type != EventPaymentSucceeded {
		t.Errorf("unexpected event: %+v", event)
	}
	var d PaymentEventData
	if err := event.DataAs(&d); err != nil {
		t.Fatalf("DataAs error: %v", err)
	}
	if d.TransactionID != 123 || d.Status != "COMPLETED" {
		t.Errorf("unexpected data: %+v", d)
	}
}

func TestConstructWebhookEventBadSignature(t *testing.T) {
	payload := []byte(`{"id":"evt_1","type":"ping","created":1,"data":{"message":"hi"}}`)
	ts := time.Now().Unix()
	header := fmt.Sprintf("t=%d,v1=%s", ts, "deadbeef")

	_, err := ConstructWebhookEvent(payload, header, "whsec_test", 0)
	var sigErr *SignatureVerificationError
	if err == nil {
		t.Fatal("expected error")
	}
	if e, ok := err.(*SignatureVerificationError); !ok {
		t.Errorf("expected *SignatureVerificationError, got %T", err)
	} else {
		sigErr = e
	}
	if sigErr != nil && sigErr.Message != "signature mismatch" {
		t.Errorf("unexpected message: %s", sigErr.Message)
	}
}

func TestConstructWebhookEventExpiredTimestamp(t *testing.T) {
	secret := "whsec_test"
	payload := []byte(`{"id":"evt_1","type":"ping","created":1,"data":{"message":"hi"}}`)
	ts := time.Now().Add(-10 * time.Minute).Unix()
	sig := signPayload(secret, ts, payload)
	header := fmt.Sprintf("t=%d,v1=%s", ts, sig)

	_, err := ConstructWebhookEvent(payload, header, secret, 5*time.Minute)
	if err == nil {
		t.Fatal("expected error for expired timestamp")
	}
	if _, ok := err.(*SignatureVerificationError); !ok {
		t.Errorf("expected *SignatureVerificationError, got %T", err)
	}
}

func TestConstructWebhookEventMalformedHeader(t *testing.T) {
	_, err := ConstructWebhookEvent([]byte(`{}`), "garbage-header", "secret", 0)
	if err == nil {
		t.Fatal("expected error")
	}
	if _, ok := err.(*SignatureVerificationError); !ok {
		t.Errorf("expected *SignatureVerificationError, got %T", err)
	}
}

func TestNewUUIDv4LooksValid(t *testing.T) {
	id := newUUIDv4()
	if len(id) != 36 {
		t.Fatalf("unexpected uuid length: %s", id)
	}
	if id[14] != '4' {
		t.Errorf("expected version 4 nibble at index 14, got %q in %s", id[14], id)
	}
}

func TestTransactionDecodesFees(t *testing.T) {
	var tx Transaction
	if err := json.Unmarshal([]byte(`{"id":1,"amount":1,"received_amount":1.5,"conversion_rate":1450,"conversion_ngn":1450,"created_at":"2026-12-29T00:00:00Z","fees":{"fee_bearer":"customer","base_amount":1000,"platform_fee":15,"vat_amount":1.13,"vat_percent":7.5,"processing_fee":16.13,"total_charged":1016.13,"merchant_settlement":1000}}`), &tx); err != nil {
		t.Fatal(err)
	}
	if tx.Fees == nil || tx.Fees.FeeBearer != "customer" || tx.Fees.VATAmount != 1.13 || tx.Fees.MerchantSettlement != 1000 {
		t.Errorf("unexpected fees: %+v", tx.Fees)
	}
	if tx.ReceivedAmount == nil || *tx.ReceivedAmount != 1.5 || tx.ConversionNGN == nil || *tx.ConversionNGN != 1450 {
		t.Errorf("unexpected amounts: %+v", tx)
	}

	var old Transaction
	if err := json.Unmarshal([]byte(`{"id":2,"created_at":"2026-12-29T00:00:00Z","fees":null}`), &old); err != nil {
		t.Fatal(err)
	}
	if old.Fees != nil || old.ReceivedAmount != nil {
		t.Errorf("expected nil fields on an older payment: %+v", old)
	}
}

func TestInvoiceParamsProductID(t *testing.T) {
	zero := 0
	for _, tc := range []struct {
		id   *int
		want bool
	}{{nil, false}, {&zero, true}} {
		raw, err := json.Marshal(InvoiceCreateParams{ProductID: tc.id})
		if err != nil {
			t.Fatal(err)
		}
		var got map[string]any
		_ = json.Unmarshal(raw, &got)
		if _, sent := got["product_id"]; sent != tc.want {
			t.Errorf("product_id sent = %v, want %v", sent, tc.want)
		}
	}
}
