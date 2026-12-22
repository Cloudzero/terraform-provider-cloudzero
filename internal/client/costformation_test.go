//  SPDX-FileCopyrightText: Copyright (c) CloudZero, Inc. or its affiliates. All Rights Reserved.
//  SPDX-License-Identifier: Apache-2.0

package client

import (
	"context"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCreateCostFormationDefinitionVersion_Publish(t *testing.T) {
	const yamlBody = "Dimensions:\n  Environment:\n    Name: Environment\n"

	var (
		gotMethod       string
		gotPath         string
		gotNamespace    string
		gotValidateOnly string
		gotContentType  string
		gotAuth         string
		gotBody         string
	)

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod = r.Method
		gotPath = r.URL.Path
		gotNamespace = r.URL.Query().Get("namespace")
		gotValidateOnly = r.URL.Query().Get("validate_only")
		gotContentType = r.Header.Get("Content-Type")
		gotAuth = r.Header.Get("Authorization")
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)

		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"version":{"version":"4","last_updated":"1710950400","last_updated_by":"api-key-id-abc123","uri":"https://example.s3.amazonaws.com/v4.cfdl"}}`))
	}))
	t.Cleanup(srv.Close)

	v, err := testClient(srv.URL).CreateCostFormationDefinitionVersion(context.Background(), yamlBody, CreateCostFormationDefinitionVersionOptions{
		Namespace: "platform",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}

	if gotMethod != http.MethodPost {
		t.Errorf("method = %q, want POST", gotMethod)
	}
	if gotPath != "/v2/costformation/definition/versions" {
		t.Errorf("path = %q, want /v2/costformation/definition/versions", gotPath)
	}
	if gotNamespace != "platform" {
		t.Errorf("namespace = %q, want platform", gotNamespace)
	}
	if gotValidateOnly != "" {
		t.Errorf("validate_only = %q, want empty", gotValidateOnly)
	}
	if gotContentType != "text/plain" {
		t.Errorf("Content-Type = %q, want text/plain", gotContentType)
	}
	if gotAuth != "key" {
		t.Errorf("Authorization = %q, want bare key", gotAuth)
	}
	if gotBody != yamlBody {
		t.Errorf("body = %q, want %q", gotBody, yamlBody)
	}
	if v.Version != "4" || v.LastUpdated != "1710950400" || v.LastUpdatedBy != "api-key-id-abc123" || v.URI != "https://example.s3.amazonaws.com/v4.cfdl" {
		t.Errorf("got version = %+v", v)
	}
}

func TestValidateCostFormationDefinition(t *testing.T) {
	cases := []struct {
		name     string
		respBody string
	}{
		{"empty 200 body", ""},
		{"empty JSON object", "{}"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			var gotQuery string
			var gotContentType string

			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				gotQuery = r.URL.RawQuery
				gotContentType = r.Header.Get("Content-Type")
				w.WriteHeader(http.StatusOK)
				_, _ = w.Write([]byte(tc.respBody))
			}))
			t.Cleanup(srv.Close)

			err := testClient(srv.URL).ValidateCostFormationDefinition(context.Background(), "Dimensions: {}", CreateCostFormationDefinitionVersionOptions{})
			if err != nil {
				t.Fatalf("unexpected error: %v", err)
			}
			if gotQuery != "validate_only=true" {
				t.Errorf("query = %q, want validate_only=true", gotQuery)
			}
			if gotContentType != "text/plain" {
				t.Errorf("Content-Type = %q, want text/plain", gotContentType)
			}
		})
	}
}

func TestCreateCostFormationDefinitionVersion_DSLErrors(t *testing.T) {
	cases := []struct {
		name       string
		statusCode int
		body       string
		wantSubstr []string
	}{
		{
			name:       "top-level errors array",
			statusCode: http.StatusUnprocessableEntity,
			body:       `{"errors":[{"error":"Unknown rule type","value":"BadType","path":["Dimensions","Env","Rules","0","Type"]},{"error":"Missing required field","value":"","path":["Dimensions","Team"]}]}`,
			wantSubstr: []string{
				"CostFormation validation failed (HTTP 422)",
				`[Dimensions.Env.Rules.0.Type] Unknown rule type (value: "BadType")`,
				"[Dimensions.Team] Missing required field",
			},
		},
		{
			name:       "nested error.errors array",
			statusCode: http.StatusUnprocessableEntity,
			body:       `{"error":{"message":"Invalid CostFormation definition","type":"ValidationError","errors":[{"error":"Invalid source","value":"Tag:Bad","path":["Dimensions","Env","Rules",0,"Source"]}]}}`,
			wantSubstr: []string{
				"CostFormation validation failed (HTTP 422): Invalid CostFormation definition",
				`[Dimensions.Env.Rules.0.Source] Invalid source (value: "Tag:Bad")`,
			},
		},
		{
			name:       "large error body not truncated at 512 bytes",
			statusCode: http.StatusBadRequest,
			body:       `{"errors":[{"error":"` + strings.Repeat("a", 600) + `","value":"v1","path":["Dimensions","Big"]},{"error":"second error","value":"v2","path":["Dimensions","Second"]}]}`,
			wantSubstr: []string{
				"CostFormation validation failed (HTTP 400)",
				`[Dimensions.Second] second error (value: "v2")`,
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(tc.statusCode)
				_, _ = w.Write([]byte(tc.body))
			}))
			t.Cleanup(srv.Close)

			err := testClient(srv.URL).ValidateCostFormationDefinition(context.Background(), "bad: yaml", CreateCostFormationDefinitionVersionOptions{})
			if err == nil {
				t.Fatal("expected error, got nil")
			}

			var valErr *CostFormationValidationError
			if !errors.As(err, &valErr) {
				t.Fatalf("expected *CostFormationValidationError, got %T: %v", err, err)
			}

			msg := err.Error()
			for _, sub := range tc.wantSubstr {
				if !strings.Contains(msg, sub) {
					t.Errorf("error message %q missing %q", msg, sub)
				}
			}
		})
	}
}

func TestCreateCostFormationDefinitionVersion_NonDSLError(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusForbidden)
		_, _ = w.Write([]byte(`{"message":"Forbidden"}`))
	}))
	t.Cleanup(srv.Close)

	_, err := testClient(srv.URL).CreateCostFormationDefinitionVersion(context.Background(), "Dimensions: {}", CreateCostFormationDefinitionVersionOptions{})
	if err == nil {
		t.Fatal("expected error, got nil")
	}
	var apiErr *CostFormationAPIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusForbidden {
		t.Fatalf("expected *CostFormationAPIError with 403, got %T: %v", err, err)
	}
	if !strings.Contains(err.Error(), "HTTP 403") {
		t.Errorf("got error %q, want HTTP 403", err.Error())
	}
}

func TestListCostFormationDefinitionVersions(t *testing.T) {
	var gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet {
			t.Errorf("method = %q, want GET", r.Method)
		}
		gotQuery = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{
			"pagination": {"page_count": 1, "item_count": 2, "total_count": 2, "cursor": {"next_cursor": null, "previous_cursor": null, "has_next": false, "has_previous": false}},
			"versions": [
				{"version": "3", "last_updated": "1710864000", "last_updated_by": "user-a"},
				{"version": "2", "last_updated": "1710777600", "last_updated_by": "user-b"}
			]
		}`))
	}))
	t.Cleanup(srv.Close)

	resp, err := testClient(srv.URL).ListCostFormationDefinitionVersions(context.Background(), ListCostFormationDefinitionVersionsOptions{
		Namespace: "team-a",
		Limit:     1,
		Cursor:    "cur-1",
		SortKey:   "version",
		SortOrder: "desc",
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	wantQuery := "cursor=cur-1&limit=1&namespace=team-a&sort_key=version&sort_order=desc"
	if gotQuery != wantQuery {
		t.Errorf("query = %q, want %q", gotQuery, wantQuery)
	}
	if len(resp.Versions) != 2 || resp.Versions[0].Version != "3" || resp.Versions[0].LastUpdatedBy != "user-a" {
		t.Errorf("got versions = %+v", resp.Versions)
	}
}

func TestGetCostFormationDefinitionVersion(t *testing.T) {
	var gotPath, gotNamespace string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotNamespace = r.URL.Query().Get("namespace")
		if gotPath == "/v2/costformation/definition/versions/missing" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"version":{"version":"3","last_updated":"1710864000","last_updated_by":"api-key","uri":"https://example.s3.amazonaws.com/v3.cfdl"}}`))
	}))
	t.Cleanup(srv.Close)

	v, err := testClient(srv.URL).GetCostFormationDefinitionVersion(context.Background(), "3", "team-a")
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if gotPath != "/v2/costformation/definition/versions/3" || gotNamespace != "team-a" {
		t.Errorf("got path=%q namespace=%q", gotPath, gotNamespace)
	}
	if v.Version != "3" || v.URI != "https://example.s3.amazonaws.com/v3.cfdl" {
		t.Errorf("got version = %+v", v)
	}

	_, err = testClient(srv.URL).GetCostFormationDefinitionVersion(context.Background(), "missing", "")
	if !IsNotFound(err) {
		t.Errorf("expected NotFoundError, got %v", err)
	}
}

func TestGetLatestCostFormationDefinitionVersion_DirectAndFallback(t *testing.T) {
	t.Run("uses latest endpoint directly", func(t *testing.T) {
		var calls []string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls = append(calls, r.URL.RequestURI())
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"version":{"version":"9","last_updated":"1710999999","last_updated_by":"api-key","uri":"https://example.s3.amazonaws.com/v9.cfdl"}}`))
		}))
		t.Cleanup(srv.Close)

		v, err := testClient(srv.URL).GetLatestCostFormationDefinitionVersion(context.Background(), "team-a")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(calls) != 1 || calls[0] != "/v2/costformation/definition/versions/latest?namespace=team-a" {
			t.Fatalf("calls = %v, want single latest call", calls)
		}
		if v.Version != "9" || v.URI != "https://example.s3.amazonaws.com/v9.cfdl" {
			t.Errorf("got version = %+v", v)
		}
	})

	t.Run("falls back to list endpoint when latest returns 404", func(t *testing.T) {
		var calls []string
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			calls = append(calls, r.URL.RequestURI())
			w.Header().Set("Content-Type", "application/json")
			switch r.URL.Path {
			case "/v2/costformation/definition/versions/latest":
				w.WriteHeader(http.StatusNotFound)
			case "/v2/costformation/definition/versions":
				_, _ = w.Write([]byte(`{"versions":[{"version":"8","last_updated":"1710900000","last_updated_by":"user-a"}]}`))
			case "/v2/costformation/definition/versions/8":
				_, _ = w.Write([]byte(`{"version":{"version":"8","last_updated":"1710900000","last_updated_by":"user-a","uri":"https://example.s3.amazonaws.com/v8.cfdl"}}`))
			default:
				w.WriteHeader(http.StatusNotFound)
			}
		}))
		t.Cleanup(srv.Close)

		v, err := testClient(srv.URL).GetLatestCostFormationDefinitionVersion(context.Background(), "team-a")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if len(calls) != 3 {
			t.Fatalf("calls = %v, want latest -> list -> get version 8", calls)
		}
		if calls[1] != "/v2/costformation/definition/versions?limit=1&namespace=team-a&sort_key=version&sort_order=desc" {
			t.Errorf("list call = %q", calls[1])
		}
		if v.Version != "8" || v.URI != "https://example.s3.amazonaws.com/v8.cfdl" {
			t.Errorf("got version = %+v", v)
		}
	})
}

