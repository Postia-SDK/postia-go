package postia

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// PostStatus represents the lifecycle state of a post.
type PostStatus string

const (
	PostStatusDraft           PostStatus = "draft"
	PostStatusScheduled       PostStatus = "scheduled"
	PostStatusPublishing      PostStatus = "publishing"
	PostStatusPublished       PostStatus = "published"
	PostStatusPartiallyFailed PostStatus = "partiallyFailed"
	PostStatusFailed          PostStatus = "failed"
	PostStatusCanceled        PostStatus = "canceled"
)

// WebhookEventType represents the event types a webhook endpoint can subscribe to.
type WebhookEventType string

const (
	WebhookEventPostPublished       WebhookEventType = "post.published"
	WebhookEventPostFailed          WebhookEventType = "post.failed"
	WebhookEventChannelDisconnected WebhookEventType = "channel.disconnected"
)

// WebhookDeliveryStatus represents the state of a webhook delivery attempt.
type WebhookDeliveryStatus string

const (
	WebhookDeliveryStatusPending   WebhookDeliveryStatus = "pending"
	WebhookDeliveryStatusSucceeded WebhookDeliveryStatus = "succeeded"
	WebhookDeliveryStatusFailed    WebhookDeliveryStatus = "failed"
)

// Nullable represents a tri-state JSON field that distinguishes between
// omitted (nil *Nullable[T]), explicit null (Null[T]()), and a value (Value(v)).
type Nullable[T any] struct {
	Value T
	Valid bool
}

// Value constructs a non-null Nullable value.
func Value[T any](v T) *Nullable[T] {
	return &Nullable[T]{Value: v, Valid: true}
}

// Null constructs an explicit JSON null Nullable value.
func Null[T any]() *Nullable[T] {
	return &Nullable[T]{Valid: false}
}

// MarshalJSON implements json.Marshaler.
func (n Nullable[T]) MarshalJSON() ([]byte, error) {
	if !n.Valid {
		return []byte("null"), nil
	}
	return json.Marshal(n.Value)
}

// UnmarshalJSON implements json.Unmarshaler.
func (n *Nullable[T]) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		var zero T
		n.Value = zero
		n.Valid = false
		return nil
	}
	if err := json.Unmarshal(data, &n.Value); err != nil {
		return err
	}
	n.Valid = true
	return nil
}

// FieldError describes a single validation error on a request field.
type FieldError struct {
	Field   string `json:"field"`
	Message string `json:"message"`
}

// ProblemError represents an RFC 9457 application/problem+json error response
// returned by the Postia API.
type ProblemError struct {
	Type            string       `json:"type"`
	Title           string       `json:"title"`
	Status          int          `json:"status"`
	Detail          string       `json:"detail,omitempty"`
	RequestID       string       `json:"request_id,omitempty"`
	Errors          []FieldError `json:"errors,omitempty"`
	RetryAfter      *int         `json:"-"`
	RateLimit       *RateLimit   `json:"-"`
	RawBody         string       `json:"-"`
	HeaderRequestID string       `json:"-"`
}

// Error implements the error interface.
func (e *ProblemError) Error() string {
	msg := e.Title
	if msg == "" {
		msg = "postia API error"
	}
	if e.Detail != "" {
		msg = fmt.Sprintf("%s: %s", msg, e.Detail)
	}
	if e.RequestID != "" {
		return fmt.Sprintf("postia: %d %s (request_id=%s)", e.Status, msg, e.RequestID)
	}
	return fmt.Sprintf("postia: %d %s", e.Status, msg)
}

// Code returns the trailing error identifier extracted from the Problem Type URI
// (for example, "credits_exhausted" or "validation_failed"), or an empty string.
func (e *ProblemError) Code() string {
	if e.Type == "" {
		return ""
	}
	trimmed := strings.TrimRight(e.Type, "/")
	idx := strings.LastIndex(trimmed, "/")
	if idx == -1 || idx == len(trimmed)-1 {
		return trimmed
	}
	return trimmed[idx+1:]
}

// RateLimit holds rate-limit metadata extracted from response headers.
type RateLimit struct {
	Limit     int
	Remaining int
	Reset     int
}

