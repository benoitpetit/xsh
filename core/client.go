package core

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/benoitpetit/xsh/utils"
)

// Verbose enables detailed logging of HTTP requests and responses
var Verbose = false

// logVerbose prints a message if Verbose mode is enabled
func logVerbose(format string, args ...interface{}) {
	if Verbose {
		fmt.Fprintf(os.Stderr, "[DEBUG] "+format+"\n", args...)
	}
}

// APIError is raised when an API call fails
type APIError struct {
	Message      string
	StatusCode   int
	ResponseData string
}

func (e *APIError) Error() string {
	if e.StatusCode > 0 {
		return fmt.Sprintf("API error (HTTP %d): %s", e.StatusCode, e.Message)
	}
	return fmt.Sprintf("API error: %s", e.Message)
}

// RateLimitError is raised when rate limited
type RateLimitError struct {
	APIError
	RetryAfter time.Duration
	Reset      time.Time
}

// StaleEndpointError is raised when a GraphQL endpoint returns 404 (stale operation ID)
type StaleEndpointError struct {
	APIError
}

// XClient is the HTTP client for Twitter/X GraphQL API
type XClient struct {
	credentials          *AuthCredentials
	account              string
	proxy                string
	client               *http.Client
	authRefreshAttempted bool
	chromeTarget         TLSFingerprintType
	readDelay            float64
	readDelayConfigured  bool
	requestTimeout       time.Duration
	policy               RequestPolicy
	ctx                  context.Context

	// Test hooks
	requestWithOperationHook    func(method, urlStr string, params, jsonData map[string]interface{}, maxRetries int, referer, operation string) (map[string]interface{}, error)
	refreshEndpointsHook        func() error
	refreshEndpointsContextHook func(context.Context, string) error
	invalidateCacheHook         func()
	readDelayHook               func()
	writeDelayHook              func()
	readDelayFunc               func(float64)
}

// SetContext binds command cancellation to requests made by this client.
// Configure it before using the client; a nil context resets it to Background.
func (c *XClient) SetContext(ctx context.Context) {
	if ctx == nil {
		ctx = context.Background()
	}
	c.ctx = ctx
}

func (c *XClient) requestContext() context.Context {
	if c == nil || c.ctx == nil {
		return context.Background()
	}
	return c.ctx
}

func (c *XClient) effectivePolicy() RequestPolicy {
	if c == nil || c.policy.ReadAttempts < 1 || c.policy.MutationAttempts < 1 || c.policy.MaxResponseBytes <= 0 {
		return defaultRequestPolicy()
	}
	return c.policy
}

// NewXClient creates a new XClient with a consistent Chrome fingerprint
func NewXClient(credentials *AuthCredentials, account, proxy string) (*XClient, error) {
	return NewXClientWithRequestConfig(credentials, account, proxy, RequestConfig{
		Delay:            DefaultDelaySec,
		Timeout:          30,
		MaxRetries:       3,
		MaxResponseBytes: defaultMaxResponseBytes,
	})
}

// NewXClientWithRequestConfig creates a client using explicit request settings.
// A configured zero delay is preserved and disables read sleeping.
func NewXClientWithRequestConfig(credentials *AuthCredentials, account, proxy string, request RequestConfig) (*XClient, error) {
	if request.Timeout == 0 {
		request.Timeout = 30
	}
	if request.MaxRetries == 0 {
		request.MaxRetries = 3
	}
	if request.MaxResponseBytes == 0 {
		request.MaxResponseBytes = defaultMaxResponseBytes
	}
	policy, err := RequestPolicyFromConfig(request)
	if err != nil {
		return nil, err
	}
	chromeVersion := BestChromeTarget()

	if Verbose {
		logVerbose("Using Chrome version: %s", chromeVersion)
	}

	return &XClient{
		credentials:         credentials,
		account:             account,
		proxy:               proxy,
		chromeTarget:        chromeVersion,
		readDelay:           request.Delay,
		readDelayConfigured: true,
		requestTimeout:      policy.Timeout,
		policy:              policy,
	}, nil
}

// getCredentials returns cached or loaded credentials
func (c *XClient) getCredentials() (*AuthCredentials, error) {
	if c.credentials == nil {
		creds, err := GetCredentials(c.account)
		if err != nil {
			return nil, err
		}
		c.credentials = creds
	}
	return c.credentials, nil
}

