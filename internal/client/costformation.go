//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package client

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const maxCostFormationDefinitionBytes = 10 * 1024 * 1024

// CostFormationDefinitionVersion represents a published CloudZero CostFormation definition version.
type CostFormationDefinitionVersion struct {
	Version       string `json:"version"`
	LastUpdated   string `json:"last_updated,omitempty"`
	LastUpdatedBy string `json:"last_updated_by,omitempty"`
	URI           string `json:"uri,omitempty"`
}

type costFormationDefinitionVersionResponse struct {
	Version CostFormationDefinitionVersion `json:"version"`
}

// CostFormationPaginationCursor holds cursor metadata for paginated CostFormation responses.
type CostFormationPaginationCursor struct {
	NextCursor     *string `json:"next_cursor"`
	PreviousCursor *string `json:"previous_cursor"`
	HasNext        bool    `json:"has_next"`
	HasPrevious    bool    `json:"has_previous"`
}

// CostFormationPagination holds pagination metadata for CostFormation version listings.
type CostFormationPagination struct {
	PageCount  int                           `json:"page_count"`
	ItemCount  int                           `json:"item_count"`
	TotalCount int                           `json:"total_count"`
	Cursor     CostFormationPaginationCursor `json:"cursor"`
}

// ListCostFormationDefinitionVersionsResponse is the response from GET /v2/costformation/definition/versions.
type ListCostFormationDefinitionVersionsResponse struct {
	Pagination CostFormationPagination          `json:"pagination"`
	Versions   []CostFormationDefinitionVersion `json:"versions"`
}

// CreateCostFormationDefinitionVersionOptions configures POST /v2/costformation/definition/versions.
type CreateCostFormationDefinitionVersionOptions struct {
	Namespace      string
	ValidateOnly   bool
	IdempotencyKey string
}

// ListCostFormationDefinitionVersionsOptions configures GET /v2/costformation/definition/versions.
type ListCostFormationDefinitionVersionsOptions struct {
	Namespace string
	Limit     int
	Cursor    string
	SortKey   string
	SortOrder string
}

// CostFormationAPIError is returned for non-2xx CostFormation API responses
// that do not contain structured DSL validation errors.
type CostFormationAPIError struct {
	StatusCode int
	Body       []byte
}

func (e *CostFormationAPIError) Error() string {
	return fmt.Sprintf("HTTP %d: %s", e.StatusCode, sanitizeErrBody(e.Body))
}

// CostFormationDSLError describes a single validation error in a CostFormation YAML definition.
type CostFormationDSLError struct {
	Error string
	Value string
	Path  []string
}

// CostFormationValidationError is returned when the API rejects a CostFormation definition with DSL errors.
type CostFormationValidationError struct {
	StatusCode int
	Message    string
	Errors     []CostFormationDSLError
}

func (e *CostFormationValidationError) Error() string {
	var b strings.Builder
	fmt.Fprintf(&b, "CostFormation validation failed (HTTP %d)", e.StatusCode)
	if e.Message != "" {
		fmt.Fprintf(&b, ": %s", sanitizeControlChars(e.Message))
	}
	for _, item := range e.Errors {
		b.WriteString("\n  - ")
		if len(item.Path) > 0 {
			fmt.Fprintf(&b, "[%s] ", sanitizeControlChars(strings.Join(item.Path, ".")))
		}
		b.WriteString(sanitizeControlChars(item.Error))
		if item.Value != "" {
			fmt.Fprintf(&b, " (value: %q)", sanitizeControlChars(item.Value))
		}
	}
	return b.String()
}

type rawDSLError struct {
	Error string          `json:"error"`
	Value json.RawMessage `json:"value"`
	Path  json.RawMessage `json:"path"`
}

type rawDSLErrorResponse struct {
	Errors []rawDSLError `json:"errors"`
	Error  *struct {
		Message string        `json:"message"`
		Type    string        `json:"type"`
		Errors  []rawDSLError `json:"errors"`
	} `json:"error"`
}