func TestDownloadCostFormationDefinition(t *testing.T) {
	t.Run("downloads YAML over https without CloudZero headers", func(t *testing.T) {
		const wantYAML = "Dimensions:\n  Environment:\n    Name: Environment\n"
		var gotAuth, gotTestKey, gotIdemKey string

		uriSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			gotAuth = r.Header.Get("Authorization")
			gotTestKey = r.Header.Get("cloudzero-test-key")
			gotIdemKey = r.Header.Get("cloudzero-idempotency-key")
			_, _ = w.Write([]byte(wantYAML))
		}))
		t.Cleanup(uriSrv.Close)

		c := New("https://api.cloudzero.com", "secret-api-key", "secret-test-key", "test", WithHTTPTransport(dialTo(uriSrv)))

		got, err := c.DownloadCostFormationDefinition(context.Background(), downloadHost+"/v4.cfdl?X-Amz-Signature=abc123")
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != wantYAML {
			t.Errorf("got = %q, want %q", got, wantYAML)
		}
		if gotAuth != "" {
			t.Errorf("Authorization header must not be sent, got %q", gotAuth)
		}
		if gotTestKey != "" {
			t.Errorf("cloudzero-test-key header must not be sent, got %q", gotTestKey)
		}
		if gotIdemKey != "" {
			t.Errorf("cloudzero-idempotency-key header must not be sent, got %q", gotIdemKey)
		}
	})

	t.Run("rejects non-https URI without leaking URL", func(t *testing.T) {
		c := testClient("https://api.cloudzero.com")
		for _, badURL := range []string{
			"http://example.s3.amazonaws.com/v4.cfdl?X-Amz-Signature=secret-sig",
			"file:///etc/passwd?token=secret-sig",
			"/relative/path?token=secret-sig",
		} {
			_, err := c.DownloadCostFormationDefinition(context.Background(), badURL)
			if err == nil {
				t.Fatalf("expected error for %q, got nil", badURL)
			}
			if strings.Contains(err.Error(), "secret-sig") {
				t.Errorf("error leaked query/signature: %q", err.Error())
			}
		}
	})

	t.Run("returns status code on failure without leaking full URL", func(t *testing.T) {
		uriSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusForbidden)
			_, _ = w.Write([]byte("AccessDenied"))
		}))
		t.Cleanup(uriSrv.Close)

		c := New("https://api.cloudzero.com", "key", "", "test", WithHTTPTransport(dialTo(uriSrv)))

		_, err := c.DownloadCostFormationDefinition(context.Background(), downloadHost+"/v4.cfdl?X-Amz-Signature=top-secret-signature")
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		if !strings.Contains(err.Error(), "403") {
			t.Errorf("expected HTTP 403 in error, got %q", err.Error())
		}
		if strings.Contains(err.Error(), "top-secret-signature") || strings.Contains(err.Error(), downloadHost) {
			t.Errorf("error must not leak full URL or signature, got %q", err.Error())
		}
	})

	t.Run("rejects body larger than 10 MB", func(t *testing.T) {
		uriSrv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			_, _ = w.Write([]byte(strings.Repeat("a", maxCostFormationDefinitionBytes+1)))
		}))
		t.Cleanup(uriSrv.Close)

		c := New("https://api.cloudzero.com", "key", "", "test", WithHTTPTransport(dialTo(uriSrv)))

		_, err := c.DownloadCostFormationDefinition(context.Background(), downloadHost+"/huge.cfdl")
		if err == nil {
			t.Fatal("expected oversized body error, got nil")
		}
		if !strings.Contains(err.Error(), "10 MB") {
			t.Errorf("expected 10 MB error, got %q", err.Error())
		}
	})
}