// TryRefreshCredentials attempts to refresh credentials from browser cookies on auth failure.
// Returns true if credentials were successfully refreshed.
// Bhavior for auto-refresh on 401/403.
func (c *XClient) TryRefreshCredentials() bool {
	if c.authRefreshAttempted {
		return false
	}
	c.authRefreshAttempted = true

	logVerbose("Auth failed, attempting to refresh cookies from browser")

	// Use the browser extraction function (registered by browser package)
	creds, browserName, err := tryBrowserExtraction()
	if err != nil || creds == nil || !creds.IsValid() {
		logVerbose("Browser cookie refresh failed: %v", err)
		return false
	}

	// Save refreshed credentials
	account := c.account
	if account == "" {
		account = "default"
	}
	creds.AccountName = account

	if err := SaveAuth(creds, account); err != nil {
		logVerbose("Failed to save refreshed credentials: %v", err)
		return false
	}

	// Reset session to avoid X rejecting the tainted TLS connection
	if c.client != nil {
		c.client.CloseIdleConnections()
		c.client = nil
	}

	// Update credentials in memory
	c.credentials = creds
	logVerbose("Credentials refreshed from %s browser", browserName)
	return true
}

// getHTTPClient returns or creates the HTTP client with uTLS fingerprinting
func (c *XClient) getHTTPClient() (*http.Client, error) {
	if c.client == nil {
		// Use uTLS for advanced TLS fingerprinting
		proxyURL, err := ResolveProxy(c.proxy, os.Getenv)
		if err != nil {
			return nil, err
		}
		proxy := ""
		if proxyURL != nil {
			proxy = proxyURL.String()
		}

		client, err := newUTLSHTTPClient(proxy, c.chromeTarget)
		if err != nil {
			return nil, err
		}
		if c.requestTimeout > 0 {
			client.Timeout = c.requestTimeout
		}
		c.client = client
	}
	return c.client, nil
}

// getHeaders builds request headers with Chrome impersonation
// Uses dynamic headers like Python's implementation for maximum stealth
func (c *XClient) getHeaders() (map[string]string, error) {
	return c.getHeadersWithReferer(BaseURL + "/home")
}

// getHeadersForOperation builds headers for a specific GraphQL operation
// Some operations need x-client-transaction-id (search), others must not have it (write ops)
func (c *XClient) getHeadersForOperation(operation string, referer string) (map[string]string, error) {
	// Use provided referer or default to home
	if referer == "" {
		referer = BaseURL + "/home"
	}

	headers, err := c.getHeadersWithReferer(referer)
	if err != nil {
		return nil, err
	}

	// Write operations: remove x-client-transaction-id (invalid value causes 404)
	if isWriteOperation(operation) {
		delete(headers, "x-client-transaction-id")
	} else if needsTransactionID(operation) {
		// Search operations: add x-client-transaction-id (required)
		headers["x-client-transaction-id"] = generateTransactionID()
	}

	return headers, nil
}

// needsTransactionID returns true for operations that require x-client-transaction-id
func needsTransactionID(operation string) bool {
	ops := map[string]bool{
		"SearchTimeline":         true,
		"HomeTimeline":           true,
		"HomeLatestTimeline":     true,
		"UserTweets":             true,
		"UserTweetsAndReplies":   true,
		"TweetDetail":            true,
		"UserByScreenName":       true,
		"Following":              true,
		"BookmarkSearchTimeline": true,
	}
	return ops[operation]
}

// userAgent returns the User-Agent string for this client
func (c *XClient) userAgent() string {
	return GetUserAgentForVersion(c.chromeTarget)
}

// secChUa returns the sec-ch-ua header for this client
func (c *XClient) secChUa() string {
	return GetSecChUaForVersion(c.chromeTarget)
}

// secChUaFullVersionList returns the sec-ch-ua-full-version-list header for this client
func (c *XClient) secChUaFullVersionList() string {
	return GetSecChUaFullVersionListForVersion(c.chromeTarget)
}

