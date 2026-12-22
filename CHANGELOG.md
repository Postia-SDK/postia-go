# Changelog

All notable changes to this project will be documented in this file.

The format is based on [Keep a Changelog](https://keepachangelog.com/en/1.1.0/),
and this project adheres to [Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [1.2.0] - 2026-12-22

### Added

- Types for `posts` in the analytics response: views, reach, likes, comments, shares, saves and clicks, in total and per post. A number the network does not give is null.

## [1.1.0] - 2026-12-04

### Added

- Analytics filters: period (`from` / `to`), networks and several channels at once.
- Channel `external_id` (username or id on the network) and `account` (the connected account of a destination).

### Changed

- A destination channel's `title` is now its own name instead of "account / destination".

## [1.0.0] - 2026-12-03

### Added

- Initial release of the official Postia Go SDK (`github.com/Postia-SDK/postia-go`) built solely on the Go standard library (`net/http`).
- Full coverage of all 22 Postia OpenAPI 3.1 endpoints:
  - **Account & Channels**: `GetMe`, `ListChannels`
  - **Posts**: `ListPosts`, `CreatePost`, `GetPost`, `UpdatePost`, `DeletePost`, `PublishPost`, `SchedulePost`
  - **Media**: `StartUpload`, `CompleteUpload`, `AddMediaFromURL`
  - **Analytics**: `GetAnalytics`
  - **Webhooks**: `ListWebhooks`, `CreateWebhook`, `GetWebhook`, `UpdateWebhook`, `DeleteWebhook`, `RotateWebhookSecret`, `TestWebhook`, `ListWebhookDeliveries`, `RedeliverWebhook`
- Bearer token authentication via `NewClient(apiKey, ...)` with functional options (`WithBaseURL`, `WithHTTPClient`, `WithUserAgent`).
- `Idempotency-Key` support for mutating requests via `WithIdempotencyKey`.
- Explicit tri-state `Nullable[T]` (`Value`, `Null`) support for partial updates in `UpdatePost`.
- RFC 9457 `application/problem+json` error handling via `*ProblemError` (status, error `Code()`, title, detail, `RequestID`, field-level `Errors`, and `RetryAfter`) plus rate-limit response header parsing.
- HMAC-SHA256 webhook signature verification via `VerifyWebhookSignature` with replay tolerance (`DefaultWebhookTolerance`).
