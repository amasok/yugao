package github

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"strings"
)

// The REST API, for what GraphQL does not have (a pull request's artifacts, artifacts.go;
// ADR 0103). It is asked as GraphQL is: with the same token, sent to RESTBase only, with no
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
	Body []byte
	// Next: the answer's Link header names a next page. Only that there is one is read: the
	// URL it gives is not used.
	Next bool
}

// restGet asks GET path (starting with "/", already escaped) with query. The errors are
// those of Query: ErrUnauthorized, *RateLimitedError, *APIError (a status that is not a
// success), ErrTooLarge and *TransportError (a redirect is one: it is not followed).
func (c *Client) restGet(ctx context.Context, path string, query url.Values) (restAnswer, error) {
	u := c.rest + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return restAnswer{}, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("X-GitHub-Api-Version", restVersion)
	req.Header.Set("User-Agent", "yugao")
	resp, err := c.http.Do(req)
	if err != nil {
		return restAnswer{}, &TransportError{Err: err}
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
		return restAnswer{Body: raw, Next: hasNextLink(resp.Header)}, nil
	}
	var body struct {
		Message string `json:"message"`
	}
	_ = json.Unmarshal(raw, &body) // an answer that is not JSON has no message
	switch resp.StatusCode {
	case http.StatusUnauthorized:
		return restAnswer{}, ErrUnauthorized
	case http.StatusForbidden, http.StatusTooManyRequests:
		limit := resp.StatusCode == http.StatusTooManyRequests || strings.Contains(strings.ToLower(body.Message), "rate limit")
		if until, ok := c.waitUntil(resp.Header, limit); ok {
			return restAnswer{}, &RateLimitedError{Until: until}
		}
	}
	return restAnswer{}, &APIError{Status: resp.StatusCode, Message: c.clip(body.Message, maxMessage),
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