// getHeadersWithReferer builds request headers with a custom referer
func (c *XClient) getHeadersWithReferer(referer string) (map[string]string, error) {
	creds, err := c.getCredentials()
	if err != nil {
		return nil, err
	}

	// Build dynamic headers matching the current Chrome target
	headers := map[string]string{
		"accept":                      "*/*",
		"accept-language":             GetAcceptLanguage(),
		"authorization":               "Bearer " + BearerToken,
		"content-type":                "application/json",
		"origin":                      BaseURL,
		"referer":                     referer,
		"sec-ch-ua":                   c.secChUa(),
		"sec-ch-ua-mobile":            "?0",
		"sec-ch-ua-platform":          getSecChUaPlatform(),
		"sec-ch-ua-arch":              getSecChUaArch(),
		"sec-ch-ua-bitness":           "\"64\"",
		"sec-ch-ua-full-version-list": c.secChUaFullVersionList(),
		"sec-ch-ua-model":             "\"\"",
		"sec-ch-ua-platform-version":  getSecChUaPlatformVersion(),
		"sec-fetch-dest":              "empty",
		"sec-fetch-mode":              "cors",
		"sec-fetch-site":              "same-origin",
		"user-agent":                  c.userAgent(),
		"x-csrf-token":                creds.Ct0,
		"x-twitter-active-user":       "yes",
		"x-twitter-auth-type":         "OAuth2Session",
		"x-twitter-client-language":   "en",
		// x-client-transaction-id may be required for search endpoints
		"x-client-transaction-id": generateTransactionID(),
	}

	return headers, nil
}

// generateTransactionID generates a transaction ID using the global generator
func generateTransactionID() string {
	tg := GetTransactionGenerator()
	return tg.Generate("GET", "/")
}

// IsWriteOperation returns true for write operations
func IsWriteOperation(operation string) bool {
	return isWriteOperation(operation)
}

// isWriteOperation returns true for operations that don't need features in the request body
// These are typically POST operations like CreateBookmark, FavoriteTweet, etc.
func isWriteOperation(operation string) bool {
	writeOps := map[string]bool{
		"CreateBookmark":          true,
		"DeleteBookmark":          true,
		"FavoriteTweet":           true,
		"UnfavoriteTweet":         true,
		"CreateRetweet":           true,
		"DeleteRetweet":           true,
		"CreateTweet":             true,
		"CreateNoteTweet":         true,
		"DeleteTweet":             true,
		"FollowUser":              true,
		"UnfollowUser":            true,
		"CreateList":              true,
		"UpdateList":              true,
		"DeleteList":              true,
		"ListAddMember":           true,
		"ListRemoveMember":        true,
		"DMMessageDeleteMutation": true,
		"CreateScheduledTweet":    true,
		"DeleteScheduledTweet":    true,
		"JoinCommunity":           true,
		"LeaveCommunity":          true,
	}
	return writeOps[operation]
}

// getSecChUaPlatform returns the platform header value
func getSecChUaPlatform() string {
	return fmt.Sprintf("\"%s\"", GetPlatform())
}

// getSecChUaArch returns the architecture header value
func getSecChUaArch() string {
	return fmt.Sprintf("\"%s\"", GetArchitecture())
}

// getSecChUaPlatformVersion returns the platform version header value
func getSecChUaPlatformVersion() string {
	return fmt.Sprintf("\"%s\"", GetPlatformVersion())
}

// getCookies builds cookie map with sanitized values
func (c *XClient) getCookies() (map[string]string, error) {
	creds, err := c.getCredentials()
	if err != nil {
		return nil, err
	}

	// Use sanitized cookies to ensure valid cookie values per RFC 6265
	// This strips invalid characters like double quotes that Go's net/http rejects
	return creds.GetSanitizedCookies(), nil
}