// ResponseMeta holds metadata headers from an API response.
type ResponseMeta struct {
	RequestID          string
	RateLimit          *RateLimit
	RetryAfter         *int
	IdempotentReplayed bool
}

// Me represents the response from GET /v1/me.
type Me struct {
	Account MeAccount `json:"account"`
	Key     MeKey     `json:"key"`
	Limits  MeLimits  `json:"limits"`
	Credits int       `json:"credits,omitempty"`
}

// MeAccount describes the account associated with the API key.
type MeAccount struct {
	ID     string `json:"id"`
	Status string `json:"status"`
}

// MeKey describes the active API key metadata.
type MeKey struct {
	Prefix    string   `json:"prefix"`
	Mode      string   `json:"mode"`
	Scopes    []string `json:"scopes"`
	ExpiresAt *string  `json:"expires_at"`
}

// MeLimits describes rate limits for the key.
type MeLimits struct {
	RequestsPerSecond int `json:"requests_per_second"`
}

// Channel represents a connected social media channel.
type Channel struct {
	ChannelID string `json:"channel_id"`
	Network   string `json:"network"`
	// Title is the name of the channel, group, page or board posts go to.
	Title string `json:"title"`
	// ExternalID is the username or id of the channel on the network.
	ExternalID string `json:"external_id,omitempty"`
	// Account is the connected account; only on account:destination channels.
	Account *ChannelAccount `json:"account,omitempty"`
	Active  bool            `json:"active"`
}

// ChannelAccount is the connected account a destination belongs to.
type ChannelAccount struct {
	Title      string `json:"title"`
	ExternalID string `json:"external_id"`
}

// ChannelList represents the response from GET /v1/channels.
type ChannelList struct {
	Data []Channel `json:"data"`
}

// ListPostsParams specifies optional query parameters for ListPosts.
type ListPostsParams struct {
	Limit  int
	Cursor string
	Status PostStatus
	Query  string
}

// PostSummary represents an item in the paginated post listing.
type PostSummary struct {
	PostID      string           `json:"post_id"`
	Status      PostStatus       `json:"status"`
	Title       string           `json:"title,omitempty"`
	Text        string           `json:"text,omitempty"`
	ScheduledAt *string          `json:"scheduled_at"`
	PublishedAt *string          `json:"published_at"`
	Repeat      map[string]any   `json:"repeat,omitempty"`
	Channels    []map[string]any `json:"channels,omitempty"`
	Media       int              `json:"media"`
}

// PostList represents a paginated list of posts.
type PostList struct {
	Data       []PostSummary `json:"data"`
	Total      int           `json:"total"`
	NextCursor *string       `json:"next_cursor"`
}

// PostMedia represents a media attachment on a post.
type PostMedia struct {
	MediaID  string `json:"media_id"`
	Kind     string `json:"kind"`
	MimeType string `json:"mime_type"`
	FileName string `json:"file_name"`
	Alt      string `json:"alt,omitempty"`
	Bytes    int    `json:"bytes"`
	Width    int    `json:"width,omitempty"`
	Height   int    `json:"height,omitempty"`
}

// PostChannelResult represents the delivery state for one target channel.
type PostChannelResult struct {
	ChannelID     *string `json:"channel_id"`
	PublicationID string  `json:"publication_id,omitempty"`
	Status        string  `json:"status"`
	URL           string  `json:"url,omitempty"`
	Error         string  `json:"error,omitempty"`
}

// Post represents a full post resource.
type Post struct {
	PostID          string              `json:"post_id"`
	Status          PostStatus          `json:"status"`
	Title           string              `json:"title,omitempty"`
	Text            string              `json:"text,omitempty"`
	ScheduledAt     *string             `json:"scheduled_at"`
	PublishedAt     *string             `json:"published_at"`
	Repeat          map[string]any      `json:"repeat,omitempty"`
	Media           []PostMedia         `json:"media,omitempty"`
	HasCover        bool                `json:"has_cover,omitempty"`
	AppendSignature bool                `json:"append_signature,omitempty"`
	Settings        []map[string]any    `json:"settings,omitempty"`
	CrossPost       map[string]any      `json:"cross_post,omitempty"`
	Channels        []PostChannelResult `json:"channels,omitempty"`
}

