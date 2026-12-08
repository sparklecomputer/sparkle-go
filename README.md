# sparkle-go

The Go SDK for [Sparkle](https://www.sparkle.ai): send a live transcript, get a typed event the moment
something happens in the conversation, such as a decision, a request or a knowledge gap.

- Every operation of the public API, checked against its OpenAPI spec
- Iterators for event streams and listings
- No dependencies beyond the standard library; Go 1.24 or later

```sh
go get github.com/sparklecomputer/sparkle-go/sparkle
```

## Quickstart

### 1. Create a conversation

Get an API key from the dashboard and set it as `SPARKLE_API_KEY`. Use a `spk_test_…` key while you
build: test keys are never billed.

```go
import "github.com/sparklecomputer/sparkle-go/sparkle"

client, err := sparkle.New() // reads SPARKLE_API_KEY
if err != nil {
	return err
}

created, err := client.Conversations.Create(ctx, sparkle.CreateConversationParams{
	Title:       "Acme renewal",
	MomentTypes: []string{sparkle.KindDecision, sparkle.KindRequestDo, sparkle.KindKnowledgeGap},
	WebhookURL:  "https://yourapp.com/hooks/sparkle",
})
if err != nil {
	return err
}
id := created.Conversation.ID
// created.Webhook.Secret signs this conversation's deliveries. It is shown only here, so store it.
```

Leave out `MomentTypes` to detect every built-in kind and every live custom moment.

### 2. Send turns

Send what was said as it is said. Each turn has your own `ID`: sending the same `ID` again replaces
the turn, so interim text and corrections never duplicate. Only `Final` turns are read for moments.

```go
err = client.Conversations.Turns.Send(ctx, id, []sparkle.TurnInput{{
	ID:      "t_812",
	Final:   true,
	Speaker: "spk_2", // stable per person
	Name:    "Dana Ruiz",
	Channel: sparkle.ChannelRemote, // ChannelMic for whoever runs the capture
	Start:   778.2,                 // seconds from the conversation's StartedAt
	End:     781.0,
	Text:    "I'll get the SSO fix out by Friday.",
}})
```

Send as many turns as you have: the SDK splits them into requests of 500 and sends them in order.

### 3. Stream moments

```go
for event, err := range client.Conversations.Stream(ctx, id, nil) {
	if err != nil {
		return err
	}
	if moment, ok := event.Data.(*sparkle.Moment); ok {
		fmt.Println(moment.Kind, moment.Speaker, moment.Text)
	}
}
// The loop ends after conversation.ended, once the last moment has arrived.
```

The stream sends the moments already detected first, then each new one as it happens, and
`conversation.ended` after the last. When the call is over, end the conversation from wherever sends
the turns; the moments still pending arrive within seconds, and then the loop above finishes:

```go
_, err = client.Conversations.End(ctx, id)
```

If the connection drops, the stream reconnects and resumes after the last event it received. It yields
an error and stops when the API refuses it, for example with a revoked key (401) or an unknown
conversation (404), and when `ctx` ends. Options:

```go
client.Conversations.Stream(ctx, id, &sparkle.StreamParams{
	LastEventID: saved,            // resume after a restart: save event.StreamID as you read
	IdleTimeout: 90 * time.Second, // the default: reconnect after this long without even a heartbeat
	KeepOpen:    true,             // keep reading after conversation.ended
	OnConnection: func(err error) { // each time it connects (nil), or is about to try again (why)
		log.Println("stream:", err)
	},
})
```

While you develop, `client.Events.Stream(ctx, nil)` follows every test conversation of the organization
at once, from now on and without a public URL. It is the stream behind `sparkle listen`. It can miss
events and refuses live keys (403, `forbidden.event_stream_live_key`): in production, use webhooks.

### 4. Verify a webhook

Every webhook carries a `Sparkle-Signature` header. `VerifyWebhook` reads the request's body, checks
the signature and returns the typed event:

```go
http.HandleFunc("POST /hooks/sparkle", func(w http.ResponseWriter, r *http.Request) {
	event, err := sparkle.VerifyWebhook(r, os.Getenv("SPARKLE_WEBHOOK_SECRET"))
	if err != nil {
		http.Error(w, "invalid webhook", http.StatusBadRequest)
		return
	}
	if moment, ok := event.Data.(*sparkle.Moment); ok && moment.Kind == sparkle.KindRequestDo {
		// Queue the follow-up; answer quickly and do slow work afterwards.
	}
	w.WriteHeader(http.StatusNoContent)
})
```

Call it before anything else reads the body: re-encoded JSON won't match. A signature that is missing,
wrong or more than 5 minutes old is `sparkle.ErrInvalidSignature`. For a body you already hold, use
`VerifyWebhookPayload`. To test a handler, sign a body of your own with `SignWebhook`.

An event can arrive more than once, retried or replayed: drop an `event.ID` you already handled.

A webhook gets every kind of moment unless you choose some:

```go
client.Webhooks.Update(ctx, id, sparkle.UpdateWebhookParams{
	MomentKinds: []string{sparkle.KindDecision, "pricing_objection"}, // []string{} goes back to every kind
})
```

Its other events still arrive. To check that you have all of an ended call's moments, add up
`Summary.MomentsByKind` for the kinds you chose: `Summary.MomentsCount` counts every kind.

## Events

`event.Data` depends on `event.Type`:

| `Type`                 | `Data`                                                                             |
| ---------------------- | ---------------------------------------------------------------------------------- |
| `moment.detected`      | `*sparkle.Moment`                                                                  |
| `conversation.created` | `*sparkle.Conversation`                                                            |
| `conversation.ended`   | `*sparkle.ConversationEnded`, with the `Conversation`, its `Summary` and `Reason`  |
| `conversation.deleted` | `*sparkle.DeletedConversation`                                                     |
| `webhook.ping`         | `*sparkle.WebhookPing`                                                             |
| `stream.reset`         | `*sparkle.StreamReset`: the organization's stream missed events no longer held     |
| any other              | `json.RawMessage`: an event type newer than this version of the SDK                |

On webhooks and the organization's stream, a moment also has its call's title, your metadata and a link
that opens the call in the dashboard:

```go
if moment, ok := event.Data.(*sparkle.Moment); ok && moment.Conversation != nil {
	call := moment.Conversation
	fmt.Println(call.Title, call.Metadata["lead_id"], call.URL)
}
```

A conversation's own stream leaves your metadata out, since you may relay it to a web page:
`moment.Conversation` is nil there, and the `Conversation` in `conversation.ended` has empty `Metadata`.

`event.Raw` is the whole event as it arrived, with any field the SDK doesn't know. Store or forward it
rather than a re-encoded event.

The API can also add enum values and moment kinds, which arrive as plain strings: give a `switch` on
one a `default`.

## Resources

| Call                                                                | API                                                  |
| ------------------------------------------------------------------- | ---------------------------------------------------- |
| `Conversations.Create(ctx, params)`                                 | `POST /conversations`                                |
| `Conversations.Import(ctx, params)`                                 | `POST /conversations/import`                         |
| `Conversations.Get(ctx, id)`                                        | `GET /conversations/{id}`                            |
| `Conversations.List(ctx, params)`                                   | `GET /conversations`                                 |
| `Conversations.End(ctx, id)`                                        | `POST /conversations/{id}/end`                       |
| `Conversations.Delete(ctx, id)`                                     | `DELETE /conversations/{id}`                         |
| `Conversations.Stream(ctx, id, params)`                             | `GET /conversations/{id}/stream`                     |
| `Conversations.SendBot(ctx, id, params)`                            | `POST /conversations/{id}/bot`                       |
| `Conversations.Turns.Send(ctx, id, turns)`                          | `POST /conversations/{id}/turns`, 500 per request    |
| `Conversations.Turns.List(ctx, id, params)`                         | `GET /conversations/{id}/turns`                      |
| `Conversations.Moments.List(ctx, id, params)`                       | `GET /conversations/{id}/moments`                    |
| `Conversations.Deliveries.List(ctx, id, params)`                    | `GET /conversations/{id}/deliveries`                 |
| `Conversations.Audio.CreateSession(ctx, id, params)`                | `POST /conversations/{id}/audio-sessions`            |
| `Moments.Create(ctx, params)`                                       | `POST /moments`                                      |
| `Moments.Get(ctx, id)`, `Update(ctx, id, params)`, `Delete(ctx, id)` | `/moments/{id}`                                     |
| `Moments.List(ctx, params)`                                         | `GET /moments`                                       |
| `Moments.EvaluateDraft(ctx, params)`                                | `POST /moments/evaluate`                             |
| `Moments.Evaluate(ctx, id, params)`                                 | `POST /moments/{id}/evaluate`                        |
| `Moments.Versions.List(ctx, id, params)`                            | `GET /moments/{id}/versions`                         |
| `Moments.Versions.Shadow(ctx, id, n)`, `Promote(ctx, id, n)`        | `POST /moments/{id}/versions/{n}/…`                  |
| `Moments.Versions.StopShadow(ctx, id, n)`                           | `DELETE /moments/{id}/versions/{n}/shadow`           |
| `Moments.Fires.List(ctx, id, params)`                               | `GET /moments/{id}/fires`                            |
| `Moments.Templates.List(ctx)`, `Enable(ctx, name)`                  | `/moments/templates`                                 |
| `Moments.Packs.List(ctx)`, `Enable(ctx, name)`                      | `/moments/packs`                                     |
| `Webhooks.Create(ctx, params)`                                      | `POST /webhooks`                                     |
| `Webhooks.Get(ctx, id)`, `Update(ctx, id, params)`, `Delete(ctx, id)` | `/webhooks/{id}`                                   |
| `Webhooks.List(ctx, params)`                                        | `GET /webhooks`                                      |
| `Webhooks.RotateSecret(ctx, id, params)`                            | `POST /webhooks/{id}/rotate-secret`                  |
| `Webhooks.Test(ctx, id)`                                            | `POST /webhooks/{id}/test`                           |
| `Webhooks.Deliveries.List(ctx, webhookID, params)`                  | `GET /webhooks/{id}/deliveries`                      |
| `Webhooks.Deliveries.Replay(ctx, webhookID, deliveryID)`            | `POST /webhooks/{id}/deliveries/{deliveryId}/replay` |
| `Webhooks.Deliveries.ReplaySkipped(ctx, webhookID)`                 | `POST /webhooks/{id}/deliveries/replay-skipped`      |
| `Destinations.Create(ctx, params)`                                  | `POST /destinations`                                 |
| `Destinations.Get(ctx, id)`, `Update(ctx, id, params)`, `Delete(ctx, id)` | `/destinations/{id}`                           |
| `Destinations.List(ctx, params)`                                    | `GET /destinations`                                  |
| `Destinations.Test(ctx, id)`                                        | `POST /destinations/{id}/test`                       |
| `Destinations.Deliveries.List(ctx, destinationID, params)`          | `GET /destinations/{id}/deliveries`                  |
| `Destinations.Deliveries.Replay(ctx, destinationID, deliveryID)`    | `POST /destinations/{id}/deliveries/{deliveryId}/replay` |
| `Destinations.Deliveries.ReplaySkipped(ctx, destinationID)`         | `POST /destinations/{id}/deliveries/replay-skipped`  |
| `Connections.Create(ctx, params)`                                   | `POST /connections`                                  |
| `Connections.Get(ctx, id)`, `Update(ctx, id, params)`, `Delete(ctx, id)` | `/connections/{id}`                             |
| `Connections.List(ctx, params)`                                     | `GET /connections`                                   |
| `Connections.RotateURL(ctx, id)`                                    | `POST /connections/{id}/rotate-url`                  |
| `Connections.Test(ctx, id)`                                         | `POST /connections/{id}/test`                        |
| `Connections.Events.List(ctx, id)`                                  | `GET /connections/{id}/events`                       |
| `Connections.Payloads.List(ctx, id)`                                | `GET /connections/{id}/payloads`                     |
| `Connections.Payloads.Rerun(ctx, id, payloadID)`                    | `POST /connections/{id}/payloads/{payload_id}/rerun` |
| `Events.Stream(ctx, params)`                                        | `GET /events/stream`, test events, for development   |
| `Me.Get(ctx)`                                                       | `GET /me`                                            |
| `Organizations.List(ctx)`                                           | `GET /organizations`                                 |
| `Plan.Get(ctx)`                                                     | `GET /plan`                                          |

Every method but the two `Stream`s also takes `sparkle.WithIdempotencyKey(key)` and
`sparkle.WithRequestTimeout(d)` as its last arguments.

## Parameters

A field left at its zero value isn't sent. Where the API tells zero or empty from absent, so can you:

```go
client.Webhooks.Update(ctx, id, sparkle.UpdateWebhookParams{
	IsActive: sparkle.Ptr(false), // a pointer: nil leaves it as it is
	Metadata: map[string]any{},   // empty clears it; nil leaves it as it is
})
```

Slices work like maps. Parameters that may be left out altogether, such as a listing's, are passed as
pointers: pass `nil` for none.

## Destinations

A destination sends the moments you choose straight to Slack, Zapier, n8n or any API that takes JSON,
with no server of yours in between:

```go
destination, err := client.Destinations.Create(ctx, sparkle.CreateDestinationParams{
	Name:          "CRM notes",
	URL:           "https://api.yourcrm.com/notes",
	MomentKinds:   []string{sparkle.KindDecision, "pricing_objection"},
	MinConfidence: 0.8,
	Headers:       map[string]string{"Authorization": "Bearer …"},
	Body:          `{"lead": "{{conversation.metadata.lead_id}}", "note": "{{moment.title}}"}`,
})
// ...
result, err := client.Destinations.Test(ctx, destination.ID) // sends a made-up moment now
```

The placeholders are filled in from each moment and its call. When a call doesn't have a piece of
metadata you use, nothing is sent, and the delivery in `Destinations.Deliveries.List` says what was
missing. Leave out `Body` to send the standard `moment.detected` event. For Slack, set `Preset` to
`sparkle.DestinationPresetSlack` and leave out `Body` to get a ready-made message.

Header values can't be read back, so an update replaces all of them:

```go
client.Destinations.Update(ctx, destination.ID, sparkle.UpdateDestinationParams{
	Headers: map[string]string{}, // removes them all; nil leaves them as they are
})
```

`Destinations.List` and `Get` return webhooks too. Create and change those with `client.Webhooks`.

## Custom moments

`client.Moments` holds your own moment types, written in plain English. Their name is the kind their
moments carry, beside the built-in kinds.

**Define and evaluate.** Try a definition on a transcript before saving it: your own turns, or a
stored conversation's. Label the turns it should fire on to get hits, misses, false fires and a
suggestion for the wording.

```go
definition := sparkle.CreateCustomMomentParams{
	Name:    "pricing_objection",
	When:    "The customer pushes back on price, asks for a discount, or compares us to a cheaper option.",
	NotWhen: "Price is only mentioned, or asked about without resistance.",
}

trial, err := client.Moments.EvaluateDraft(ctx, sparkle.EvaluateCustomMomentDraftParams{
	Definition:     definition,
	ConversationID: "cnv_…",
	Expected:       []string{"t_12", "t_40"},
})
```

An evaluation reads up to 1,000 turns and can take 30 seconds or more, so `Evaluate` and
`EvaluateDraft` wait 100 seconds per attempt instead of the client's timeout; `WithRequestTimeout`
changes it. They never retry a timeout: the first run may still be going, and a retry would only get a
409 for its `Idempotency-Key`. Other retryable failures retry as usual.

**Enable.** Save it, a draft at version 1, then make it live. From then on, conversations detect it
when their `MomentTypes` are empty or name it.

```go
moment, err := client.Moments.Create(ctx, definition)
// ...
_, err = client.Moments.Update(ctx, moment.ID, sparkle.UpdateCustomMomentParams{
	Status: sparkle.CustomMomentLive,
})
```

A ready-made one skips both steps: `client.Moments.Templates.List(ctx)` returns them, and
`client.Moments.Templates.Enable(ctx, "risk_or_blocker")` creates it live.

A pack enables all the ready-made ones for one kind of call. `client.Moments.Packs.List(ctx)` returns the
packs:

```go
pack, err := client.Moments.Packs.Enable(ctx, "meetings")
// pack.Enabled are live now; pack.Kept you already had, and they stay as they were
```

The meetings pack and its moments are on every plan, the others on paid plans. Where `IncludedInPlan` is
false, you still get a `Description` and, for each moment, an `Example`. Its wording comes empty, and
enabling it fails with the code `plan.capability_required`.

**Shadow version 2.** Changing the wording, timing or bar makes a new version while the live one keeps
running. Run version 2 in shadow beside it: its moments are kept for the comparison and never sent to
streams or webhooks.

```go
edited, err := client.Moments.Update(ctx, moment.ID, sparkle.UpdateCustomMomentParams{
	NotWhen: sparkle.Ptr("Price is only mentioned, or about a different product."),
})
// ...
_, err = client.Moments.Versions.Shadow(ctx, moment.ID, edited.Version)

// Later: what each version fired on, on the same conversations
versions, err := client.Moments.Versions.List(ctx, moment.ID, nil)
// versions.Comparison has Both, OnlyLive and OnlyShadow; it is nil with no shadow
```

**Promote.** When the shadow does better, make it the live version. The version that was live is
archived.

```go
_, err = client.Moments.Versions.Promote(ctx, moment.ID, edited.Version)
```

## Pagination

`List` methods are cursor-paged. Range over one to walk every page, each fetched as the loop reaches
it:

```go
for conversation, err := range client.Conversations.List(ctx, &sparkle.ListParams{Limit: 100}) {
	if err != nil {
		return err
	}
	fmt.Println(conversation.ID, conversation.Status)
}
```

Or get one page with `ListPage`:

```go
page, err := client.Conversations.ListPage(ctx, nil)
// ...
next := page.NextCursor() // the ListParams Cursor of the next page, empty on the last one
```

Templates, packs, versions, and a connection's events and payloads aren't paged: their `List` returns
them all at once.

## Errors

A failed call returns a `*sparkle.Error`, which carries the API's problem details:

```go
_, err := client.Conversations.Get(ctx, "cnv_missing")
var apiErr *sparkle.Error
if errors.As(err, &apiErr) {
	apiErr.Status      // 404
	apiErr.Code        // machine-readable, such as "not_found.conversation"
	apiErr.Detail      // what went wrong this time
	apiErr.RequestID   // quote it to support
	apiErr.Retryable() // no response, a 408, a 429, a 5xx, or a 409 for a key still in progress
}
```

A request that got no response has `Status` 0 and `Code` `network.error` or `network.timeout`. A
success whose body isn't the expected JSON, such as a proxy's page, has `Code`
`response.invalid_json`. When `ctx` is what ended the call, the error is the context's instead:
`errors.Is(err, context.Canceled)`.

## Retries and idempotency

A call that fails with a retryable error is retried twice with exponential backoff, or after the
`Retry-After` the API asks for, up to a minute. Every call that writes, deletes aside, carries an
`Idempotency-Key`, the same on each retry, so the API runs it once. Pass your own key to make a call
safe to repeat across restarts:

```go
client.Conversations.End(ctx, id, sparkle.WithIdempotencyKey("end-"+id))
```

## Configuration

```go
client, err := sparkle.New(
	sparkle.WithAPIKey("spk_live_…"),                         // or SPARKLE_API_KEY
	sparkle.WithBaseURL("https://api.sparkle.ai/public/v1"),  // the default, or SPARKLE_BASE_URL
	sparkle.WithTimeout(time.Minute),                         // the default, per attempt
	sparkle.WithMaxRetries(2),                                // the default
	sparkle.WithHTTPClient(&http.Client{Transport: custom}),
)
```

Keep live keys on your server: anyone who holds one can act for your organization.

`WithAPIKey` also takes a personal access token, `pat_…`. If you have several organizations, say which
one to use:

```go
client, err := sparkle.New(sparkle.WithAPIKey("pat_…"), sparkle.WithOrganizationID("org_…"))
```

To find the ID, range over `client.Organizations.List(ctx)`, which works without the option. API keys,
and tokens of people with one organization, don't need it.