// requestWithOperation makes an authenticated request with operation-specific headers
func (c *XClient) requestWithOperation(method, urlStr string, params, jsonData map[string]interface{}, maxRetries int, referer, operation string) (map[string]interface{}, error) {
	policy := c.effectivePolicy()
	if method == "GET" || IsIdempotentOperation(operation) {
		if maxRetries <= 0 || maxRetries > policy.ReadAttempts {
			maxRetries = policy.ReadAttempts
		}
	} else {
		maxRetries = policy.MutationAttempts
	}
	if maxRetries <= 0 {
		maxRetries = 1
	}
	var headers map[string]string
	var err error

	if operation != "" {
		// Use operation-specific headers (removes x-client-transaction-id for write ops)
		headers, err = c.getHeadersForOperation(operation, referer)
	} else if referer != "" {
		headers, err = c.getHeadersWithReferer(referer)
	} else {
		headers, err = c.getHeaders()
	}
	if err != nil {
		return nil, err
	}

	cookies, err := c.getCookies()
	if err != nil {
		return nil, err
	}

	client, err := c.getHTTPClient()
	if err != nil {
		return nil, err
	}

	var lastErr error

	for attempt := 0; attempt < maxRetries; attempt++ {
		if attempt > 0 {
			logVerbose("Retry attempt %d/%d", attempt+1, maxRetries)
			policy := c.effectivePolicy()
			if err := utils.BackoffDelayWithContext(c.requestContext(), attempt, policy.BackoffMin.Seconds(), policy.BackoffMax.Seconds()); err != nil {
				return nil, err
			}
		}

		var body io.Reader
		var fullURL string

		if method == "GET" && params != nil {
			// Build query string
			u, err := url.Parse(urlStr)
			if err != nil {
				return nil, err
			}
			q := u.Query()
			for k, v := range params {
				if s, ok := v.(string); ok {
					q.Set(k, s)
				} else {
					data, _ := json.Marshal(v)
					q.Set(k, string(data))
				}
			}
			u.RawQuery = q.Encode()
			fullURL = u.String()
		} else if jsonData != nil {
			data, err := json.Marshal(jsonData)
			if err != nil {
				return nil, err
			}
			body = bytes.NewReader(data)
			fullURL = urlStr
			logVerbose("Request body: %s", string(data))
		} else {
			fullURL = urlStr
		}

		logVerbose("Request: %s %s", method, fullURL)

		req, err := http.NewRequestWithContext(c.requestContext(), method, fullURL, body)
		if err != nil {
			lastErr = err
			continue
		}

		// Set headers
		for k, v := range headers {
			req.Header.Set(k, v)
		}

		// Set cookies via Cookie header (avoids issues with Jar validation)
		var cookieParts []string
		for k, v := range cookies {
			cookieParts = append(cookieParts, fmt.Sprintf("%s=%s", k, v))
		}
		if len(cookieParts) > 0 {
			req.Header.Set("Cookie", strings.Join(cookieParts, "; "))
		}

		if Verbose {
			logVerbose("Headers:")
			for k, v := range headers {
				logVerbose("  %s: %s", k, v)
			}
			logVerbose("Cookies (%d total):", len(cookies))
			for k, v := range cookies {
				if k == "auth_token" || k == "ct0" {
					logVerbose("  %s: %s...", k, v[:min(8, len(v))])
				} else {
					logVerbose("  %s: %s...", k, v[:min(20, len(v))])
				}
			}
		}

		resp, err := client.Do(req)
		if err != nil {
			logVerbose("Request error: %v (type: %T)", err, err)
			lastErr = err
			if !policy.CanRetry(method, operation, 0, err) || attempt >= maxRetries-1 {
				return nil, err
			}
			continue
		}

		respBody, err := ReadLimitedBody(resp.Body, c.effectivePolicy().MaxResponseBytes)
		resp.Body.Close()
		if err != nil {
			lastErr = err
			continue
		}

		logVerbose("Response status: %d", resp.StatusCode)
		retryAfter := parseRetryAfter(resp.Header.Get("Retry-After"), time.Now())
		resetAt := parseRateLimitReset(resp.Header.Get("x-rate-limit-reset"))

		// Track rate limit headers
		if operation != "" {
			if rlLimit := resp.Header.Get("x-rate-limit-limit"); rlLimit != "" {
				info := &RateLimitInfo{
					Endpoint:  operation,
					UpdatedAt: time.Now(),
				}
				if v, err := strconv.Atoi(rlLimit); err == nil {
					info.Limit = v
				}
				if v, err := strconv.Atoi(resp.Header.Get("x-rate-limit-remaining")); err == nil {
					info.Remaining = v
				}
				if v, err := strconv.ParseInt(resp.Header.Get("x-rate-limit-reset"), 10, 64); err == nil {
					info.Reset = time.Unix(v, 0)
				}
				rateLimitStore.Update(operation, info)
			}
		}
		if Verbose && len(respBody) > 0 {
			// Truncate if too long
			preview := string(respBody)
			if len(preview) > 500 {
				preview = preview[:500] + "..."
			}
			logVerbose("Response body: %s", preview)
		}

		switch resp.StatusCode {
		case 200:
			var result map[string]interface{}
			if err := json.Unmarshal(respBody, &result); err != nil {
				logVerbose("JSON parse error: %v", err)
				logVerbose("Raw response: %s", string(respBody))
				return nil, err
			}
			return result, nil
		case 401:
			// Try to refresh credentials from browser on first 401
			if attempt == 0 {
				if refreshed := c.TryRefreshCredentials(); refreshed {
					// Update headers and cookies with refreshed credentials
					if operation != "" {
						headers, err = c.getHeadersForOperation(operation, referer)
					} else if referer != "" {
						headers, err = c.getHeadersWithReferer(referer)
					} else {
						headers, err = c.getHeaders()
					}
					if err != nil {
						return nil, err
					}
					cookies, err = c.getCookies()
					if err != nil {
						return nil, err
					}
					continue
				}
			}
			return nil, &AuthError{Message: "Authentication failed. Cookies may be expired."}
		case 429:
			if attempt < maxRetries-1 && policy.CanRetry(method, operation, resp.StatusCode, nil) {
				if err := c.waitForRetryAfter(retryAfter); err != nil {
					return nil, err
				}
				continue
			}
			return nil, &RateLimitError{APIError: APIError{Message: "Rate limited by Twitter/X", StatusCode: 429}, RetryAfter: retryAfter, Reset: resetAt}
		case 403:
			// Try to refresh credentials from browser on first 403
			if attempt == 0 {
				if refreshed := c.TryRefreshCredentials(); refreshed {
					// Update headers and cookies with refreshed credentials
					if operation != "" {
						headers, err = c.getHeadersForOperation(operation, referer)
					} else if referer != "" {
						headers, err = c.getHeadersWithReferer(referer)
					} else {
						headers, err = c.getHeaders()
					}
					if err != nil {
						return nil, err
					}
					cookies, err = c.getCookies()
					if err != nil {
						return nil, err
					}
					continue
				}
			}
			return nil, &APIError{Message: "Forbidden — account may be suspended or action not allowed", StatusCode: 403}
		case 404:
			return nil, &StaleEndpointError{APIError: APIError{Message: "GraphQL endpoint not found (HTTP 404) — operation IDs may be stale", StatusCode: 404}}
		default:
			if attempt < maxRetries-1 && policy.CanRetry(method, operation, resp.StatusCode, nil) {
				continue
			}
			msg := string(respBody)
			if len(msg) > 500 {
				msg = msg[:500]
			}
			return nil, &APIError{Message: fmt.Sprintf("HTTP %d", resp.StatusCode), StatusCode: resp.StatusCode, ResponseData: msg}
		}
	}

	return nil, &APIError{Message: fmt.Sprintf("Request failed after %d retries: %v", maxRetries, lastErr)}
}

