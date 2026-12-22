package postia

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	// DefaultBaseURL is the production base URL for the Postia API.
	DefaultBaseURL = "https://pub.postia.app"

	// DefaultUserAgent is the User-Agent header sent by default.
	DefaultUserAgent = "postia-go/1.2.0"

	// DefaultWebhookTolerance is the maximum allowed age of a webhook signature timestamp.
	DefaultWebhookTolerance = 5 * time.Minute
)

// Client is a client for the Postia HTTP API.
type Client struct {
	baseURL    string
	apiKey     string
	httpClient *http.Client
	userAgent  string
}

// Option configures a Client.
type Option func(*Client)

// WithBaseURL overrides the API base URL (default: https://pub.postia.app).
func WithBaseURL(baseURL string) Option {
	return func(c *Client) {
		trimmed := strings.TrimRight(strings.TrimSpace(baseURL), "/")
		if trimmed != "" {
			c.baseURL = trimmed
		}
	}
}

// WithHTTPClient provides a custom *http.Client for requests.
func WithHTTPClient(httpClient *http.Client) Option {
	return func(c *Client) {
		if httpClient != nil {
			c.httpClient = httpClient
		}
	}
}

// WithUserAgent overrides the User-Agent header.
func WithUserAgent(userAgent string) Option {
	return func(c *Client) {
		if strings.TrimSpace(userAgent) != "" {
			c.userAgent = userAgent
		}
	}
}

// NewClient constructs a new Postia API client using the provided Bearer API key.
func NewClient(apiKey string, opts ...Option) *Client {
	c := &Client{
		baseURL: DefaultBaseURL,
		apiKey:  apiKey,
		httpClient: &http.Client{
			Timeout: 30 * time.Second,
		},
		userAgent: DefaultUserAgent,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	return c
}

type requestConfig struct {
	idempotencyKey string
}

// RequestOption configures a single API request.
type RequestOption func(*requestConfig)

// WithIdempotencyKey attaches an Idempotency-Key header (1-255 chars) to POST or PATCH requests.
func WithIdempotencyKey(key string) RequestOption {
	return func(cfg *requestConfig) {
		cfg.idempotencyKey = key
	}
}

func requireID(name, val string) error {
	if strings.TrimSpace(val) == "" {
		return fmt.Errorf("postia: %s must not be empty", name)
	}
	return nil
}

func (c *Client) doRequest(
	ctx context.Context,
	method string,
	path string,
	query url.Values,
	body any,
	out any,
	opts ...RequestOption,
) error {
	var cfg requestConfig
	for _, opt := range opts {
		if opt != nil {
			opt(&cfg)
		}
	}

	fullURL := c.baseURL + path
	if len(query) > 0 {
		fullURL += "?" + query.Encode()
	}

	var bodyReader io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return fmt.Errorf("postia: encode request body: %w", err)
		}
		bodyReader = bytes.NewReader(encoded)
	}

	req, err := http.NewRequestWithContext(ctx, method, fullURL, bodyReader)
	if err != nil {
		return fmt.Errorf("postia: create request: %w", err)
	}

	if c.apiKey != "" {
		req.Header.Set("Authorization", "Bearer "+c.apiKey)
	}
	req.Header.Set("Accept", "application/json, application/problem+json")
	req.Header.Set("User-Agent", c.userAgent)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if cfg.idempotencyKey != "" && (method == http.MethodPost || method == http.MethodPatch) {
		req.Header.Set("Idempotency-Key", cfg.idempotencyKey)
	}

	resp, err := c.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("postia: execute request: %w", err)
	}
	defer resp.Body.Close()

	respBytes, err := io.ReadAll(resp.Body)
	if err != nil {
		return fmt.Errorf("postia: read response body: %w", err)
	}

	if resp.StatusCode >= 400 {
		return parseProblemError(resp, respBytes)
	}

	if out != nil && len(respBytes) > 0 {
		if err := json.Unmarshal(respBytes, out); err != nil {
			return fmt.Errorf("postia: decode response body: %w", err)
		}
	}

	return nil
}

