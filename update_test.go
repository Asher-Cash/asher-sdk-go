package asher

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// updateServer answers every request with body and records the last one.
func updateServer(t *testing.T, body string) (client *Client, got *http.Request, sent *string) {
	t.Helper()
	got, sent = new(http.Request), new(string)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		*got, *sent = *r, string(raw)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(srv.Close)
	return NewClient("sk_test_123", WithBaseURL(srv.URL)), got, sent
}

func checkUpdate(t *testing.T, got *http.Request, sent, wantPath, wantBody string) {
	t.Helper()
	if got.Method != http.MethodPut || got.URL.Path != wantPath {
		t.Errorf("request = %s %s, want PUT %s", got.Method, got.URL.Path, wantPath)
	}
	if key := got.Header.Get("Idempotency-Key"); key != "" {
		t.Errorf("Idempotency-Key = %q, want none", key)
	}
	if sent != wantBody {
		t.Errorf("body = %s, want %s", sent, wantBody)
	}
}

func TestCustomersUpdateSendsOnlyGivenFields(t *testing.T) {
	client, got, sent := updateServer(t, `{"status":true,"customer":{"id":7,"email":"ada@example.com","created_at":"2026-01-01T00:00:00Z"}}`)

	customer, err := client.Customers.Update(context.Background(), 7, &CustomerUpdateParams{
		Email: "ada@example.com",
		Phone: "+2348012345678",
	})
	if err != nil {
		t.Fatal(err)
	}
	if customer.ID != 7 {
		t.Errorf("ID = %d, want 7", customer.ID)
	}
	checkUpdate(t, got, *sent, "/v1/customers/7", `{"email":"ada@example.com","phone":"+2348012345678"}`)
}

func TestPaymentLinksUpdateSendsOnlyGivenFields(t *testing.T) {
	client, got, sent := updateServer(t, `{"status":true,"payment_link":{"id":9,"title":"Hoodie","created_at":"2026-01-01T00:00:00Z"}}`)

	defaultProduct := 0
	link, err := client.PaymentLinks.Update(context.Background(), 9, &PaymentLinkUpdateParams{
		Title:     "Hoodie",
		ProductID: &defaultProduct,
	})
	if err != nil {
		t.Fatal(err)
	}
	if link.ID != 9 {
		t.Errorf("ID = %d, want 9", link.ID)
	}
	checkUpdate(t, got, *sent, "/v1/payment-links/9", `{"title":"Hoodie","product_id":0}`)
}