func (c *XClient) waitForRetryAfter(delay time.Duration) error {
	if delay <= 0 {
		return c.requestContext().Err()
	}
	return utils.SleepWithContext(c.requestContext(), delay)
}

// GraphQLGet makes a GraphQL GET request with auto-retry on stale endpoint IDs.
// Matches Python's _graphql_request behavior exactly.
func (c *XClient) GraphQLGet(operation string, variables map[string]interface{}) (map[string]interface{}, error) {
	return c.graphqlRequest("GET", operation, variables, nil, "", nil)
}

// GraphQLGetWithReferer makes a GraphQL GET request with a custom referer header.
func (c *XClient) GraphQLGetWithReferer(operation string, variables map[string]interface{}, referer string) (map[string]interface{}, error) {
	return c.graphqlRequest("GET", operation, variables, nil, referer, nil)
}

// GraphQLGetWithFieldToggles makes a GraphQL GET request with custom field toggles.
func (c *XClient) GraphQLGetWithFieldToggles(operation string, variables map[string]interface{}, toggles map[string]bool) (map[string]interface{}, error) {
	return c.graphqlRequest("GET", operation, variables, nil, "", toggles)
}

// GraphQLPost makes a GraphQL POST request (for write operations) with auto-retry on stale endpoint IDs.
// Matches Python's behavior exactly: sends variables, features (from op_features), and queryId
func (c *XClient) GraphQLPost(operation string, variables map[string]interface{}) (map[string]interface{}, error) {
	return c.graphqlRequest("POST", operation, variables, nil, "", nil)
}

// GraphQLPostWithReferer makes a GraphQL POST request with a custom referer header.
func (c *XClient) GraphQLPostWithReferer(operation string, variables map[string]interface{}, referer string) (map[string]interface{}, error) {
	return c.graphqlRequest("POST", operation, variables, nil, referer, nil)
}