func costFormationHTTPError(statusCode int, body []byte) error {
	if statusCode == http.StatusNotFound {
		return &NotFoundError{Message: sanitizeErrBody(body)}
	}

	var parsed rawDSLErrorResponse
	if jsonErr := json.Unmarshal(body, &parsed); jsonErr == nil {
		rawErrors := parsed.Errors
		message := ""
		if parsed.Error != nil {
			message = parsed.Error.Message
			if len(rawErrors) == 0 {
				rawErrors = parsed.Error.Errors
			}
		}

		if len(rawErrors) > 0 {
			dslErrors := make([]CostFormationDSLError, 0, len(rawErrors))
			for _, item := range rawErrors {
				dslErrors = append(dslErrors, CostFormationDSLError{
					Error: item.Error,
					Value: decodeDSLValue(item.Value),
					Path:  decodeDSLPath(item.Path),
				})
			}

			return &CostFormationValidationError{
				StatusCode: statusCode,
				Message:    message,
				Errors:     dslErrors,
			}
		}
	}

	return &CostFormationAPIError{StatusCode: statusCode, Body: body}
}

func decodeDSLValue(raw json.RawMessage) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	var s string
	if err := json.Unmarshal(raw, &s); err == nil {
		return s
	}
	return trimmed
}

func decodeDSLPath(raw json.RawMessage) []string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return nil
	}
	var parts []string
	if err := json.Unmarshal(raw, &parts); err == nil {
		return parts
	}
	var anyParts []any
	if err := json.Unmarshal(raw, &anyParts); err == nil {
		out := make([]string, 0, len(anyParts))
		for _, p := range anyParts {
			out = append(out, fmt.Sprint(p))
		}
		return out
	}
	var single string
	if err := json.Unmarshal(raw, &single); err == nil && single != "" {
		return []string{single}
	}
	return nil
}

func sanitizeControlChars(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) || r == '\t' {
			return r
		}
		return -1
	}, s)
}

func costFormationVersionsPath(params url.Values) string {
	const base = "/v2/costformation/definition/versions"
	if encoded := params.Encode(); encoded != "" {
		return base + "?" + encoded
	}
	return base
}

func costFormationVersionPath(version, namespace string) string {
	path := "/v2/costformation/definition/versions/" + url.PathEscape(version)
	if namespace != "" {
		params := url.Values{}
		params.Set("namespace", namespace)
		return path + "?" + params.Encode()
	}
	return path
}

// SetHTTPTransport overrides the underlying HTTP transport on the client.
func (c *Client) SetHTTPTransport(rt http.RoundTripper) {
	c.httpClient.Transport = rt
}

func (c *Client) doCostFormationPost(ctx context.Context, path string, bodyBytes []byte, idempotencyKey string, result interface{}) error {
	var lastErr error
	var lastResp *http.Response
	for attempt := 0; attempt <= c.maxRetries; attempt++ {
		if attempt > 0 {
			delay := retryDelay(lastResp, attempt, c.retryBase, c.retryMax)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay):
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.host+path, bytes.NewReader(bodyBytes))
		if err != nil {
			return fmt.Errorf("creating request: %w", err)
		}

		// CloudZero uses bare API key — no "Bearer" prefix
		req.Header.Set("Authorization", c.apiKey)
		req.Header.Set("Content-Type", "text/plain")
		req.Header.Set("User-Agent", c.userAgent)
		if c.testKey != "" {
			req.Header.Set("cloudzero-test-key", c.testKey)
		}
		if idempotencyKey != "" {
			req.Header.Set("cloudzero-idempotency-key", idempotencyKey)
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			// POST is non-idempotent: only retry if the connection was never established.
			if !isDialError(err) {
				return fmt.Errorf("sending request: %w", err)
			}
			lastErr = err
			lastResp = nil
			continue
		}

		respBody, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		_ = resp.Body.Close()
		if err != nil {
			return fmt.Errorf("reading response: %w", err)
		}

		switch {
		case resp.StatusCode == http.StatusTooManyRequests:
			lastErr = costFormationHTTPError(resp.StatusCode, respBody)
			lastResp = resp
			continue
		case resp.StatusCode >= 400:
			return costFormationHTTPError(resp.StatusCode, respBody)
		}

		if result != nil {
			if err := json.Unmarshal(respBody, result); err != nil {
				return fmt.Errorf("unmarshaling response: %w", err)
			}
		}

		return nil
	}

	return fmt.Errorf("max retries exceeded: %w", lastErr)
}