// CreatePostRequest is the request payload for CreatePost.
type CreatePostRequest struct {
	Text             *string                   `json:"text,omitempty"`
	Title            *Nullable[string]         `json:"title,omitempty"`
	ChannelIDs       []string                  `json:"channel_ids,omitempty"`
	ChannelSetID     *string                   `json:"channel_set_id,omitempty"`
	AppendSignature  *bool                     `json:"append_signature,omitempty"`
	SignatureID      *Nullable[string]         `json:"signature_id,omitempty"`
	WatermarkID      *Nullable[string]         `json:"watermark_id,omitempty"`
	FolderID         *Nullable[string]         `json:"folder_id,omitempty"`
	Settings         []map[string]any          `json:"settings,omitempty"`
	CrossPost        *Nullable[map[string]any] `json:"cross_post,omitempty"`
	Repeat           *Nullable[map[string]any] `json:"repeat,omitempty"`
	ChannelOverrides []map[string]any          `json:"channel_overrides,omitempty"`
	ScheduleAt       *string                   `json:"schedule_at,omitempty"`
	Publish          *bool                     `json:"publish,omitempty"`
}

// UpdatePostRequest is the request payload for UpdatePost.
// Omit a field to keep its current value; use Null[T]() to clear nullable fields.
type UpdatePostRequest struct {
	Text             *string                   `json:"text,omitempty"`
	Title            *Nullable[string]         `json:"title,omitempty"`
	ChannelIDs       []string                  `json:"channel_ids,omitempty"`
	AppendSignature  *bool                     `json:"append_signature,omitempty"`
	SignatureID      *Nullable[string]         `json:"signature_id,omitempty"`
	WatermarkID      *Nullable[string]         `json:"watermark_id,omitempty"`
	FolderID         *Nullable[string]         `json:"folder_id,omitempty"`
	Settings         []map[string]any          `json:"settings,omitempty"`
	CrossPost        *Nullable[map[string]any] `json:"cross_post,omitempty"`
	Repeat           *Nullable[map[string]any] `json:"repeat,omitempty"`
	ChannelOverrides []map[string]any          `json:"channel_overrides,omitempty"`
}

// DeleteResult represents the response from delete endpoints.
type DeleteResult struct {
	Deleted bool `json:"deleted"`
}

// StartUploadRequest is the request payload for StartUpload.
type StartUploadRequest struct {
	PostID   string `json:"post_id"`
	FileName string `json:"file_name"`
	ByteSize *int64 `json:"byte_size,omitempty"`
	As       string `json:"as,omitempty"`
}

// StartUploadResponse represents the presigned upload details from StartUpload.
type StartUploadResponse struct {
	UploadID         string `json:"upload_id"`
	UploadURL        string `json:"upload_url"`
	Method           string `json:"method"`
	ExpiresInSeconds int    `json:"expires_in_seconds"`
}

// CompleteUploadRequest is the request payload for CompleteUpload.
type CompleteUploadRequest struct {
	PostID   string            `json:"post_id"`
	As       string            `json:"as,omitempty"`
	Alt      *Nullable[string] `json:"alt,omitempty"`
	FileName string            `json:"file_name,omitempty"`
}

// AddMediaFromURLRequest is the request payload for AddMediaFromURL.
type AddMediaFromURLRequest struct {
	PostID string            `json:"post_id"`
	URL    string            `json:"url"`
	Alt    *Nullable[string] `json:"alt,omitempty"`
}

// AnalyticsParams specifies optional query parameters for GetAnalytics.
type AnalyticsParams struct {
	// Days is the last N days (1-365). Ignored when From is set.
	Days int
	// ChannelID narrows to one channel. Prefer ChannelIDs for several.
	ChannelID string
	// ChannelIDs narrows to several channels from ListChannels.
	ChannelIDs []string
	// Networks narrows to these networks, e.g. "telegram", "instagram".
	Networks []string
	// From is the period start. Overrides Days.
	From time.Time
	// To is the period end, inclusive. Now when zero.
	To time.Time
}

// Analytics represents the response from GET /v1/analytics.
type Analytics struct {
	Publishing PublishingAnalytics `json:"publishing"`
	Audience   []AudienceSeries    `json:"audience"`
	Posts      PostAnalytics       `json:"posts"`
}

