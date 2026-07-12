package asher

import "time"

// Bool returns a pointer to v. Handy for populating pointer fields on
// nullable request params, e.g. &asher.PaymentLinkCreateParams{IsRecurring: asher.Bool(true)}.
func Bool(v bool) *bool { return &v }

// Int returns a pointer to v.
func Int(v int) *int { return &v }

// Float64 returns a pointer to v. Handy for nullable numeric fields such as
// PaymentLinkCreateParams.Amount.
func Float64(v float64) *float64 { return &v }

// String returns a pointer to v.
func String(v string) *string { return &v }

// Time returns a pointer to v.
func Time(v time.Time) *time.Time { return &v }
