package github

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"strings"
	"sync/atomic"
	"time"
)

// The REST API, for what GraphQL does not have (a pull request's artifacts, artifacts.go;
// the merge of a stack, merge_async.go; ADR 0103). It is asked as GraphQL is: with the same
// token, sent to RESTBase only, with no
// redirect followed, and at most MaxResponse of an answer read. A path is made here from
// values checked for their form; no URL in an answer (its Location or Link, its body) is
// ever asked.

// RESTBase is GitHub's REST API, the host of Endpoint. It is not configurable: only the
// tests point a client elsewhere (WithEndpoint).
const RESTBase = "https://api.github.com"

// restVersion is the version of the REST API asked for (X-GitHub-Api-Version).
const restVersion = "2026-03-10"

// restAnswer is a successful answer of the REST API.
type restAnswer struct {
	Status int
	Body   []byte
	// Date is GitHub's time of the answer (zero when it gave none).
	Date time.Time
	// Next: the answer's Link header names a next page. Only that there is one is read: the
	// URL it gives is not used.
	Next bool
}

// restGet asks GET path (starting with "/", already escaped) with query. The errors are
// those of Query: ErrUnauthorized, *RateLimitedError, *APIError (a status that is not a
// success), ErrTooLarge and *TransportError (a redirect is one: it is not followed).
func (c *Client) restGet(ctx context.Context, path string, query url.Values) (restAnswer, error) {
	if len(query) > 0 {
		path += "?" + query.Encode()
	}
	return c.restDo(ctx, http.MethodGet, path, nil)
}

// restPut sends body as JSON with PUT path (starting with "/", already escaped), once: it
// is not sent again here whatever happens. The errors are restGet's; a *TransportError
// says whether the request was written (Sent), when GitHub may have done it.
func (c *Client) restPut(ctx context.Context, path string, body any) (restAnswer, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return restAnswer{}, err
	}
	return c.restDo(ctx, http.MethodPut, path, b)
}

// restPost is restPut with POST: once, too.
func (c *Client) restPost(ctx context.Context, path string, body any) (restAnswer, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return restAnswer{}, err
	}
	return c.restDo(ctx, http.MethodPost, path, b)
}

// restDo sends one request.
func (c *Client) restDo(ctx context.Context, method, path string, body []byte) (restAnswer, error) {
	// Whether the request was written decides what a transport error means, as for Query.
	var wrote atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		WroteRequest: func(httptrace.WroteRequestInfo) { wrote.Store(true) },
	})
	var send io.Reader
	if body != nil {
		send = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.rest+path, send)
	if err != nil {
		return restAnswer{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/vnd.github+json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("X-GitHub-Api-Version", restVersion)
	req.Header.Set("User-Agent", "yugao")
	resp, err := c.http.Do(req)
	if err != nil {
		return restAnswer{}, &TransportError{Sent: wrote.Load(), Err: err}
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxResponse+1))
	if err != nil {
		return restAnswer{}, &TransportError{Sent: true, Err: err}
	}
	if len(raw) > MaxResponse {
		return restAnswer{}, ErrTooLarge
	}
	if resp.StatusCode >= 200 && resp.StatusCode <= 299 {
		date, _ := http.ParseTime(resp.Header.Get("Date"))
		return restAnswer{Status: resp.StatusCode, Body: raw, Date: date, Next: hasNextLink(resp.Header)}, nil
	}
	var said struct {
		Message string `json:"message"`
		// Details has it instead in the refusals of a stack's merge (merge_async.go).
		Details struct {
			Message string `json:"message"`
		} `json:"details"`
	}
	_ = json.Unmarshal(raw, &said) // an answer that is not JSON has no message
	if said.Message == "" {
		said.Message = said.Details.Message
	}
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return restAnswer{}, ErrUnauthorized
	case http.StatusForbidden, http.StatusTooManyRequests:
		limit := resp.StatusCode == http.StatusTooManyRequests || strings.Contains(strings.ToLower(said.Message), "rate limit")
		if until, ok := c.waitUntil(resp.Header, limit); ok {
			return restAnswer{}, &RateLimitedError{Until: until}
		}
	}
	return restAnswer{Status: resp.StatusCode, Body: raw}, &APIError{Status: resp.StatusCode, Message: c.clip(said.Message, maxMessage),
		Refused: resp.StatusCode >= 400 && resp.StatusCode < 500 && resp.StatusCode != http.StatusRequestTimeout}
}

// hasNextLink reports whether a Link header has a rel="next".
func hasNextLink(h http.Header) bool {
	for _, v := range h.Values("Link") {
		for _, part := range strings.Split(v, ",") {
			_, params, _ := strings.Cut(part, ">")
			for _, p := range strings.Split(params, ";") {
				k, val, _ := strings.Cut(strings.TrimSpace(p), "=")
				if strings.EqualFold(k, "rel") && strings.EqualFold(strings.Trim(val, `"`), "next") {
					return true
				}
			}
		}
	}
	return false
}
