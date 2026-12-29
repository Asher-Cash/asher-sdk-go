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

// Customer represents a buyer who has paid (or been recorded as paying) a
// merchant.
type Customer struct {
	ID         int     `json:"id"`
	Email      string  `json:"email"`
	Name       *string `json:"name"`
	Phone      *string `json:"phone"`
	Notes      *string `json:"notes"`
	TotalSpent float64 `json:"total_spent"`
	// TotalSpentLocal is the total in your account's currency. Nil when no
	// payment has a local value.
	TotalSpentLocal   *float64   `json:"total_spent_local"`
	TransactionCount  int        `json:"transaction_count"`
	LastTransactionAt *time.Time `json:"last_transaction_at"`
	CreatedAt         time.Time  `json:"created_at"`
}

// CustomerList is one page of Customer results.
type CustomerList struct {
	// Data holds the customers on this page.
	Data []Customer
	// Total is the grand total of customers matching the query, across all
	// pages (not just the count in Data).
	Total int
}

// CustomerListParams are the optional filter/pagination params for
// CustomersService.List. A nil *CustomerListParams uses server defaults.
type CustomerListParams struct {
	// Page is the 1-indexed page number. Defaults to 1 if <= 0.
	Page int
	// Limit is the page size, up to 100. Defaults to 20 if <= 0.
	Limit int
	// Search, if set, matches against name/email/phone.
	Search string
}

func (p *CustomerListParams) values() url.Values {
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
	if p.Search != "" {
		v.Set("search", p.Search)
	}
	return v
}

// CustomerCreateParams are the fields accepted when creating a customer.
type CustomerCreateParams struct {
	Name string `json:"name,omitempty"`
	// Email is required.
	Email string `json:"email"`
	Phone string `json:"phone,omitempty"`
	Notes string `json:"notes,omitempty"`

	// IdempotencyKey, if set, is sent as the Idempotency-Key header instead
	// of an auto-generated UUID v4. Not sent as part of the JSON body.
	IdempotencyKey string `json:"-"`
}

// CustomerUpdateParams are the parameters for CustomersService.Update. An
// update replaces the whole record: any field left empty is cleared, so set
// the current value of every field you want to keep.
type CustomerUpdateParams struct {
	Name string `json:"name,omitempty"`
	// Email is required.
	Email string `json:"email"`
	Phone string `json:"phone,omitempty"`
	Notes string `json:"notes,omitempty"`
}

// CustomersService handles operations on the /v1/customers resource. Access
// it via Client.Customers.
type CustomersService struct {
	client *Client
}

type customerListResponse struct {
	Status    bool       `json:"status"`
	Message   string     `json:"message"`
	Total     int        `json:"total"`
	Customers []Customer `json:"customers"`
}

type customerResponse struct {
	Status   bool     `json:"status"`
	Message  string   `json:"message"`
	Customer Customer `json:"customer"`
}

// List returns one page of customers. Requires the customers:read scope.
func (s *CustomersService) List(ctx context.Context, params *CustomerListParams) (*CustomerList, error) {
	body, _, err := s.client.call(ctx, http.MethodGet, "/customers", params.values(), nil, "")
	if err != nil {
		return nil, err
	}
	var out customerListResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("asher: decoding response: %w", err)
	}
	return &CustomerList{Data: out.Customers, Total: out.Total}, nil
}

// ListAutoPaging walks every page of customers matching params (starting
// from params.Page, or page 1 if params is nil), invoking fn once per
// customer. It stops and returns nil as soon as an empty page is returned by
// the server, or returns the first error encountered from either the
// underlying List call or fn itself.
func (s *CustomersService) ListAutoPaging(ctx context.Context, params *CustomerListParams, fn func(Customer) error) error {
	p := CustomerListParams{}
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

// Create creates a new customer record. Requires the customers:write scope.
// This is a mutating (POST) request: if params.IdempotencyKey is empty, a
// UUID v4 is auto-generated and sent as the Idempotency-Key header.
func (s *CustomersService) Create(ctx context.Context, params *CustomerCreateParams) (*Customer, error) {
	if params == nil {
		params = &CustomerCreateParams{}
	}
	body, _, err := s.client.call(ctx, http.MethodPost, "/customers", nil, params, params.IdempotencyKey)
	if err != nil {
		return nil, err
	}
	var out customerResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("asher: decoding response: %w", err)
	}
	return &out.Customer, nil
}

// Update replaces a customer record: any field left empty in params is
// cleared. Requires the customers:write scope. This endpoint is not
// idempotency-key eligible (it's a PUT, not a POST).
func (s *CustomersService) Update(ctx context.Context, id int, params *CustomerUpdateParams) (*Customer, error) {
	if params == nil {
		params = &CustomerUpdateParams{}
	}
	body, _, err := s.client.call(ctx, http.MethodPut, fmt.Sprintf("/customers/%d", id), nil, params, "")
	if err != nil {
		return nil, err
	}
	var out customerResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("asher: decoding response: %w", err)
	}
	return &out.Customer, nil
}
