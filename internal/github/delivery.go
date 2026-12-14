package github

import (
	"errors"

	"github.com/amasok/yugao/internal/termsafe"
)

// ErrInvalid is an argument refused before anything is sent (not of its form): sending it
// again would be refused again.
var ErrInvalid = errors.New("github: not of its form")

// TransportError is a request that got no answer: the connection failed or was cut, or
// the time ran out. Sent tells whether the request was written before that: when it was
// not, GitHub never saw it; when it was, GitHub may have done it.
type TransportError struct {
	Sent bool
	Err  error
}

func (e *TransportError) Error() string { return "github: " + termsafe.ErrorText(e.Err).String() }

func (e *TransportError) Unwrap() error { return e.Err }

// Delivery is what an error of a call says of whether GitHub did what was asked.
type Delivery int

const (
	// Unknown: GitHub may have done it (the answer was lost, a 5xx, an answer not of its
	// form, an error of no GraphQL type in an answer of 200). A create is looked for
	// before it is sent again.
	Unknown Delivery = iota
	// NotReached: GitHub surely did not do it and may later (not connected, the request
	// was never written, a rate limit). Trying again is safe and is not counted.
	NotReached
	// Refused: GitHub answered and did not do it (a 4xx, an error of a GraphQL type), or
	// it was refused before being sent (ErrInvalid). The same request would be refused
	// again.
	Refused
)

func (d Delivery) String() string {
	switch d {
	case NotReached:
		return "not reached"
	case Refused:
		return "refused"
	}
	return "unknown"
}

// DeliveryOf reads err, a call's error (not nil), as a Delivery.
func DeliveryOf(err error) Delivery {
	var te *TransportError
	var rl *RateLimitedError
	var ae *APIError
	switch {
	case errors.As(err, &te):
		if te.Sent {
			return Unknown
		}
		return NotReached
	case errors.As(err, &rl):
		return NotReached
	case errors.Is(err, ErrInvalid), errors.Is(err, ErrUnauthorized):
		return Refused
	case errors.As(err, &ae):
		if ae.Refused {
			return Refused
		}
		return Unknown
	}
	return Unknown
}
