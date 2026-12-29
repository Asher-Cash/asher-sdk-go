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

// FeeBreakdown is how the fee on a payment was worked out, in the payment's
// local currency.
type FeeBreakdown struct {
	// FeeBearer is who paid the fee: "merchant" (you) or "customer".
	FeeBearer   string  `json:"fee_bearer"`
	BaseAmount  float64 `json:"base_amount"`
	PlatformFee float64 `json:"platform_fee"`
	// VATAmount is VAT, charged on the platform fee only.
	VATAmount  float64 `json:"vat_amount"`
	VATPercent float64 `json:"vat_percent"`
	// ProcessingFee is what the customer paid on top of BaseAmount, VAT
	// included, when they bore the fee.
	ProcessingFee float64 `json:"processing_fee"`
	TotalCharged  float64 `json:"total_charged"`
	// MerchantSettlement is what you receive after fees.
	MerchantSettlement float64 `json:"merchant_settlement"`
}

// Transaction represents a completed (or in-progress) payment. Transactions
// are read-only via the public API — they're produced by completed payments,
// not created directly.
type Transaction struct {
	ID     int     `json:"id"`
	Status string  `json:"status"`
	TxHash *string `json:"tx_hash"`
	Amount float64 `json:"amount"`
	// ReceivedAmount is what actually arrived, in the crypto asset. It can
	// differ from Amount.
	ReceivedAmount *float64 `json:"received_amount"`
	AssetID        *string  `json:"asset_id"`
	Network        *string  `json:"network"`
	InvoiceID      *int     `json:"invoice_id"`
	AmountUSD      *float64 `json:"amount_usd"`
	FeeAmount      float64  `json:"fee_amount"`
	CustomerID     *int     `json:"customer_id"`
	// LocalAmount is the amount in LocalCurrency. Nil when no local value was
	// recorded.
	LocalAmount     *float64  `json:"local_amount"`
	FeeCurrency     string    `json:"fee_currency"`
	AssetSymbol     *string   `json:"asset_symbol"`
	AssetNetwork    *string   `json:"asset_network"`
	CustomerEmail   *string   `json:"customer_email"`
	PaymentLinkID   *int      `json:"payment_link_id"`
	LocalCurrency   string    `json:"local_currency"`
	SenderAddress   *string   `json:"sender_address"`
	ReceiverAddress *string   `json:"receiver_address"`
	CreatedAt       time.Time `json:"created_at"`
	// ConversionRate is naira per coin when converted: the quoted rate until
	// sold, then the sale rate. Nil if kept in crypto.
	ConversionRate *float64 `json:"conversion_rate"`
	// ConversionNGN is the naira value the payment was converted to.
	ConversionNGN *float64 `json:"conversion_ngn"`
	// Fees is the fee and VAT breakdown. Nil on older payments.
	Fees *FeeBreakdown `json:"fees"`
}

// TransactionList is one page of Transaction results.
type TransactionList struct {
	// Data holds the transactions on this page.
	Data []Transaction
	// Total is the grand total of transactions matching the query, across
	// all pages (not just the count in Data).
	Total int
}

// TransactionListParams are the optional filter/pagination params for
// TransactionsService.List. A nil *TransactionListParams uses server defaults.
type TransactionListParams struct {
	// Page is the 1-indexed page number. Defaults to 1 if <= 0.
	Page int
	// Limit is the page size, up to 100. Defaults to 20 if <= 0.
	Limit int
	// Status, if set, filters to an exact status match.
	Status string
	// Search, if set, is free-text matched against tx hash/customer/etc.
	Search string
	// DateFrom, if set, is an ISO date string (e.g. "2026-01-01").
	DateFrom string
	// DateTo, if set, is an ISO date string (e.g. "2026-01-31").
	DateTo string
}

func (p *TransactionListParams) values() url.Values {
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
	if p.Search != "" {
		v.Set("search", p.Search)
	}
	if p.DateFrom != "" {
		v.Set("date_from", p.DateFrom)
	}
	if p.DateTo != "" {
		v.Set("date_to", p.DateTo)
	}
	return v
}

// TransactionExportParams are the optional filters for
// TransactionsService.Export. There's no pagination — export always returns
// every matching row.
type TransactionExportParams struct {
	// Status, if set, filters to an exact status match.
	Status string
	// Search, if set, is free-text matched against tx hash/customer/etc.
	Search string
	// DateFrom, if set, is an ISO date string (e.g. "2026-01-01").
	DateFrom string
	// DateTo, if set, is an ISO date string (e.g. "2026-01-31").
	DateTo string
}

func (p *TransactionExportParams) values() url.Values {
	v := url.Values{}
	if p == nil {
		return v
	}
	if p.Status != "" {
		v.Set("status", p.Status)
	}
	if p.Search != "" {
		v.Set("search", p.Search)
	}
	if p.DateFrom != "" {
		v.Set("date_from", p.DateFrom)
	}
	if p.DateTo != "" {
		v.Set("date_to", p.DateTo)
	}
	return v
}

// TransactionsService handles operations on the /v1/transactions resource
// (read-only). Access it via Client.Transactions.
type TransactionsService struct {
	client *Client
}

type transactionListResponse struct {
	Status       bool          `json:"status"`
	Message      string        `json:"message"`
	Total        int           `json:"total"`
	Transactions []Transaction `json:"transactions"`
}

// List returns one page of transactions. Requires the transactions:read scope.
func (s *TransactionsService) List(ctx context.Context, params *TransactionListParams) (*TransactionList, error) {
	body, _, err := s.client.call(ctx, http.MethodGet, "/transactions", params.values(), nil, "")
	if err != nil {
		return nil, err
	}
	var out transactionListResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("asher: decoding response: %w", err)
	}
	return &TransactionList{Data: out.Transactions, Total: out.Total}, nil
}

// ListAutoPaging walks every page of transactions matching params (starting
// from params.Page, or page 1 if params is nil), invoking fn once per
// transaction. It stops and returns nil as soon as an empty page is returned
// by the server, or returns the first error encountered from either the
// underlying List call or fn itself.
func (s *TransactionsService) ListAutoPaging(ctx context.Context, params *TransactionListParams, fn func(Transaction) error) error {
	p := TransactionListParams{}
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

// Export returns a raw CSV file (as bytes) of every transaction matching
// params — there's no pagination on this endpoint. Requires the
// transactions:read scope. The caller decides what to do with the bytes
// (write to a file, parse as CSV, stream to a client response, etc).
func (s *TransactionsService) Export(ctx context.Context, params *TransactionExportParams) ([]byte, error) {
	body, _, err := s.client.call(ctx, http.MethodGet, "/transactions/export", params.values(), nil, "")
	if err != nil {
		return nil, err
	}
	return body, nil
}
