package postia

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestAllEndpointsAndProblemErrors(t *testing.T) {
	t.Run("GetMe and Auth header", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodGet || r.URL.Path != "/v1/me" {
				t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
			}
			if got := r.Header.Get("Authorization"); got != "Bearer pst_test_123" {
				t.Fatalf("unexpected auth header: %q", got)
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"account":{"id":"acc_1","status":"active"},"key":{"prefix":"pst_test_1","mode":"test","scopes":["posts:read"],"expires_at":null},"limits":{"requests_per_second":5},"credits":20}`))
		}))
		defer srv.Close()

		c := NewClient("pst_test_123", WithBaseURL(srv.URL+"/"))
		me, err := c.GetMe(context.Background())
		if err != nil {
			t.Fatalf("GetMe failed: %v", err)
		}
		if me.Account.ID != "acc_1" || me.Credits != 20 || me.Limits.RequestsPerSecond != 5 {
			t.Fatalf("unexpected me response: %+v", me)
		}
	})

	t.Run("ProblemError RFC 9457", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", "application/problem+json")
			w.Header().Set("Retry-After", "10")
			w.Header().Set("RateLimit-Limit", "5")
			w.Header().Set("RateLimit-Remaining", "0")
			w.Header().Set("RateLimit-Reset", "1")
			w.WriteHeader(http.StatusBadRequest)
			_, _ = w.Write([]byte(`{
				"type":"https://developers.postia.app/errors/validation_failed",
				"title":"The request has invalid fields",
				"status":400,
				"request_id":"req_abc",
				"errors":[{"field":"text","message":"Too long"}]
			}`))
		}))
		defer srv.Close()

		c := NewClient("pst_test_123", WithBaseURL(srv.URL))
		_, err := c.CreatePost(context.Background(), CreatePostRequest{}, WithIdempotencyKey("idem-1"))
		if err == nil {
			t.Fatal("expected error, got nil")
		}
		var pErr *ProblemError
		if !errors.As(err, &pErr) {
			t.Fatalf("expected *ProblemError, got %T", err)
		}
		if pErr.Status != 400 || pErr.Code() != "validation_failed" || pErr.RequestID != "req_abc" {
			t.Fatalf("unexpected problem error: %+v", pErr)
		}
		if len(pErr.Errors) != 1 || pErr.Errors[0].Field != "text" {
			t.Fatalf("unexpected validation errors: %+v", pErr.Errors)
		}
		if pErr.RetryAfter == nil || *pErr.RetryAfter != 10 {
			t.Fatalf("expected RetryAfter=10, got %v", pErr.RetryAfter)
		}
	})

	t.Run("UpdatePost Nullable tri-state and Idempotency-Key", func(t *testing.T) {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Method != http.MethodPatch || r.URL.Path != "/v1/posts/post_1" {
				t.Fatalf("unexpected request: %s %s", r.Method, r.URL.Path)
			}
			if got := r.Header.Get("Idempotency-Key"); got != "idem-patch-1" {
				t.Fatalf("expected Idempotency-Key, got %q", got)
			}
			raw, _ := io.ReadAll(r.Body)
			var decoded map[string]any
			if err := json.Unmarshal(raw, &decoded); err != nil {
				t.Fatalf("invalid json body: %v", err)
			}
			if val, ok := decoded["title"]; !ok || val != nil {
				t.Fatalf("expected explicit null title, got ok=%v val=%v", ok, val)
			}
			if _, ok := decoded["folder_id"]; ok {
				t.Fatalf("expected folder_id to be omitted")
			}
			if decoded["text"] != "updated" {
				t.Fatalf("expected text=updated, got %v", decoded["text"])
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(`{"post_id":"post_1","status":"draft","text":"updated"}`))
		}))
		defer srv.Close()

		c := NewClient("pst_test_123", WithBaseURL(srv.URL))
		txt := "updated"
		post, err := c.UpdatePost(
			context.Background(),
			"post_1",
			UpdatePostRequest{
				Text:  &txt,
				Title: Null[string](),
			},
			WithIdempotencyKey("idem-patch-1"),
		)
		if err != nil {
			t.Fatalf("UpdatePost failed: %v", err)
		}
		if post.PostID != "post_1" || post.Text != "updated" {
			t.Fatalf("unexpected post: %+v", post)
		}
	})

	t.Run("All remaining routes dispatch properly", func(t *testing.T) {
		seen := map[string]bool{}
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			seen[r.Method+" "+r.URL.RequestURI()] = true
			w.Header().Set("Content-Type", "application/json")
			switch {
			case r.Method == http.MethodGet && r.URL.Path == "/v1/channels":
				_, _ = w.Write([]byte(`{"data":[{"channel_id":"ch_1","network":"telegram","title":"News","active":true}]}`))
			case r.Method == http.MethodGet && r.URL.Path == "/v1/posts":
				_, _ = w.Write([]byte(`{"data":[],"total":0,"next_cursor":null}`))
			case r.Method == http.MethodPost && r.URL.Path == "/v1/posts":
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(`{"post_id":"p1","status":"draft"}`))
			case r.Method == http.MethodGet && r.URL.Path == "/v1/posts/p1":
				_, _ = w.Write([]byte(`{"post_id":"p1","status":"draft"}`))
			case r.Method == http.MethodDelete && r.URL.Path == "/v1/posts/p1":
				_, _ = w.Write([]byte(`{"deleted":true}`))
			case r.Method == http.MethodPost && r.URL.Path == "/v1/posts/p1/publish":
				_, _ = w.Write([]byte(`{"post_id":"p1","status":"publishing"}`))
			case r.Method == http.MethodPost && r.URL.Path == "/v1/posts/p1/schedule":
				_, _ = w.Write([]byte(`{"post_id":"p1","status":"scheduled"}`))
			case r.Method == http.MethodPost && r.URL.Path == "/v1/media/uploads":
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(`{"upload_id":"up1","upload_url":"https://upload.example/1","method":"PUT","expires_in_seconds":900}`))
			case r.Method == http.MethodPost && r.URL.Path == "/v1/media/uploads/up1/complete":
				_, _ = w.Write([]byte(`{"post_id":"p1","status":"draft"}`))
			case r.Method == http.MethodPost && r.URL.Path == "/v1/media/from_url":
				_, _ = w.Write([]byte(`{"post_id":"p1","status":"draft"}`))
			case r.Method == http.MethodGet && r.URL.Path == "/v1/analytics":
				_, _ = w.Write([]byte(`{"publishing":{"days":7,"published":1,"failed":0,"skipped":0,"pending":0,"per_network":[],"daily_published":[]},"audience":[]}`))
			case r.Method == http.MethodGet && r.URL.Path == "/v1/webhooks":
				_, _ = w.Write([]byte(`{"data":[]}`))
			case r.Method == http.MethodPost && r.URL.Path == "/v1/webhooks":
				w.WriteHeader(http.StatusCreated)
				_, _ = w.Write([]byte(`{"id":"wh1","url":"https://example.com/hook","events":["post.published"],"active":true,"failing_since":null,"created_at":"2026-01-01T00:00:00Z","secret":"whsec_123"}`))
			case r.Method == http.MethodGet && r.URL.Path == "/v1/webhooks/wh1":
				_, _ = w.Write([]byte(`{"id":"wh1","url":"https://example.com/hook","events":["post.published"],"active":true,"failing_since":null,"created_at":"2026-01-01T00:00:00Z"}`))
			case r.Method == http.MethodPatch && r.URL.Path == "/v1/webhooks/wh1":
				_, _ = w.Write([]byte(`{"id":"wh1","url":"https://example.com/hook","events":["post.published"],"active":true,"failing_since":null,"created_at":"2026-01-01T00:00:00Z"}`))
			case r.Method == http.MethodDelete && r.URL.Path == "/v1/webhooks/wh1":
				_, _ = w.Write([]byte(`{"deleted":true}`))
			case r.Method == http.MethodPost && r.URL.Path == "/v1/webhooks/wh1/rotate_secret":
				_, _ = w.Write([]byte(`{"id":"wh1","url":"https://example.com/hook","events":["post.published"],"active":true,"failing_since":null,"created_at":"2026-01-01T00:00:00Z","secret":"whsec_new"}`))
			case r.Method == http.MethodPost && r.URL.Path == "/v1/webhooks/wh1/test":
				w.WriteHeader(http.StatusAccepted)
				_, _ = w.Write([]byte(`{"id":"del1","event_id":"evt_1","type":"ping","status":"pending","attempt":0,"next_attempt_at":null,"response_status":null,"response_ms":null,"error":null,"created_at":"2026-01-01T00:00:00Z"}`))
			case r.Method == http.MethodGet && r.URL.Path == "/v1/webhooks/wh1/deliveries":
				_, _ = w.Write([]byte(`{"data":[],"next_cursor":null}`))
			case r.Method == http.MethodPost && r.URL.Path == "/v1/webhooks/wh1/deliveries/del1/redeliver":
				w.WriteHeader(http.StatusAccepted)
				_, _ = w.Write([]byte(`{"id":"del2","event_id":"evt_1","type":"post.published","status":"pending","attempt":0,"next_attempt_at":null,"response_status":null,"response_ms":null,"error":null,"created_at":"2026-01-01T00:00:00Z"}`))
			default:
				t.Fatalf("unexpected route: %s %s", r.Method, r.URL.RequestURI())
			}
		}))
		defer srv.Close()

		ctx := context.Background()
		c := NewClient("pst_test_123", WithBaseURL(srv.URL))

		if _, err := c.ListChannels(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := c.ListPosts(ctx, &ListPostsParams{Limit: 10, Status: PostStatusDraft}); err != nil {
			t.Fatal(err)
		}
		txt := "hi"
		if _, err := c.CreatePost(ctx, CreatePostRequest{Text: &txt}); err != nil {
			t.Fatal(err)
		}
		if _, err := c.GetPost(ctx, "p1"); err != nil {
			t.Fatal(err)
		}
		if _, err := c.DeletePost(ctx, "p1"); err != nil {
			t.Fatal(err)
		}
		if _, err := c.PublishPost(ctx, "p1"); err != nil {
			t.Fatal(err)
		}
		if _, err := c.SchedulePost(ctx, "p1", "2026-12-24T09:00:00Z"); err != nil {
			t.Fatal(err)
		}
		if _, err := c.StartUpload(ctx, StartUploadRequest{PostID: "p1", FileName: "a.jpg"}); err != nil {
			t.Fatal(err)
		}
		if _, err := c.CompleteUpload(ctx, "up1", CompleteUploadRequest{PostID: "p1"}); err != nil {
			t.Fatal(err)
		}
		if _, err := c.AddMediaFromURL(ctx, AddMediaFromURLRequest{PostID: "p1", URL: "https://example.com/a.jpg"}); err != nil {
			t.Fatal(err)
		}
		if _, err := c.GetAnalytics(ctx, &AnalyticsParams{Days: 7, ChannelID: "ch_1"}); err != nil {
			t.Fatal(err)
		}
		if _, err := c.ListWebhooks(ctx); err != nil {
			t.Fatal(err)
		}
		if _, err := c.CreateWebhook(ctx, CreateWebhookRequest{URL: "https://example.com/hook", Events: []WebhookEventType{WebhookEventPostPublished}}); err != nil {
			t.Fatal(err)
		}
		if _, err := c.GetWebhook(ctx, "wh1"); err != nil {
			t.Fatal(err)
		}
		active := true
		if _, err := c.UpdateWebhook(ctx, "wh1", UpdateWebhookRequest{Active: &active}); err != nil {
			t.Fatal(err)
		}
		if _, err := c.DeleteWebhook(ctx, "wh1"); err != nil {
			t.Fatal(err)
		}
		if _, err := c.RotateWebhookSecret(ctx, "wh1"); err != nil {
			t.Fatal(err)
		}
		if _, err := c.TestWebhook(ctx, "wh1"); err != nil {
			t.Fatal(err)
		}
		if _, err := c.ListWebhookDeliveries(ctx, "wh1", &ListWebhookDeliveriesParams{Limit: 5}); err != nil {
			t.Fatal(err)
		}
		if _, err := c.RedeliverWebhook(ctx, "wh1", "del1"); err != nil {
			t.Fatal(err)
		}

		if len(seen) != 20 {
			t.Fatalf("expected 20 distinct calls in this subtest, got %d", len(seen))
		}
	})
}

func TestVerifyWebhookSignature(t *testing.T) {
	now := time.Unix(1700000000, 0)
	payload := []byte(`{"id":"evt_1","type":"post.published","created_at":"2026-12-24T09:00:03Z","data":{}}`)
	secret := "whsec_test_secret"

	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("1700000000."))
	mac.Write(payload)
	sig := hex.EncodeToString(mac.Sum(nil))
	header := fmt.Sprintf("t=1700000000,v1=%s", sig)

	if err := verifyWebhookSignatureAt(payload, header, secret, DefaultWebhookTolerance, now); err != nil {
		t.Fatalf("expected valid signature, got %v", err)
	}
	if err := verifyWebhookSignatureAt(payload, header, secret, 5*time.Minute, now.Add(6*time.Minute)); err == nil {
		t.Fatal("expected expired signature error")
	}
	if err := verifyWebhookSignatureAt(payload, header, "wrong_secret", DefaultWebhookTolerance, now); err == nil {
		t.Fatal("expected invalid signature error")
	}
	if err := verifyWebhookSignatureAt(payload, "", secret, DefaultWebhookTolerance, now); err == nil {
		t.Fatal("expected missing header error")
	}
}