// downloadHost is the DNS name used for signed-URL downloads in tests. It is valid for the
// httptest TLS certificate, and dialTo routes it to the test server.
const downloadHost = "https://example.com"

func dialTo(srv *httptest.Server) http.RoundTripper {
	tr := srv.Client().Transport.(*http.Transport).Clone()
	addr := srv.Listener.Addr().String()
	dialer := &net.Dialer{}
	tr.DialContext = func(ctx context.Context, network, address string) (net.Conn, error) {
		if address == "example.com:443" {
			address = addr
		}
		return dialer.DialContext(ctx, network, address)
	}
	return tr
}

func TestDownloadCostFormationDefinition_RejectsUnsafeURLs(t *testing.T) {
	c := testClient("https://api.cloudzero.com")
	for _, badURL := range []string{
		"https://127.0.0.1/v4.cfdl?sig=secret-sig",
		"https://10.0.0.5/v4.cfdl?sig=secret-sig",
		"https://[::1]/v4.cfdl?sig=secret-sig",
		"https://user:pass@example.com/v4.cfdl?sig=secret-sig",
		"https://example.com:8443/v4.cfdl?sig=secret-sig",
	} {
		_, err := c.DownloadCostFormationDefinition(context.Background(), badURL)
		if err == nil {
			t.Errorf("expected error for %q, got nil", badURL)
			continue
		}
		if strings.Contains(err.Error(), "secret-sig") || strings.Contains(err.Error(), "pass") {
			t.Errorf("error leaked URL content: %q", err.Error())
		}
	}
}