// graphqlRequest makes a GraphQL request with auto-retry on stale endpoint IDs.
// This is the internal implementation that both GraphQLGet and GraphQLPost use.
// Matches Python's _graphql_request behavior exactly.
func (c *XClient) graphqlRequest(
	method string,
	operation string,
	variables map[string]interface{},
	features map[string]bool,
	referer string,
	fieldToggles map[string]bool,
) (map[string]interface{}, error) {
	if err := c.requestContext().Err(); err != nil {
		return nil, err
	}
	manager := GetEndpointManager()

	// Try up to 2 times (like Python: for attempt in range(2))
	for attempt := 0; attempt < 2; attempt++ {
		// Resolve endpoint, flags, and quarantine from one cache snapshot.
		endpoint, cachedFeatures, quarantined, refreshErr := manager.resolveOperationWithRefresh(c.requestContext(), operation)
		if refreshErr != nil {
			return nil, refreshErr
		}
		if quarantined {
			return nil, &APIError{
				Message:    fmt.Sprintf("GraphQL operation %q is quarantined after a confirmed 404; X may have removed or blocked it", operation),
				StatusCode: http.StatusNotFound,
			}
		}
		resolvedFeatures := features
		if resolvedFeatures == nil {
			resolvedFeatures = cachedFeatures
		}

		urlStr := GraphQLBase + "/" + endpoint

		if Verbose {
			logVerbose("GraphQL %s %s (attempt %d)", method, urlStr, attempt+1)
		}

		var result map[string]interface{}
		var err error

		if method == "GET" {
			resolvedToggles := DefaultFieldToggles
			if fieldToggles != nil {
				resolvedToggles = fieldToggles
			}
			params := map[string]interface{}{
				"variables":    variables,
				"features":     resolvedFeatures,
				"fieldToggles": resolvedToggles,
			}
			result, err = c.executeRequestWithOperation("GET", urlStr, params, nil, c.effectivePolicy().ReadAttempts, referer, operation)
		} else {
			// Extract query ID from endpoint (part before /)
			queryID := endpoint
			if idx := strings.Index(endpoint, "/"); idx != -1 {
				queryID = endpoint[:idx]
			}

			// For write operations, don't send features (like the working curl command)
			// For read operations, send features
			var jsonData map[string]interface{}
			if isWriteOperation(operation) {
				jsonData = map[string]interface{}{
					"variables": variables,
					"queryId":   queryID,
				}
			} else {
				jsonData = map[string]interface{}{
					"variables": variables,
					"features":  resolvedFeatures,
					"queryId":   queryID,
				}
			}
			result, err = c.executeRequestWithOperation("POST", urlStr, nil, jsonData, c.effectivePolicy().MutationAttempts, referer, operation)

			if Verbose {
				jsonBytes, _ := json.Marshal(jsonData)
				logVerbose("POST body: %s", string(jsonBytes))
			}
		}

		if err != nil {
			// Check if this is a stale endpoint error (404)
			if IsEndpointObsolete(err) {
				if attempt == 0 && (method == "GET" || IsIdempotentOperation(operation)) {
					if c.invalidateCacheHook == nil && c.refreshEndpointsHook == nil {
						GetEndpointManager().QuarantineEndpoint(operation, "HTTP 404 or query not found")
					}
					// First attempt: invalidate cache, refresh endpoints from X.com, and retry
					logVerbose("HTTP 404 for '%s' — operation IDs may be stale, "+
						"refreshing endpoints from X.com and retrying...", operation)
					if err := c.refreshEndpointsForRetry(operation); errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
						return nil, err
					}
					continue // Retry with fresh cache
				}

				// Second attempt failed too
				if c.invalidateCacheHook == nil && c.refreshEndpointsHook == nil {
					manager.QuarantineEndpoint(operation, "HTTP 404 after endpoint refresh")
				}
				return nil, &APIError{
					Message: fmt.Sprintf(
						"GraphQL endpoint '%s' not found (HTTP 404) "+
							"even after cache refresh — X.com may have removed this operation",
						operation,
					),
					StatusCode:   404,
					ResponseData: err.Error(),
				}
			}

			if isGraphQLUnprocessableError(err) {
				if attempt == 0 && (method == "GET" || IsIdempotentOperation(operation)) {
					logVerbose("HTTP 422 for '%s' — endpoint/variables may be stale, refreshing endpoints and retrying...", operation)
					if err := c.refreshEndpointsForRetry(operation); errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
						return nil, err
					}

					continue
				}
			}
			return nil, err
		}

		if isGraphQLEndpointNotFoundResponse(result) {
			if attempt == 0 && (method == "GET" || IsIdempotentOperation(operation)) {
				if c.invalidateCacheHook == nil && c.refreshEndpointsHook == nil {
					GetEndpointManager().QuarantineEndpoint(operation, "GraphQL response reported query not found")
				}
				logVerbose("GraphQL response indicates obsolete endpoint for '%s' — refreshing endpoints and retrying...", operation)
				if err := c.refreshEndpointsForRetry(operation); errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
					return nil, err
				}
				continue
			}

			if c.invalidateCacheHook == nil && c.refreshEndpointsHook == nil {
				manager.QuarantineEndpoint(operation, "GraphQL query not found after endpoint refresh")
			}
			return nil, &APIError{
				Message: fmt.Sprintf(
					"GraphQL endpoint '%s' appears obsolete after refresh (response indicates query not found)",
					operation,
				),
				StatusCode: 404,
			}
		}

		// Success - apply delay like Python
		if method == "GET" {
			c.applyReadDelay()
		} else {
			c.applyWriteDelay()
		}
		return result, nil
	}

	return nil, &APIError{
		Message: fmt.Sprintf("Unreachable: graphqlRequest retry loop for '%s'", operation),
	}
}

