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

// PaymentLink represents a shareable payment collection link.
type PaymentLink struct {
	ID            int        `json:"id"`
	Slug          string     `json:"slug"`
	Title         string     `json:"title"`
	Amount        *float64   `json:"amount"`
	AssetID       *string    `json:"asset_id"`
	Currency      string     `json:"currency"`
	IsActive      bool       `json:"is_active"`
	ExpiresAt     *time.Time `json:"expires_at"`
	MinAmount     *float64   `json:"min_amount"`
	MaxAmount     *float64   `json:"max_amount"`
	Description   *string    `json:"description"`
	AssetSymbol   *string    `json:"asset_symbol"`
	RedirectURL   *string    `json:"redirect_url"`
	PaymentCount  int        `json:"payment_count"`
	IsFixedAmount bool       `json:"is_fixed_amount"`
	IsSingleUse   bool       `json:"is_single_use"`
	IsRecurring   bool       `json:"is_recurring"`
	// Source is "dashboard" or "api" depending on how the link was created.
	Source         string    `json:"source"`
	TotalCollected float64   `json:"total_collected"`
	CreatedAt      time.Time `json:"created_at"`
	// ProductID is the product shown at checkout. Nil means your account's
	// default product.
	ProductID *int `json:"product_id"`
	// ProductName is the name of that product.
	ProductName *string `json:"product_name"`
}

// PaymentLinkList is one page of PaymentLink results.
type PaymentLinkList struct {
	// Data holds the payment links on this page.
	Data []PaymentLink
	// Total is the grand total of payment links matching the query, across
	// all pages (not just the count in Data).
	Total int
}

// PaymentLinkListParams are the optional pagination params for
// PaymentLinksService.List. A nil *PaymentLinkListParams uses server
// defaults (page 1, limit 20).
type PaymentLinkListParams struct {
	// Page is the 1-indexed page number. Defaults to 1 if <= 0.
	Page int
	// Limit is the page size, up to 100. Defaults to 20 if <= 0.
	Limit int
}

func (p *PaymentLinkListParams) values() url.Values {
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
	return v
}

// PaymentLinkCreateParams are the fields accepted when creating a payment link.
type PaymentLinkCreateParams struct {
	// Title is required.
	Title string `json:"title"`
	// Amount is nullable — omit it to create a link where the payer sets the
	// amount at checkout.
	Amount      *float64   `json:"amount,omitempty"`
	AssetID     string     `json:"asset_id,omitempty"`
	Currency    string     `json:"currency,omitempty"`
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	MinAmount   *float64   `json:"min_amount,omitempty"`
	MaxAmount   *float64   `json:"max_amount,omitempty"`
	Description string     `json:"description,omitempty"`
	// RedirectURL overrides the account-level default redirect if set.
	RedirectURL   string `json:"redirect_url,omitempty"`
	IsFixedAmount bool   `json:"is_fixed_amount,omitempty"`
	IsSingleUse   bool   `json:"is_single_use,omitempty"`
	IsRecurring   bool   `json:"is_recurring,omitempty"`
	// ProductID is which of your products to show at checkout. Leave it nil to
	// use your default product.
	ProductID *int `json:"product_id,omitempty"`

	// IdempotencyKey, if set, is sent as the Idempotency-Key header instead
	// of an auto-generated UUID v4. It is not sent as part of the JSON body.
	IdempotencyKey string `json:"-"`
}

// PaymentLinkUpdateParams are the parameters for PaymentLinksService.Update.
// An update replaces the link's editable fields: any field left empty is
// cleared, so set the current value of every field you want to keep.
// ProductID is the one exception. The amount, asset and currency can't be
// changed.
type PaymentLinkUpdateParams struct {
	// Title is required.
	Title string `json:"title"`
	// ExpiresAt is when the link stops working. Leave it nil for a link that
	// never expires.
	ExpiresAt   *time.Time `json:"expires_at,omitempty"`
	MinAmount   *float64   `json:"min_amount,omitempty"`
	MaxAmount   *float64   `json:"max_amount,omitempty"`
	Description string     `json:"description,omitempty"`
	// RedirectURL must be a full http:// or https:// URL.
	RedirectURL string `json:"redirect_url,omitempty"`
	// ProductID is which product to show at checkout. Leave it nil to keep
	// the current one, or point it at 0 to go back to your default product.
	ProductID *int `json:"product_id,omitempty"`
}