func TestDownloadCostFormationDefinition_Redirects(t *testing.T) {
	const wantYAML = "a: 1\n"

	t.Run("follows a redirect within the same host", func(t *testing.T) {
		srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path == "/start" {
				http.Redirect(w, r, "https://example.com/final", http.StatusFound)
				return
			}
			_, _ = w.Write([]byte(wantYAML))
		}))
		t.Cleanup(srv.Close)

		c := New("https://api.cloudzero.com", "key", "", "test", WithHTTPTransport(dialTo(srv)))
		got, err := c.DownloadCostFormationDefinition(context.Background(), downloadHost+"/start")
		if err != nil || got != wantYAML {
			t.Fatalf("got %q, err %v", got, err)
		}
	})

	for name, target := range map[string]string{
		"another host":     "https://evil.example.org/final",
		"an IP literal":    "https://127.0.0.1/final",
		"a non-443 port":   "https://example.com:8443/final",
		"a plain http URL": "http://example.com/final",
	} {
		t.Run("blocks a redirect to "+name, func(t *testing.T) {
			srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				http.Redirect(w, r, target, http.StatusFound)
			}))
			t.Cleanup(srv.Close)

			c := New("https://api.cloudzero.com", "key", "", "test", WithHTTPTransport(dialTo(srv)))
			if _, err := c.DownloadCostFormationDefinition(context.Background(), downloadHost+"/start"); err == nil {
				t.Fatal("expected redirect to be blocked, got nil")
			}
		})
	}
}

func TestValidationErrorIsTruncated(t *testing.T) {
	errs := make([]CostFormationDSLError, 2000)
	for i := range errs {
		errs[i] = CostFormationDSLError{Error: strings.Repeat("x", 100), Path: []string{"a", "b"}}
	}
	msg := (&CostFormationValidationError{StatusCode: 422, Errors: errs}).Error()
	if len(msg) > maxErrorTextBytes+64 {
		t.Errorf("message length = %d, want at most about %d", len(msg), maxErrorTextBytes)
	}
}