func (c *XClient) executeRequestWithOperation(method, urlStr string, params, jsonData map[string]interface{}, maxRetries int, referer, operation string) (map[string]interface{}, error) {
	if err := c.requestContext().Err(); err != nil {
		return nil, err
	}
	if c.requestWithOperationHook != nil {
		return c.requestWithOperationHook(method, urlStr, params, jsonData, maxRetries, referer, operation)
	}
	return c.requestWithOperation(method, urlStr, params, jsonData, maxRetries, referer, operation)
}

func (c *XClient) refreshEndpointsForRetry(operation string) error {
	ctx := c.requestContext()
	if err := ctx.Err(); err != nil {
		return err
	}
	if c.refreshEndpointsContextHook != nil {
		return c.refreshEndpointsContextHook(ctx, operation)
	}
	if c.invalidateCacheHook != nil || c.refreshEndpointsHook != nil {
		// Preserve deterministic retry hooks used by tests and integrations.
		if c.invalidateCacheHook != nil {
			c.invalidateCacheHook()
		}
		if c.refreshEndpointsHook != nil {
			if err := c.refreshEndpointsHook(); err != nil {
				logVerbose("Failed to refresh endpoints for '%s': %v", operation, err)
				return err
			}
		}
		return nil
	}

	refreshCtx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()

	if err := GetEndpointManager().RefreshForOperation(refreshCtx, operation); err != nil {
		logVerbose("Failed to discover fresh endpoints for '%s': %v", operation, err)
		return err
	}
	return nil
}

func (c *XClient) applyReadDelay() {
	if c.readDelayHook != nil {
		c.readDelayHook()
		return
	}
	if c.readDelayConfigured {
		if c.readDelayFunc != nil {
			c.readDelayFunc(c.readDelay)
			return
		}
		utils.DelaySeconds(c.readDelay)
		return
	}
	utils.Delay(0, 0)
}

func (c *XClient) applyWriteDelay() {
	if c.writeDelayHook != nil {
		c.writeDelayHook()
		return
	}
	utils.WriteDelay()
}

func isGraphQLEndpointNotFoundResponse(result map[string]interface{}) bool {
	if result == nil {
		return false
	}

	errors, ok := result["errors"].([]interface{})
	if !ok || len(errors) == 0 {
		return false
	}

	for _, item := range errors {
		errObj, ok := item.(map[string]interface{})
		if !ok {
			continue
		}

		msg, _ := errObj["message"].(string)
		if msg == "" {
			continue
		}

		lower := strings.ToLower(msg)
		if strings.Contains(lower, "query not found") || strings.Contains(lower, "operation not found") || strings.Contains(lower, "persistedquerynotfound") {
			return true
		}
	}

	return false
}

func isGraphQLUnprocessableError(err error) bool {
	apiErr, ok := err.(*APIError)
	return ok && apiErr.StatusCode == 422
}

// Close closes the HTTP client
func (c *XClient) Close() {
	if c.client != nil {
		c.client.CloseIdleConnections()
		c.client = nil
	}
}

// RestGet makes an authenticated GET request to a REST API endpoint (v1.1 or v2)
func (c *XClient) RestGet(urlStr string, params map[string]interface{}) (map[string]interface{}, error) {
	return c.requestWithOperation("GET", urlStr, params, nil, 3, BaseURL+"/notifications", "Notifications")
}

