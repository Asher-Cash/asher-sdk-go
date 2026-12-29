package asher

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// Invoice represents a billing invoice sent to a customer.
type Invoice struct {
	ID       int     `json:"id"`
	Notes    *string `json:"notes"`
	Amount   float64 `json:"amount"`
	Currency string  `json:"currency"`
	// Status is an open string enum (e.g. "DRAFT", "SENT", "PAID") — treat it
	// as free-form, don't assume it's limited to a fixed set of values.
	Status         string     `json:"status"`
	DueDate        *time.Time `json:"due_date"`
	AssetID        *string    `json:"asset_id"`
	AssetSymbol    *string    `json:"asset_symbol"`
	Network        *string    `json:"network"`
	DepositAddress *string    `json:"deposit_address"`
	CustomerName   string     `json:"customer_name"`
	InvoiceNumber  string     `json:"invoice_number"`
	CustomerEmail  *string    `json:"customer_email"`
	BusinessName   string     `json:"business_name"`
	CreatedAt      time.Time  `json:"created_at"`
	// ProductID is the product shown at checkout. Nil means your account's
	// default product.
	ProductID *int `json:"product_id"`
	// ProductName is the name of that product.
	ProductName *string `json:"product_name"`
}

// InvoiceList is one page of Invoice results.
type InvoiceList struct {
	// Data holds the invoices on this page.
	Data []Invoice
	// Total is the grand total of invoices matching the query, across all
	// pages (not just the count in Data).
	Total int
}

// InvoiceListParams are the optional filter/pagination params for
// InvoicesService.List. A nil *InvoiceListParams uses server defaults.
type InvoiceListParams struct {
	// Page is the 1-indexed page number. Defaults to 1 if <= 0.
	Page int
	// Limit is the page size, up to 100. Defaults to 20 if <= 0.
	Limit int
	// Status, if set, filters to an exact status match (e.g. "DRAFT").
	Status string
}

func (p *InvoiceListParams) values() url.Values {
	v := url.Values{}
	if p == nil {
		return v
	}
	if p.Page > 0 {
		v.Set("page", strconv.Itoa(p.Page))
	}
	if p.Limit > 0 {
		v.Set("limit", strconv.Itoa(p.Limit))
	}
	if p.Status != "" {
		v.Set("status", p.Status)
	}
	return v
}

// InvoiceCreateParams are the fields accepted when creating an invoice. The
// same shape is also used by InvoicesService.Update.
type InvoiceCreateParams struct {
	Notes string `json:"notes,omitempty"`
	// Amount is required.
	Amount float64 `json:"amount"`
	// DueDate, if set, is an ISO date/datetime.
	DueDate *time.Time `json:"due_date,omitempty"`
	AssetID string     `json:"asset_id,omitempty"`
	// CustomerName is required.
	CustomerName  string `json:"customer_name"`
	CustomerEmail string `json:"customer_email,omitempty"`
	// Currency is optional. Amounts are always in your account's currency
	// (e.g. NGN); if set, this must match it.
	Currency string `json:"currency,omitempty"`
	// ProductID is which of your products to show at checkout. Leave it nil on
	// create to use your default product, or on update to keep the current
	// one. A pointer to 0 on update goes back to the default.
	ProductID *int `json:"product_id,omitempty"`

	// IdempotencyKey, if set, is sent as the Idempotency-Key header instead
	// of an auto-generated UUID v4 (only relevant for Create, which is a
	// POST; Update is a PUT and ignores this field). Not sent as JSON.
	IdempotencyKey string `json:"-"`
}

// InvoiceSendParams optionally overrides the auto-generated Idempotency-Key
// header for InvoicesService.Send. Pass nil to auto-generate one.
type InvoiceSendParams struct {
	IdempotencyKey string
}

// InvoicesService handles operations on the /v1/invoices resource. Access it
// via Client.Invoices.
type InvoicesService struct {
	client *Client
}

type invoiceListResponse struct {
	Status   bool      `json:"status"`
	Message  string    `json:"message"`
	Total    int       `json:"total"`
	Invoices []Invoice `json:"invoices"`
}

type invoiceResponse struct {
	Status  bool    `json:"status"`
	Message string  `json:"message"`
	Invoice Invoice `json:"invoice"`
}

// List returns one page of invoices. Requires the invoices:read scope.
func (s *InvoicesService) List(ctx context.Context, params *InvoiceListParams) (*InvoiceList, error) {
	body, _, err := s.client.call(ctx, http.MethodGet, "/invoices", params.values(), nil, "")
	if err != nil {
		return nil, err
	}
	var out invoiceListResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("asher: decoding response: %w", err)
	}
	return &InvoiceList{Data: out.Invoices, Total: out.Total}, nil
}

// ListAutoPaging walks every page of invoices matching params (starting from
// params.Page, or page 1 if params is nil), invoking fn once per invoice. It
// stops and returns nil as soon as an empty page is returned by the server,
// or returns the first error encountered from either the underlying List
// call or fn itself.
func (s *InvoicesService) ListAutoPaging(ctx context.Context, params *InvoiceListParams, fn func(Invoice) error) error {
	p := InvoiceListParams{}
	if params != nil {
		p = *params
	}
	if p.Page <= 0 {
		p.Page = 1
	}
	if p.Limit <= 0 {
		p.Limit = 20
	}
	for {
		page, err := s.List(ctx, &p)
		if err != nil {
			return err
		}
		if len(page.Data) == 0 {
			return nil
		}
		for _, item := range page.Data {
			if err := fn(item); err != nil {
				return err
			}
		}
		p.Page++
	}
}

// Create creates a new invoice in DRAFT status. Requires the invoices:write
// scope. This is a mutating (POST) request: if params.IdempotencyKey is
// empty, a UUID v4 is auto-generated and sent as the Idempotency-Key header.
func (s *InvoicesService) Create(ctx context.Context, params *InvoiceCreateParams) (*Invoice, error) {
	if params == nil {
		params = &InvoiceCreateParams{}
	}
	body, _, err := s.client.call(ctx, http.MethodPost, "/invoices", nil, params, params.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	var out invoiceResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("asher: decoding response: %w", err)
	}
	return &out.Invoice, nil
}

// Update edits an existing invoice. Requires the invoices:write scope. Only
// invoices in DRAFT status can be edited — the API returns an
// *InvalidRequestError ("Only draft invoices can be edited.") otherwise; the
// SDK doesn't special-case this and simply surfaces that error. This is a PUT
// request and does not use an idempotency key.
func (s *InvoicesService) Update(ctx context.Context, id int, params *InvoiceCreateParams) (*Invoice, error) {
	if params == nil {
		params = &InvoiceCreateParams{}
	}
	body, _, err := s.client.call(ctx, http.MethodPut, fmt.Sprintf("/invoices/%d", id), nil, params, "")
	if err != nil {
		return nil, err
	}
	var out invoiceResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("asher: decoding response: %w", err)
	}
	return &out.Invoice, nil
}

// Send emails the invoice to its customer. Requires the invoices:write
// scope. This is a mutating (POST) request: if params is nil or
// params.IdempotencyKey is empty, a UUID v4 is auto-generated and sent as
// the Idempotency-Key header.
func (s *InvoicesService) Send(ctx context.Context, id int, params *InvoiceSendParams) error {
	key := ""
	if params != nil {
		key = params.IdempotencyKey
	}
	_, _, err := s.client.call(ctx, http.MethodPost, fmt.Sprintf("/invoices/%d/send", id), nil, nil, key)
	return err
}