// PostAnalytics reports how the posts published in the period are doing.
type PostAnalytics struct {
	// Measured is how many posts the totals cover.
	Measured int         `json:"measured"`
	Totals   PostNumbers `json:"totals"`
	// Posts holds the 20 most recent of them.
	Posts []PostStat `json:"posts"`
}

// PostNumbers holds what a network reports; nil means it does not give that number.
type PostNumbers struct {
	Views    *int `json:"views"`
	Reach    *int `json:"reach"`
	Likes    *int `json:"likes"`
	Comments *int `json:"comments"`
	Shares   *int `json:"shares"`
	Saves    *int `json:"saves"`
	Clicks   *int `json:"clicks"`
}

// PostStat is one published post with its numbers.
type PostStat struct {
	PostNumbers
	PostID    string  `json:"post_id"`
	ChannelID *string `json:"channel_id"`
	Network   *string `json:"network"`
	// Title is the channel's name.
	Title *string `json:"title"`
	// Text is how the post begins.
	Text        string  `json:"text"`
	URL         *string `json:"url"`
	PublishedAt string  `json:"published_at"`
	// ReadAt is when the network was last asked.
	ReadAt string `json:"read_at"`
}

// PublishingAnalytics summarizes publishing outcomes over the requested window.
type PublishingAnalytics struct {
	Days           int              `json:"days"`
	Published      int              `json:"published"`
	Failed         int              `json:"failed"`
	Skipped        int              `json:"skipped"`
	Pending        int              `json:"pending"`
	PerNetwork     []map[string]any `json:"per_network"`
	DailyPublished []map[string]any `json:"daily_published"`
}

// AudienceSeries represents audience size history for one channel.
type AudienceSeries struct {
	ChannelID string          `json:"channel_id"`
	Network   string          `json:"network"`
	Title     string          `json:"title"`
	Change    float64         `json:"change"`
	Points    []AudiencePoint `json:"points"`
}

// AudiencePoint represents a single timestamped audience measurement.
type AudiencePoint struct {
	At      string `json:"at"`
	Members int    `json:"members"`
}

// Webhook represents a configured webhook endpoint.
type Webhook struct {
	ID           string             `json:"id"`
	URL          string             `json:"url"`
	Events       []WebhookEventType `json:"events"`
	Active       bool               `json:"active"`
	FailingSince *string            `json:"failing_since"`
	CreatedAt    string             `json:"created_at"`
	Secret       string             `json:"secret,omitempty"`
}

// WebhookList represents the response from GET /v1/webhooks.
type WebhookList struct {
	Data []Webhook `json:"data"`
}

// CreateWebhookRequest is the request payload for CreateWebhook.
type CreateWebhookRequest struct {
	URL    string             `json:"url"`
	Events []WebhookEventType `json:"events"`
}

// UpdateWebhookRequest is the request payload for UpdateWebhook.
type UpdateWebhookRequest struct {
	URL    *string            `json:"url,omitempty"`
	Events []WebhookEventType `json:"events,omitempty"`
	Active *bool              `json:"active,omitempty"`
}

// WebhookDelivery represents one webhook delivery attempt or queued delivery.
type WebhookDelivery struct {
	ID             string                `json:"id"`
	EventID        string                `json:"event_id"`
	Type           string                `json:"type"`
	Status         WebhookDeliveryStatus `json:"status"`
	Attempt        int                   `json:"attempt"`
	NextAttemptAt  *string               `json:"next_attempt_at"`
	ResponseStatus *int                  `json:"response_status"`
	ResponseMs     *int                  `json:"response_ms"`
	Error          *string               `json:"error"`
	CreatedAt      string                `json:"created_at"`
}

// ListWebhookDeliveriesParams specifies optional query parameters for ListWebhookDeliveries.
type ListWebhookDeliveriesParams struct {
	Limit  int
	Cursor string
}

// WebhookDeliveryList represents a paginated list of webhook deliveries.
type WebhookDeliveryList struct {
	Data       []WebhookDelivery `json:"data"`
	NextCursor *string           `json:"next_cursor"`
}

// WebhookEvent represents the JSON payload delivered to a webhook endpoint.
type WebhookEvent struct {
	ID        string         `json:"id"`
	Type      string         `json:"type"`
	CreatedAt string         `json:"created_at"`
	Data      map[string]any `json:"data"`
}