func (c *Client) doCostFormationGet(ctx context.Context, path string, result interface{}) error {
	var lastErr error
	var lastResp *http.Response
	for attempt := 0; attempt <= c.maxRetries; attempt++ {
		if attempt > 0 {
			delay := retryDelay(lastResp, attempt, c.retryBase, c.retryMax)
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(delay):
			}
		}

		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.host+path, nil)
		if err != nil {
			return fmt.Errorf("creating request: %w", err)
		}

		req.Header.Set("Authorization", c.apiKey)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("User-Agent", c.userAgent)
		if c.testKey != "" {
			req.Header.Set("cloudzero-test-key", c.testKey)
		}

		resp, err := c.httpClient.Do(req)
		if err != nil {
			lastErr = err
			lastResp = nil
			continue
		}

		respBody, err := io.ReadAll(io.LimitReader(resp.Body, 64*1024))
		_ = resp.Body.Close()
		if err != nil {
			return fmt.Errorf("reading response: %w", err)
		}

		switch {
		case resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500:
			lastErr = costFormationHTTPError(resp.StatusCode, respBody)
			lastResp = resp
			continue
		case resp.StatusCode >= 400:
			return costFormationHTTPError(resp.StatusCode, respBody)
		}

		if result != nil {
			if err := json.Unmarshal(respBody, result); err != nil {
				return fmt.Errorf("unmarshaling response: %w", err)
			}
		}

		return nil
	}

	return fmt.Errorf("max retries exceeded: %w", lastErr)
}

func shouldFallbackToList(err error) bool {
	if IsNotFound(err) {
		return true
	}
	var apiErr *CostFormationAPIError
	if errors.As(err, &apiErr) {
		return apiErr.StatusCode == http.StatusBadRequest || apiErr.StatusCode == http.StatusUnprocessableEntity
	}
	var valErr *CostFormationValidationError
	if errors.As(err, &valErr) {
		return valErr.StatusCode == http.StatusBadRequest || valErr.StatusCode == http.StatusUnprocessableEntity
	}
	return false
}

// ValidateCostFormationDefinition validates a CostFormation YAML definition without publishing a version.
func (c *Client) ValidateCostFormationDefinition(ctx context.Context, definition string, opts CreateCostFormationDefinitionVersionOptions) error {
	opts.ValidateOnly = true
	_, err := c.CreateCostFormationDefinitionVersion(ctx, definition, opts)
	return err
}

// CreateCostFormationDefinitionVersion validates or publishes a CostFormation YAML definition version.
func (c *Client) CreateCostFormationDefinitionVersion(ctx context.Context, definition string, opts CreateCostFormationDefinitionVersionOptions) (*CostFormationDefinitionVersion, error) {
	params := url.Values{}
	if opts.ValidateOnly {
		params.Set("validate_only", "true")
	}
	if opts.Namespace != "" {
		params.Set("namespace", opts.Namespace)
	}

	var result interface{}
	var resp costFormationDefinitionVersionResponse
	if !opts.ValidateOnly {
		result = &resp
	}

	if err := c.doCostFormationPost(ctx, costFormationVersionsPath(params), []byte(definition), opts.IdempotencyKey, result); err != nil {
		return nil, err
	}
	if opts.ValidateOnly {
		return nil, nil
	}
	return &resp.Version, nil
}

