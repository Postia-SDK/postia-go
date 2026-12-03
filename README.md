# postia-go

[![Official Postia SDK](https://img.shields.io/badge/Postia-Official%20SDK-000000?style=flat-square)](https://developers.postia.app/)

Official Go SDK for the [Postia API](https://pub.postia.app). Zero external dependencies — built purely on the Go standard library (`net/http`).

Requires **Go 1.21+**.

## Installation

```bash
go get github.com/Postia-SDK/postia-go
```

## Quick Start

```go
package main

import (
	"context"
	"errors"
	"fmt"
	"log"

	postia "github.com/Postia-SDK/postia-go"
)

func main() {
	client := postia.NewClient("pst_live_your_api_key")
	ctx := context.Background()

	// Check account, key, limits, and credits
	me, err := client.GetMe(ctx)
	if err != nil {
		log.Fatal(err)
	}
	fmt.Printf("Credits: %d\n", me.Credits)

	// List connected channels
	channels, err := client.ListChannels(ctx)
	if err != nil {
		log.Fatal(err)
	}

	// Create and schedule a post with an Idempotency-Key
	text := "Hello from Go!"
	post, err := client.CreatePost(ctx, postia.CreatePostRequest{
		Text:       &text,
		ChannelIDs: []string{channels.Data[0].ChannelID},
	}, postia.WithIdempotencyKey("post-create-001"))
	if err != nil {
		var pErr *postia.ProblemError
		if errors.As(err, &pErr) {
			log.Fatalf("API error %d (%s): %s [request_id=%s]",
				pErr.Status, pErr.Code(), pErr.Title, pErr.RequestID)
		}
		log.Fatal(err)
	}

	fmt.Printf("Created draft %s (%s)\n", post.PostID, post.Status)
}
```

## Configuration

```go
client := postia.NewClient(
	"pst_live_...",
	postia.WithBaseURL("https://pub.postia.app"),
	postia.WithHTTPClient(&http.Client{Timeout: 15 * time.Second}),
	postia.WithUserAgent("my-app/1.0"),
)
```

## Nullable Fields on Updates

`UpdatePost` uses `*postia.Nullable[T]` for fields where leaving a field out preserves the existing value while `null` clears it (`title`, `signature_id`, `watermark_id`, `folder_id`, `cross_post`, `repeat`):

```go
_, err := client.UpdatePost(ctx, postID, postia.UpdatePostRequest{
	Title:    postia.Value("Updated title"),
	FolderID: postia.Null[string](), // explicitly clears folder_id
}, postia.WithIdempotencyKey("update-001"))
```

## Error Handling (RFC 9457)

All 4xx/5xx responses return `*postia.ProblemError` parsed from `application/problem+json`:

```go
var pErr *postia.ProblemError
if errors.As(err, &pErr) {
	fmt.Println(pErr.Status)     // e.g. 400, 402, 422, 429
	fmt.Println(pErr.Code())     // e.g. "validation_failed", "credits_exhausted"
	fmt.Println(pErr.RequestID)  // e.g. "req_..."
	fmt.Println(pErr.Errors)     // field-level validation errors
	fmt.Println(pErr.RetryAfter) // *int seconds (if present)
}
```

## Webhook Signature Verification

```go
err := postia.VerifyWebhookSignature(
	rawBody,
	r.Header.Get("Postia-Signature"),
	"whsec_...",
	postia.DefaultWebhookTolerance, // 5 minutes
)
```

## Endpoint Coverage

| Area | Methods |
| --- | --- |
| **Account** | `GetMe`, `ListChannels` |
| **Posts** | `ListPosts`, `CreatePost`, `GetPost`, `UpdatePost`, `DeletePost`, `PublishPost`, `SchedulePost` |
| **Media** | `StartUpload`, `CompleteUpload`, `AddMediaFromURL` |
| **Analytics** | `GetAnalytics` |
| **Webhooks** | `ListWebhooks`, `CreateWebhook`, `GetWebhook`, `UpdateWebhook`, `DeleteWebhook`, `RotateWebhookSecret`, `TestWebhook`, `ListWebhookDeliveries`, `RedeliverWebhook` |

## License

MIT — see [LICENSE](LICENSE).