// PaymentLinksService handles operations on the /v1/payment-links resource.
// Access it via Client.PaymentLinks.
type PaymentLinksService struct {
	client *Client
}

type paymentLinkListResponse struct {
	Status       bool          `json:"status"`
	Message      string        `json:"message"`
	Total        int           `json:"total"`
	PaymentLinks []PaymentLink `json:"payment_links"`
}

type paymentLinkResponse struct {
	Status      bool        `json:"status"`
	Message     string      `json:"message"`
	PaymentLink PaymentLink `json:"payment_link"`
}

// List returns one page of payment links. Requires the payment_links:read scope.
func (s *PaymentLinksService) List(ctx context.Context, params *PaymentLinkListParams) (*PaymentLinkList, error) {
	body, _, err := s.client.call(ctx, http.MethodGet, "/payment-links", params.values(), nil, "")
	if err != nil {
		return nil, err
	}
	var out paymentLinkListResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("asher: decoding response: %w", err)
	}
	return &PaymentLinkList{Data: out.PaymentLinks, Total: out.Total}, nil
}

// ListAutoPaging walks every page of payment links matching params (starting
// from params.Page, or page 1 if params is nil), invoking fn once per link.
// It stops and returns nil as soon as an empty page is returned by the
// server, or returns the first error encountered from either the underlying
// List call or fn itself.
//
//	err := client.PaymentLinks.ListAutoPaging(ctx, nil, func(pl asher.PaymentLink) error {
//	    fmt.Println(pl.ID, pl.Title)
//	    return nil
//	})
func (s *PaymentLinksService) ListAutoPaging(ctx context.Context, params *PaymentLinkListParams, fn func(PaymentLink) error) error {
	p := PaymentLinkListParams{}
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

// Create creates a new payment link. Requires the payment_links:write scope.
// This is a mutating (POST) request: if params.IdempotencyKey is empty, a
// UUID v4 is auto-generated and sent as the Idempotency-Key header.
func (s *PaymentLinksService) Create(ctx context.Context, params *PaymentLinkCreateParams) (*PaymentLink, error) {
	if params == nil {
		params = &PaymentLinkCreateParams{}
	}
	body, _, err := s.client.call(ctx, http.MethodPost, "/payment-links", nil, params, params.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	var out paymentLinkResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("asher: decoding response: %w", err)
	}
	return &out.PaymentLink, nil
}

// Update replaces a payment link's editable fields: any field left empty in
// params is cleared, except ProductID, which is kept. Requires the
// payment_links:write scope. This endpoint is not idempotency-key eligible
// (it's a PUT, not a POST).
func (s *PaymentLinksService) Update(ctx context.Context, id int, params *PaymentLinkUpdateParams) (*PaymentLink, error) {
	if params == nil {
		params = &PaymentLinkUpdateParams{}
	}
	body, _, err := s.client.call(ctx, http.MethodPut, fmt.Sprintf("/payment-links/%d", id), nil, params, "")
	if err != nil {
		return nil, err
	}
	var out paymentLinkResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("asher: decoding response: %w", err)
	}
	return &out.PaymentLink, nil
}

// Deactivate deactivates a payment link so it can no longer accept payments.
// Requires the payment_links:write scope. This endpoint is not idempotency-key
// eligible (it's a PUT, not a POST).
func (s *PaymentLinksService) Deactivate(ctx context.Context, id int) error {
	_, _, err := s.client.call(ctx, http.MethodPut, fmt.Sprintf("/payment-links/%d/deactivate", id), nil, nil, "")
	return err
}