// ListCostFormationDefinitionVersions lists published CostFormation definition versions.
func (c *Client) ListCostFormationDefinitionVersions(ctx context.Context, opts ListCostFormationDefinitionVersionsOptions) (*ListCostFormationDefinitionVersionsResponse, error) {
	params := url.Values{}
	if opts.Limit > 0 {
		params.Set("limit", strconv.Itoa(opts.Limit))
	}
	if opts.Cursor != "" {
		params.Set("cursor", opts.Cursor)
	}
	if opts.Namespace != "" {
		params.Set("namespace", opts.Namespace)
	}
	if opts.SortKey != "" {
		params.Set("sort_key", opts.SortKey)
	}
	if opts.SortOrder != "" {
		params.Set("sort_order", opts.SortOrder)
	}

	var resp ListCostFormationDefinitionVersionsResponse
	if err := c.doCostFormationGet(ctx, costFormationVersionsPath(params), &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// GetCostFormationDefinitionVersion fetches a single CostFormation definition version (or "latest").
func (c *Client) GetCostFormationDefinitionVersion(ctx context.Context, version, namespace string) (*CostFormationDefinitionVersion, error) {
	var resp costFormationDefinitionVersionResponse
	if err := c.doCostFormationGet(ctx, costFormationVersionPath(version, namespace), &resp); err != nil {
		return nil, err
	}
	return &resp.Version, nil
}

// GetLatestCostFormationDefinitionVersion fetches the latest published version for a namespace,
// requesting version "latest" first and falling back to the list endpoint if needed.
func (c *Client) GetLatestCostFormationDefinitionVersion(ctx context.Context, namespace string) (*CostFormationDefinitionVersion, error) {
	v, err := c.GetCostFormationDefinitionVersion(ctx, "latest", namespace)
	if err == nil {
		return v, nil
	}
	if !shouldFallbackToList(err) {
		return nil, err
	}

	listResp, listErr := c.ListCostFormationDefinitionVersions(ctx, ListCostFormationDefinitionVersionsOptions{
		Namespace: namespace,
		Limit:     1,
		SortKey:   "version",
		SortOrder: "desc",
	})
	if listErr != nil {
		return nil, listErr
	}
	if len(listResp.Versions) == 0 {
		return nil, &NotFoundError{Message: "no CostFormation definition versions found"}
	}

	latest := &listResp.Versions[0]
	if latest.URI == "" && latest.Version != "" {
		detailed, detailErr := c.GetCostFormationDefinitionVersion(ctx, latest.Version, namespace)
		if detailErr != nil {
			return nil, detailErr
		}
		return detailed, nil
	}
	return latest, nil
}

// DownloadCostFormationDefinition downloads a CostFormation YAML definition from a version's URI.
// It performs a plain HTTPS GET with no CloudZero headers, enforces a 10 MB body cap, uses the
// client's timeout, and never includes the full URL in returned errors.
func (c *Client) DownloadCostFormationDefinition(ctx context.Context, rawURL string) (string, error) {
	parsed, err := url.Parse(rawURL)
	if err != nil {
		return "", errors.New("invalid CostFormation definition URI")
	}
	if parsed.Scheme != "https" || parsed.Host == "" {
		return "", errors.New("invalid CostFormation definition URI: only https URLs are allowed")
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return "", errors.New("creating CostFormation definition download request failed")
	}

	downloadClient := &http.Client{
		Timeout:   c.httpClient.Timeout,
		Transport: c.httpClient.Transport,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 10 {
				return errors.New("stopped after 10 redirects")
			}
			if req.URL.Scheme != "https" {
				return errors.New("redirect to non-https URL is not allowed")
			}
			return nil
		},
	}

	resp, err := downloadClient.Do(req)
	if err != nil {
		var urlErr *url.Error
		if errors.As(err, &urlErr) {
			return "", fmt.Errorf("downloading CostFormation definition: %w", urlErr.Err)
		}
		return "", fmt.Errorf("downloading CostFormation definition: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return "", fmt.Errorf("downloading CostFormation definition failed with HTTP %d", resp.StatusCode)
	}

	body, err := io.ReadAll(io.LimitReader(resp.Body, maxCostFormationDefinitionBytes+1))
	if err != nil {
		return "", fmt.Errorf("reading CostFormation definition body: %w", err)
	}
	if len(body) > maxCostFormationDefinitionBytes {
		return "", errors.New("downloaded CostFormation definition exceeds the 10 MB limit")
	}

	return string(body), nil
}