func parseProblemError(resp *http.Response, body []byte) *ProblemError {
	pErr := &ProblemError{
		Status:          resp.StatusCode,
		Title:           http.StatusText(resp.StatusCode),
		RawBody:         string(body),
		HeaderRequestID: resp.Header.Get("X-Request-Id"),
		RateLimit:       parseRateLimitHeaders(resp.Header),
		RetryAfter:      parseIntHeader(resp.Header.Get("Retry-After")),
	}

	if len(body) > 0 {
		var parsed ProblemError
		if err := json.Unmarshal(body, &parsed); err == nil {
			if parsed.Type != "" {
				pErr.Type = parsed.Type
			}
			if parsed.Title != "" {
				pErr.Title = parsed.Title
			}
			if parsed.Status != 0 {
				pErr.Status = parsed.Status
			}
			if parsed.Detail != "" {
				pErr.Detail = parsed.Detail
			}
			if parsed.RequestID != "" {
				pErr.RequestID = parsed.RequestID
			}
			if len(parsed.Errors) > 0 {
				pErr.Errors = parsed.Errors
			}
		}
	}

	if pErr.RequestID == "" {
		pErr.RequestID = pErr.HeaderRequestID
	}

	return pErr
}

func parseRateLimitHeaders(h http.Header) *RateLimit {
	limit := parseIntHeader(h.Get("RateLimit-Limit"))
	remaining := parseIntHeader(h.Get("RateLimit-Remaining"))
	reset := parseIntHeader(h.Get("RateLimit-Reset"))
	if limit == nil && remaining == nil && reset == nil {
		return nil
	}
	rl := &RateLimit{}
	if limit != nil {
		rl.Limit = *limit
	}
	if remaining != nil {
		rl.Remaining = *remaining
	}
	if reset != nil {
		rl.Reset = *reset
	}
	return rl
}

func parseIntHeader(val string) *int {
	val = strings.TrimSpace(val)
	if val == "" {
		return nil
	}
	n, err := strconv.Atoi(val)
	if err != nil {
		return nil
	}
	return &n
}

