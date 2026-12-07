# Changelog

## 0.2.0

- `WithOrganizationID`, for a personal access token when you have several organizations
- `Organizations.List`, the organizations you can use

## 0.1.0

The first version:

- A method for every operation of the public API, checked against its OpenAPI spec
- `Conversations.Stream` and `Events.Stream`, iterators that reconnect and resume
- `VerifyWebhook` for signed webhooks, and `SignWebhook` to test a handler
- Retries with idempotency keys, and iterators over cursor-paged listings