// RestPost makes a POST request to the REST API v1.1 (used for media upload, social actions)
func (c *XClient) RestPost(urlStr string, data map[string]string) (map[string]interface{}, error) {
	return c.RestPostWithOptionsContext(context.Background(), urlStr, data, nil, 30)
}

// RestPostWithOptions makes a REST POST request with full control
func (c *XClient) RestPostWithOptions(urlStr string, data map[string]string, jsonBody map[string]interface{}, timeout int) (map[string]interface{}, error) {
	return c.RestPostWithOptionsContext(context.Background(), urlStr, data, jsonBody, timeout)
}

// RestPostWithOptionsContext makes an authenticated REST POST request that is
// bounded by both the caller context and the requested timeout.
func (c *XClient) RestPostWithOptionsContext(ctx context.Context, urlStr string, data map[string]string, jsonBody map[string]interface{}, timeout int) (map[string]interface{}, error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if timeout <= 0 {
		timeout = int(c.effectivePolicy().Timeout / time.Second)
		if timeout <= 0 {
			timeout = 30
		}
	}
	requestContext, cancel := context.WithTimeout(ctx, time.Duration(timeout)*time.Second)
	defer cancel()

	creds, err := c.getCredentials()
	if err != nil {
		return nil, err
	}

	// Build headers
	headers := map[string]string{
		"authorization":             "Bearer " + BearerToken,
		"x-csrf-token":              creds.Ct0,
		"x-twitter-auth-type":       "OAuth2Session",
		"x-twitter-active-user":     "yes",
		"x-twitter-client-language": "en",
		"user-agent":                c.userAgent(),
		"origin":                    BaseURL,
		"referer":                   BaseURL + "/home",
	}

	var body io.Reader
	if jsonBody != nil {
		headers["content-type"] = "application/json"
		jsonData, err := json.Marshal(jsonBody)
		if err != nil {
			return nil, err
		}
		body = bytes.NewReader(jsonData)
	} else if data != nil {
		headers["content-type"] = "application/x-www-form-urlencoded"
		formData := url.Values{}
		for k, v := range data {
			formData.Set(k, v)
		}
		body = strings.NewReader(formData.Encode())
	}

	// Cross-origin requests (e.g. upload.twitter.com, caps.twitter.com from x.com)
	if strings.Contains(urlStr, "upload.twitter.com") || strings.Contains(urlStr, "caps.twitter.com") {
		headers["sec-fetch-site"] = "same-site"
	}

	// Build cookies
	cookies := creds.GetSanitizedCookies()

	// Create request
	req, err := http.NewRequestWithContext(requestContext, "POST", urlStr, body)
	if err != nil {
		return nil, err
	}

	// Set headers
	for k, v := range headers {
		req.Header.Set(k, v)
	}

	// Set cookies
	var cookieParts []string
	for k, v := range cookies {
		cookieParts = append(cookieParts, fmt.Sprintf("%s=%s", k, v))
	}
	if len(cookieParts) > 0 {
		req.Header.Set("Cookie", strings.Join(cookieParts, "; "))
	}

	// Execute
	client, err := c.getHTTPClient()
	if err != nil {
		return nil, err
	}

	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()

	respBody, err := ReadLimitedBody(resp.Body, c.effectivePolicy().MaxResponseBytes)
	if err != nil {
		return nil, err
	}

	// Handle response
	switch resp.StatusCode {
	case 200, 201, 202, 204:
		if len(respBody) > 0 {
			var result map[string]interface{}
			if err := json.Unmarshal(respBody, &result); err != nil {
				return nil, err
			}
			return result, nil
		}
		return map[string]interface{}{}, nil
	case 401:
		return nil, &AuthError{Message: "Authentication failed. Cookies may be expired."}
	case 429:
		return nil, &RateLimitError{APIError: APIError{Message: "Rate limited by Twitter/X", StatusCode: 429}}
	case 403:
		return nil, &APIError{Message: "Forbidden - account may be suspended or action not allowed", StatusCode: 403}
	default:
		msg := string(respBody)
		if len(msg) > 500 {
			msg = msg[:500]
		}
		return nil, &APIError{Message: fmt.Sprintf("REST API error: HTTP %d", resp.StatusCode), StatusCode: resp.StatusCode, ResponseData: msg}
	}
}