// GetMe returns the caller's API key metadata, account, rate limits, and credits.
// Operation: getMe (GET /v1/me).
func (c *Client) GetMe(ctx context.Context) (*Me, error) {
	var out Me
	if err := c.doRequest(ctx, http.MethodGet, "/v1/me", nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListChannels returns the channels connected to the API key owner's Postia account.
// Operation: listChannels (GET /v1/channels).
func (c *Client) ListChannels(ctx context.Context) (*ChannelList, error) {
	var out ChannelList
	if err := c.doRequest(ctx, http.MethodGet, "/v1/channels", nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListPosts returns a paginated list of posts, newest first.
// Operation: listPosts (GET /v1/posts).
func (c *Client) ListPosts(ctx context.Context, params *ListPostsParams) (*PostList, error) {
	q := url.Values{}
	if params != nil {
		if params.Limit > 0 {
			q.Set("limit", strconv.Itoa(params.Limit))
		}
		if params.Cursor != "" {
			q.Set("cursor", params.Cursor)
		}
		if params.Status != "" {
			q.Set("status", string(params.Status))
		}
		if params.Query != "" {
			q.Set("q", params.Query)
		}
	}

	var out PostList
	if err := c.doRequest(ctx, http.MethodGet, "/v1/posts", q, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreatePost creates a draft post, or schedules/publishes it in one call.
// Operation: createPost (POST /v1/posts).
func (c *Client) CreatePost(ctx context.Context, req CreatePostRequest, opts ...RequestOption) (*Post, error) {
	var out Post
	if err := c.doRequest(ctx, http.MethodPost, "/v1/posts", nil, req, &out, opts...); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetPost returns a single post with its media and per-channel results.
// Operation: getPost (GET /v1/posts/{post_id}).
func (c *Client) GetPost(ctx context.Context, postID string) (*Post, error) {
	if err := requireID("post_id", postID); err != nil {
		return nil, err
	}
	var out Post
	path := "/v1/posts/" + url.PathEscape(postID)
	if err := c.doRequest(ctx, http.MethodGet, path, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdatePost updates fields on a draft post.
// Operation: updatePost (PATCH /v1/posts/{post_id}).
func (c *Client) UpdatePost(ctx context.Context, postID string, req UpdatePostRequest, opts ...RequestOption) (*Post, error) {
	if err := requireID("post_id", postID); err != nil {
		return nil, err
	}
	var out Post
	path := "/v1/posts/" + url.PathEscape(postID)
	if err := c.doRequest(ctx, http.MethodPatch, path, nil, req, &out, opts...); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeletePost deletes a post.
// Operation: deletePost (DELETE /v1/posts/{post_id}).
func (c *Client) DeletePost(ctx context.Context, postID string) (*DeleteResult, error) {
	if err := requireID("post_id", postID); err != nil {
		return nil, err
	}
	var out DeleteResult
	path := "/v1/posts/" + url.PathEscape(postID)
	if err := c.doRequest(ctx, http.MethodDelete, path, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// PublishPost publishes a draft post immediately.
// Operation: publishPost (POST /v1/posts/{post_id}/publish).
func (c *Client) PublishPost(ctx context.Context, postID string, opts ...RequestOption) (*Post, error) {
	if err := requireID("post_id", postID); err != nil {
		return nil, err
	}
	var out Post
	path := "/v1/posts/" + url.PathEscape(postID) + "/publish"
	if err := c.doRequest(ctx, http.MethodPost, path, nil, nil, &out, opts...); err != nil {
		return nil, err
	}
	return &out, nil
}

type schedulePostPayload struct {
	ScheduleAt string `json:"schedule_at"`
}

// SchedulePost schedules a draft post for the given ISO 8601 timestamp.
// Operation: schedulePost (POST /v1/posts/{post_id}/schedule).
func (c *Client) SchedulePost(ctx context.Context, postID, scheduleAt string, opts ...RequestOption) (*Post, error) {
	if err := requireID("post_id", postID); err != nil {
		return nil, err
	}
	var out Post
	path := "/v1/posts/" + url.PathEscape(postID) + "/schedule"
	payload := schedulePostPayload{ScheduleAt: scheduleAt}
	if err := c.doRequest(ctx, http.MethodPost, path, nil, payload, &out, opts...); err != nil {
		return nil, err
	}
	return &out, nil
}

// StartUpload requests a presigned PUT URL to upload a media file to a post.
// Operation: startUpload (POST /v1/media/uploads).
func (c *Client) StartUpload(ctx context.Context, req StartUploadRequest, opts ...RequestOption) (*StartUploadResponse, error) {
	var out StartUploadResponse
	if err := c.doRequest(ctx, http.MethodPost, "/v1/media/uploads", nil, req, &out, opts...); err != nil {
		return nil, err
	}
	return &out, nil
}

// CompleteUpload attaches an uploaded file to its post.
// Operation: completeUpload (POST /v1/media/uploads/{upload_id}/complete).
func (c *Client) CompleteUpload(ctx context.Context, uploadID string, req CompleteUploadRequest, opts ...RequestOption) (*Post, error) {
	if err := requireID("upload_id", uploadID); err != nil {
		return nil, err
	}
	var out Post
	path := "/v1/media/uploads/" + url.PathEscape(uploadID) + "/complete"
	if err := c.doRequest(ctx, http.MethodPost, path, nil, req, &out, opts...); err != nil {
		return nil, err
	}
	return &out, nil
}

// AddMediaFromURL attaches a media file downloaded from a public HTTPS URL.
// Operation: addMediaFromUrl (POST /v1/media/from_url).
func (c *Client) AddMediaFromURL(ctx context.Context, req AddMediaFromURLRequest, opts ...RequestOption) (*Post, error) {
	var out Post
	if err := c.doRequest(ctx, http.MethodPost, "/v1/media/from_url", nil, req, &out, opts...); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetAnalytics returns publishing counts, audience series and post numbers over the requested days.
// Operation: getAnalytics (GET /v1/analytics).
func (c *Client) GetAnalytics(ctx context.Context, params *AnalyticsParams) (*Analytics, error) {
	q := url.Values{}
	if params != nil {
		if params.Days > 0 {
			q.Set("days", strconv.Itoa(params.Days))
		}
		ids := params.ChannelIDs
		if params.ChannelID != "" {
			ids = append([]string{params.ChannelID}, ids...)
		}
		if len(ids) > 0 {
			q.Set("channel_id", strings.Join(ids, ","))
		}
		if len(params.Networks) > 0 {
			q.Set("network", strings.Join(params.Networks, ","))
		}
		if !params.From.IsZero() {
			q.Set("from", params.From.UTC().Format(time.RFC3339))
		}
		if !params.To.IsZero() {
			q.Set("to", params.To.UTC().Format(time.RFC3339))
		}
	}

	var out Analytics
	if err := c.doRequest(ctx, http.MethodGet, "/v1/analytics", q, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListWebhooks returns all webhook endpoints configured for the key or app.
// Operation: listWebhooks (GET /v1/webhooks).
func (c *Client) ListWebhooks(ctx context.Context) (*WebhookList, error) {
	var out WebhookList
	if err := c.doRequest(ctx, http.MethodGet, "/v1/webhooks", nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// CreateWebhook creates a new webhook endpoint. The returned Webhook includes its signing secret once.
// Operation: createWebhook (POST /v1/webhooks).
func (c *Client) CreateWebhook(ctx context.Context, req CreateWebhookRequest, opts ...RequestOption) (*Webhook, error) {
	var out Webhook
	if err := c.doRequest(ctx, http.MethodPost, "/v1/webhooks", nil, req, &out, opts...); err != nil {
		return nil, err
	}
	return &out, nil
}

// GetWebhook returns a single webhook endpoint.
// Operation: getWebhook (GET /v1/webhooks/{webhook_id}).
func (c *Client) GetWebhook(ctx context.Context, webhookID string) (*Webhook, error) {
	if err := requireID("webhook_id", webhookID); err != nil {
		return nil, err
	}
	var out Webhook
	path := "/v1/webhooks/" + url.PathEscape(webhookID)
	if err := c.doRequest(ctx, http.MethodGet, path, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// UpdateWebhook updates a webhook endpoint or re-enables it with active: true.
// Operation: updateWebhook (PATCH /v1/webhooks/{webhook_id}).
func (c *Client) UpdateWebhook(ctx context.Context, webhookID string, req UpdateWebhookRequest, opts ...RequestOption) (*Webhook, error) {
	if err := requireID("webhook_id", webhookID); err != nil {
		return nil, err
	}
	var out Webhook
	path := "/v1/webhooks/" + url.PathEscape(webhookID)
	if err := c.doRequest(ctx, http.MethodPatch, path, nil, req, &out, opts...); err != nil {
		return nil, err
	}
	return &out, nil
}

// DeleteWebhook deletes a webhook endpoint and its delivery history.
// Operation: deleteWebhook (DELETE /v1/webhooks/{webhook_id}).
func (c *Client) DeleteWebhook(ctx context.Context, webhookID string) (*DeleteResult, error) {
	if err := requireID("webhook_id", webhookID); err != nil {
		return nil, err
	}
	var out DeleteResult
	path := "/v1/webhooks/" + url.PathEscape(webhookID)
	if err := c.doRequest(ctx, http.MethodDelete, path, nil, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RotateWebhookSecret generates a new signing secret for a webhook endpoint.
// Operation: rotateWebhookSecret (POST /v1/webhooks/{webhook_id}/rotate_secret).
func (c *Client) RotateWebhookSecret(ctx context.Context, webhookID string, opts ...RequestOption) (*Webhook, error) {
	if err := requireID("webhook_id", webhookID); err != nil {
		return nil, err
	}
	var out Webhook
	path := "/v1/webhooks/" + url.PathEscape(webhookID) + "/rotate_secret"
	if err := c.doRequest(ctx, http.MethodPost, path, nil, nil, &out, opts...); err != nil {
		return nil, err
	}
	return &out, nil
}

// TestWebhook queues a ping event delivery to the webhook endpoint.
// Operation: testWebhook (POST /v1/webhooks/{webhook_id}/test).
func (c *Client) TestWebhook(ctx context.Context, webhookID string, opts ...RequestOption) (*WebhookDelivery, error) {
	if err := requireID("webhook_id", webhookID); err != nil {
		return nil, err
	}
	var out WebhookDelivery
	path := "/v1/webhooks/" + url.PathEscape(webhookID) + "/test"
	if err := c.doRequest(ctx, http.MethodPost, path, nil, nil, &out, opts...); err != nil {
		return nil, err
	}
	return &out, nil
}

// ListWebhookDeliveries returns recent webhook deliveries for an endpoint, newest first.
// Operation: listWebhookDeliveries (GET /v1/webhooks/{webhook_id}/deliveries).
func (c *Client) ListWebhookDeliveries(ctx context.Context, webhookID string, params *ListWebhookDeliveriesParams) (*WebhookDeliveryList, error) {
	if err := requireID("webhook_id", webhookID); err != nil {
		return nil, err
	}
	q := url.Values{}
	if params != nil {
		if params.Limit > 0 {
			q.Set("limit", strconv.Itoa(params.Limit))
		}
		if params.Cursor != "" {
			q.Set("cursor", params.Cursor)
		}
	}

	var out WebhookDeliveryList
	path := "/v1/webhooks/" + url.PathEscape(webhookID) + "/deliveries"
	if err := c.doRequest(ctx, http.MethodGet, path, q, nil, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// RedeliverWebhook queues a fresh delivery of an earlier webhook event.
// Operation: redeliverWebhook (POST /v1/webhooks/{webhook_id}/deliveries/{delivery_id}/redeliver).
func (c *Client) RedeliverWebhook(ctx context.Context, webhookID, deliveryID string, opts ...RequestOption) (*WebhookDelivery, error) {
	if err := requireID("webhook_id", webhookID); err != nil {
		return nil, err
	}
	if err := requireID("delivery_id", deliveryID); err != nil {
		return nil, err
	}
	var out WebhookDelivery
	path := "/v1/webhooks/" + url.PathEscape(webhookID) + "/deliveries/" + url.PathEscape(deliveryID) + "/redeliver"
	if err := c.doRequest(ctx, http.MethodPost, path, nil, nil, &out, opts...); err != nil {
		return nil, err
	}
	return &out, nil
}

// VerifyWebhookSignature verifies the Postia-Signature header against the raw request body
// and endpoint secret. If tolerance is zero, DefaultWebhookTolerance (5 minutes) is used;
// pass a negative tolerance to skip timestamp age checking.
func VerifyWebhookSignature(payload []byte, signatureHeader, secret string, tolerance time.Duration) error {
	return verifyWebhookSignatureAt(payload, signatureHeader, secret, tolerance, time.Now())
}

func verifyWebhookSignatureAt(payload []byte, signatureHeader, secret string, tolerance time.Duration, now time.Time) error {
	if secret == "" {
		return errors.New("postia: webhook secret must not be empty")
	}
	if strings.TrimSpace(signatureHeader) == "" {
		return errors.New("postia: missing Postia-Signature header")
	}

	var timestampStr string
	var signatures []string
	for _, part := range strings.Split(signatureHeader, ",") {
		kv := strings.SplitN(strings.TrimSpace(part), "=", 2)
		if len(kv) != 2 {
			continue
		}
		key := strings.TrimSpace(kv[0])
		val := strings.TrimSpace(kv[1])
		switch key {
		case "t":
			timestampStr = val
		case "v1":
			if val != "" {
				signatures = append(signatures, val)
			}
		}
	}

	if timestampStr == "" || len(signatures) == 0 {
		return errors.New("postia: invalid Postia-Signature header format")
	}

	tsSeconds, err := strconv.ParseInt(timestampStr, 10, 64)
	if err != nil {
		return fmt.Errorf("postia: invalid webhook signature timestamp: %w", err)
	}

	if tolerance == 0 {
		tolerance = DefaultWebhookTolerance
	}
	if tolerance > 0 {
		diff := now.Sub(time.Unix(tsSeconds, 0))
		if diff < 0 {
			diff = -diff
		}
		if diff > tolerance {
			return errors.New("postia: webhook signature timestamp outside tolerance")
		}
	}

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(timestampStr))
	mac.Write([]byte("."))
	mac.Write(payload)
	expectedMAC := mac.Sum(nil)

	for _, sigHex := range signatures {
		sigBytes, err := hex.DecodeString(sigHex)
		if err != nil {
			continue
		}
		if hmac.Equal(sigBytes, expectedMAC) {
			return nil
		}
	}

	return errors.New("postia: webhook signature verification failed")
}
