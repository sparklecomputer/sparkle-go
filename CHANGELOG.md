# Changelog

## 0.3.0

- `Destinations`, which send the moments you choose to Slack, Zapier, n8n or any API that takes JSON
- `Moments.Packs`, sets of ready-made custom moments for one kind of call, enabled together, and
  `PlanCapabilities.MomentPacks`, whether the plan includes all of them
- `Description`, `Example` and `IncludedInPlan` on `CustomMomentTemplate`. The API now refuses to enable a
  template your plan doesn't include, and leaves its wording empty
- `MomentKinds` on webhooks, the kinds of moment a webhook receives
- `Moment.Conversation`, the call's title, metadata and link to the dashboard, on webhooks and the
  organization's event stream
- `WebhookDelivery.Body`, the JSON an http destination was sent
- On a conversation's own stream, `conversation.ended` now arrives with empty `Metadata`: read it from
  `Conversations.Get` or a webhook

## 0.2.0

- `WithOrganizationID`, for a personal access token when you have several organizations
- `Organizations.List`, the organizations you can use

## 0.1.0

The first version:

- A method for every operation of the public API, checked against its OpenAPI spec
- `Conversations.Stream` and `Events.Stream`, iterators that reconnect and resume
- `VerifyWebhook` for signed webhooks, and `SignWebhook` to test a handler
- Retries with idempotency keys, and iterators over cursor-paged listings
