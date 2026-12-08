package spectest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"maps"
	"net/http"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/sparklecomputer/sparkle-go/sparkle"
)

var (
	turns = []sparkle.TurnInput{{
		ID: "t_1", Final: true, Speaker: "dana", Name: "Dana", Channel: sparkle.ChannelRemote, Start: 1, End: 2.5,
		Text: "I'll send the notes tonight.",
	}}
	metadata   = map[string]any{"account": "acme"}
	headers    = map[string]string{"Authorization": "Bearer 1"}
	examples   = &sparkle.MomentExamples{Fire: []string{"That's over budget."}, Skip: []string{"What does it cost?"}}
	definition = sparkle.CreateCustomMomentParams{
		Name: "pricing_objection", When: "The customer pushes back on price.", NotWhen: "Price is only mentioned.",
		Examples: examples, Timing: sparkle.TimingAct, MinConfidence: sparkle.Ptr(0.6), Label: "Pricing objection",
		Color: sparkle.ColorRed,
	}
	page  = &sparkle.ListParams{Limit: 5, Cursor: "c1"}
	since = time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)
)

type items[T any] struct {
	Items []T `json:"items"`
}

// calls has one call for each operation of the spec, by operationId, with every parameter set. Each
// returns the decoded response, or nil when the operation answers without a body.
//
// To add an operation: write its method in the SDK, then add its call here. The tests below check the
// request it sends and the response it reads.
var calls = map[string]func(context.Context, *sparkle.Client) (any, error){
	"listConnections": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Connections.ListPage(ctx, page)
	},
	"createConnection": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Connections.Create(ctx, sparkle.CreateConnectionParams{
			Vendor: sparkle.SourceWebhook, Name: "Dialer", Environment: sparkle.EnvironmentTest,
			Mode: sparkle.ConnectionModeTurns, Signed: true, MomentTypes: []string{sparkle.KindDecision},
			Credentials: &sparkle.ConnectionCredentials{VerificationSecret: "whsec_1"},
		})
	},
	"getConnection": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Connections.Get(ctx, "con_1")
	},
	"updateConnection": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Connections.Update(ctx, "con_1", sparkle.UpdateConnectionParams{
			Name: sparkle.Ptr("Dialer"), Status: sparkle.ConnectionDisabled, Mode: sparkle.ConnectionModeTranscript,
			MomentTypes: []string{sparkle.KindDecision},
			Credentials: &sparkle.ConnectionCredentials{VerificationSecret: "whsec_1"},
		})
	},
	"deleteConnection": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return nil, c.Connections.Delete(ctx, "con_1")
	},
	"rotateConnectionURL": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Connections.RotateURL(ctx, "con_1")
	},
	"testConnection": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Connections.Test(ctx, "con_1")
	},
	"listConnectionEvents": func(ctx context.Context, c *sparkle.Client) (any, error) {
		events, err := c.Connections.Events.List(ctx, "con_1")
		return items[sparkle.ConnectionEvent]{events}, err
	},
	"listConnectionPayloads": func(ctx context.Context, c *sparkle.Client) (any, error) {
		payloads, err := c.Connections.Payloads.List(ctx, "con_1")
		return items[sparkle.ConnectionPayload]{payloads}, err
	},
	"rerunConnectionPayload": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Connections.Payloads.Rerun(ctx, "con_1", "cev_1")
	},

	"listConversations": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Conversations.ListPage(ctx, page)
	},
	"createConversation": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Conversations.Create(ctx, sparkle.CreateConversationParams{
			Title: "Renewal", MomentTypes: []string{sparkle.KindDecision}, Metadata: metadata,
			WebhookURL: "https://example.com/sparkle", Receivers: []sparkle.SourceKind{sparkle.SourceRecall}, StartedAt: since,
		})
	},
	"importConversation": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Conversations.Import(ctx, sparkle.ImportConversationParams{
			Turns: turns, Title: "Renewal", MomentTypes: []string{sparkle.KindDecision}, Metadata: metadata,
			WebhookURL: "https://example.com/sparkle",
		})
	},
	"getConversation": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Conversations.Get(ctx, "cnv_1")
	},
	"deleteConversation": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return nil, c.Conversations.Delete(ctx, "cnv_1")
	},
	"endConversation": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Conversations.End(ctx, "cnv_1")
	},
	"sendConversationBot": func(ctx context.Context, c *sparkle.Client) (any, error) {
		params := sparkle.SendBotParams{MeetingURL: "https://zoom.us/j/1", Name: "Notes"}
		return c.Conversations.SendBot(ctx, "cnv_1", params)
	},
	"openConversationStream": func(ctx context.Context, c *sparkle.Client) (any, error) {
		var events []*sparkle.Event
		for event, err := range c.Conversations.Stream(ctx, "cnv_1", nil) {
			if err != nil {
				return nil, err
			}
			events = append(events, event)
		}
		return events, nil
	},
	"addConversationTurns": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return nil, c.Conversations.Turns.Send(ctx, "cnv_1", turns)
	},
	"listConversationTurns": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Conversations.Turns.ListPage(ctx, "cnv_1", page)
	},
	"listConversationMoments": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Conversations.Moments.ListPage(ctx, "cnv_1", page)
	},
	"listConversationDeliveries": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Conversations.Deliveries.ListPage(ctx, "cnv_1", page)
	},
	"createAudioSession": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Conversations.Audio.CreateSession(ctx, "cnv_1", sparkle.CreateAudioSessionParams{
			Source: sparkle.AudioLocal, SampleRate: 48000, Language: "pt-BR",
		})
	},

	"listCustomMoments": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Moments.ListPage(ctx, page)
	},
	"createCustomMoment": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Moments.Create(ctx, definition)
	},
	"getCustomMoment": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Moments.Get(ctx, "mdef_1")
	},
	"updateCustomMoment": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Moments.Update(ctx, "mdef_1", sparkle.UpdateCustomMomentParams{
			When: &definition.When, NotWhen: &definition.NotWhen, Examples: examples, Timing: sparkle.TimingAnswer,
			MinConfidence: sparkle.Ptr(0.7), Label: &definition.Label, Color: sparkle.ColorBlue, Status: sparkle.CustomMomentLive,
		})
	},
	"deleteCustomMoment": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return nil, c.Moments.Delete(ctx, "mdef_1")
	},
	"evaluateCustomMoment": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Moments.Evaluate(ctx, "mdef_1", sparkle.EvaluateCustomMomentParams{
			Turns: turns, ConversationID: "cnv_1", Expected: []string{"t_1"}, Version: 2,
		})
	},
	"evaluateCustomMomentDraft": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Moments.EvaluateDraft(ctx, sparkle.EvaluateCustomMomentDraftParams{
			Definition: definition, Turns: turns, ConversationID: "cnv_1", Expected: []string{"t_1"},
		})
	},
	"listCustomMomentTemplates": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Moments.Templates.List(ctx)
	},
	"enableCustomMomentTemplate": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Moments.Templates.Enable(ctx, "pricing_objection")
	},
	"listMomentPacks": func(ctx context.Context, c *sparkle.Client) (any, error) {
		packs, err := c.Moments.Packs.List(ctx)
		return map[string]any{"packs": packs}, err
	},
	"enableMomentPack": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Moments.Packs.Enable(ctx, "insurance")
	},
	"listCustomMomentVersions": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Moments.Versions.List(ctx, "mdef_1", &sparkle.ListVersionsParams{Since: since})
	},
	"shadowCustomMomentVersion": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Moments.Versions.Shadow(ctx, "mdef_1", 2)
	},
	"stopCustomMomentShadow": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return nil, c.Moments.Versions.StopShadow(ctx, "mdef_1", 2)
	},
	"promoteCustomMomentVersion": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Moments.Versions.Promote(ctx, "mdef_1", 2)
	},
	"listCustomMomentFires": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Moments.Fires.ListPage(ctx, "mdef_1", &sparkle.ListFiresParams{
			ListParams: *page, Since: since, Version: 2, IncludeShadow: true,
		})
	},

	"listWebhookSubscriptions": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Webhooks.ListPage(ctx, page)
	},
	"createWebhookSubscription": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Webhooks.Create(ctx, sparkle.CreateWebhookParams{
			URL: "https://example.com/sparkle", Events: []sparkle.EventType{sparkle.EventAll},
			MomentKinds: []string{sparkle.KindDecision}, Environment: sparkle.EnvironmentTest, Metadata: metadata,
		})
	},
	"getWebhookSubscription": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Webhooks.Get(ctx, "whs_1")
	},
	"updateWebhookSubscription": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Webhooks.Update(ctx, "whs_1", sparkle.UpdateWebhookParams{
			URL: sparkle.Ptr("https://example.com/new"), Events: []sparkle.EventType{sparkle.EventMomentDetected},
			MomentKinds: []string{sparkle.KindDecision}, IsActive: sparkle.Ptr(false), Metadata: metadata,
		})
	},
	"deleteWebhookSubscription": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return nil, c.Webhooks.Delete(ctx, "whs_1")
	},
	"rotateWebhookSecret": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Webhooks.RotateSecret(ctx, "whs_1", &sparkle.RotateWebhookSecretParams{ExpiresIn: sparkle.Ptr(0)})
	},
	"testWebhookSubscription": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Webhooks.Test(ctx, "whs_1")
	},
	"listWebhookDeliveries": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Webhooks.Deliveries.ListPage(ctx, "whs_1", page)
	},
	"replayWebhookDelivery": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Webhooks.Deliveries.Replay(ctx, "whs_1", "whd_1")
	},
	"replaySkippedWebhookDeliveries": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Webhooks.Deliveries.ReplaySkipped(ctx, "whs_1")
	},

	"listDestinations": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Destinations.ListPage(ctx, page)
	},
	"createDestination": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Destinations.Create(ctx, sparkle.CreateDestinationParams{
			URL: "https://example.com/hook", MomentKinds: []string{sparkle.KindDecision}, Kind: sparkle.DestinationHTTP,
			Preset: sparkle.DestinationPresetSlack, Name: "Sales alerts", Environment: sparkle.EnvironmentTest,
			MinConfidence: 0.8, IncludeImports: true, Headers: headers, Body: `{"text":"{{moment.title}}"}`,
			IsActive: sparkle.Ptr(false),
		})
	},
	"getDestination": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Destinations.Get(ctx, "whs_1")
	},
	"updateDestination": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Destinations.Update(ctx, "whs_1", sparkle.UpdateDestinationParams{
			URL: sparkle.Ptr("https://example.com/new"), MomentKinds: []string{sparkle.KindDecision},
			Name: sparkle.Ptr("Sales alerts"), MinConfidence: sparkle.Ptr(0.0), IncludeImports: sparkle.Ptr(false),
			Headers: headers, Body: sparkle.Ptr(""), IsActive: sparkle.Ptr(true),
		})
	},
	"deleteDestination": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return nil, c.Destinations.Delete(ctx, "whs_1")
	},
	"testDestination": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Destinations.Test(ctx, "whs_1")
	},
	"listDestinationDeliveries": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Destinations.Deliveries.ListPage(ctx, "whs_1", page)
	},
	"replayDestinationDelivery": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Destinations.Deliveries.Replay(ctx, "whs_1", "whd_1")
	},
	"replaySkippedDestinationDeliveries": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Destinations.Deliveries.ReplaySkipped(ctx, "whs_1")
	},

	"openEventStream": func(ctx context.Context, c *sparkle.Client) (any, error) {
		var events []any
		for event, err := range c.Events.Stream(ctx, nil) {
			if err != nil {
				return nil, err
			}
			if event.Type == sparkle.EventStreamReset {
				// The one event without the others' envelope.
				events = append(events, event.Raw)
			} else {
				events = append(events, event)
			}
			if len(events) == 5 {
				break
			}
		}
		return events, nil
	},
	"getMe": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Me.Get(ctx)
	},
	"listOrganizations": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Organizations.ListPage(ctx)
	},
	"getPlan": func(ctx context.Context, c *sparkle.Client) (any, error) {
		return c.Plan.Get(ctx)
	},
}

func TestEveryOperationHasAMethod(t *testing.T) {
	ops := loadSpec(t).operations()
	for id, op := range ops {
		if calls[id] == nil {
			t.Errorf("%s (%s %s) has no method", id, op.method, op.path)
		}
	}
	for id := range calls {
		if _, ok := ops[id]; !ok {
			t.Errorf("%s is no longer in the spec", id)
		}
	}
}

// TestCalls makes each call twice, answered with every field and with only the required ones. The
// result must encode back to the response: a field the SDK's struct lacks, or can't hold, is lost.
func TestCalls(t *testing.T) {
	s := loadSpec(t)
	for _, id := range slices.Sorted(maps.Keys(calls)) {
		for name, full := range map[string]bool{"full": true, "required only": false} {
			t.Run(id+"/"+name, func(t *testing.T) {
				mock := &api{spec: s, full: full}
				client, err := sparkle.New(
					sparkle.WithAPIKey("spk_test_key"), sparkle.WithBaseURL(sparkle.DefaultBaseURL),
					sparkle.WithHTTPClient(&http.Client{Transport: mock}), sparkle.WithMaxRetries(0))
				if err != nil {
					t.Fatal(err)
				}

				result, err := calls[id](t.Context(), client)
				if err != nil {
					t.Fatal(err)
				}

				if mock.called.id != id {
					t.Errorf("called %s", mock.called.id)
				}
				requireSameJSON(t, mock.response, result)
				if body, ok := mock.called.object["requestBody"].(object); ok {
					schema := body["content"].(object)["application/json"].(object)["schema"].(object)
					if missing := s.missing("", schema, mock.request); len(missing) > 0 {
						t.Errorf("the call can't send, or doesn't set, %v", missing)
					}
				}
			})
		}
	}
}

func TestErrorsHoldTheProblem(t *testing.T) {
	s := loadSpec(t)
	problem := (&example{spec: s, full: true}).value("", object{"$ref": "#/components/schemas/ErrorResponse"}).(object)
	b, err := json.Marshal(problem)
	if err != nil {
		t.Fatal(err)
	}
	client, err := sparkle.New(sparkle.WithAPIKey("spk_test_key"), sparkle.WithMaxRetries(0),
		sparkle.WithHTTPClient(&http.Client{Transport: roundTripper(func(r *http.Request) (*http.Response, error) {
			return respond(r, http.StatusTooManyRequests, string(b)), nil
		})}))
	if err != nil {
		t.Fatal(err)
	}

	_, err = client.Me.Get(t.Context())

	var apiErr *sparkle.Error
	if !errors.As(err, &apiErr) {
		t.Fatalf("got %v", err)
	}
	requireSameJSON(t, problem["errors"], apiErr.Errors)
	// The strings the mock builds are their fields' names.
	if apiErr.Type != "type" || apiErr.Title != "title" || apiErr.Detail != "detail" || apiErr.Code != "code" ||
		apiErr.RequestID != "request_id" || fmt.Sprint(apiErr.RetryAfter.Seconds()) != fmt.Sprint(problem["retry_after"]) {
		t.Errorf("got %+v from %s", apiErr, b)
	}
}

type roundTripper func(*http.Request) (*http.Response, error)

func (f roundTripper) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestEveryWebhookEventIsTyped(t *testing.T) {
	s := loadSpec(t)
	for name, item := range s.doc["webhooks"].(object) {
		for _, full := range []bool{true, false} {
			media := item.(object)["post"].(object)["requestBody"].(object)["content"].(object)["application/json"]
			sent := (&example{spec: s, full: full}).value("", media.(object)["schema"].(object))
			b, err := json.Marshal(sent)
			if err != nil {
				t.Fatal(err)
			}
			var event sparkle.Event
			if err := json.Unmarshal(b, &event); err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if _, untyped := event.Data.(json.RawMessage); untyped || string(event.Type) != name {
				t.Errorf("%s: got type %s with data %T", name, event.Type, event.Data)
			}
			requireSameJSON(t, sent, event)
		}
	}
}

// Nothing the API takes can be null, so the SDK's parameters have no way to send one.
func TestNoRequestFieldIsNullable(t *testing.T) {
	s := loadSpec(t)
	for id, op := range s.operations() {
		body, ok := op.object["requestBody"].(object)
		if !ok {
			continue
		}
		schema := body["content"].(object)["application/json"].(object)["schema"].(object)
		s.walk(id, schema, map[string]bool{}, func(at string, schema object) {
			if _, nullable := variants(schema); nullable {
				t.Errorf("%s takes null: give its field a type that can send absent, null and a value", at)
			}
		})
	}
}

func TestEveryEnumValueHasAConstant(t *testing.T) {
	s := loadSpec(t)
	constants := enumConstants(t)
	seen := map[string]bool{}
	for name := range s.doc["components"].(object)["schemas"].(object) {
		s.walk(name, object{"$ref": "#/components/schemas/" + name}, seen, func(at string, schema object) {
			values, _ := schema["enum"].([]any)
			// A field with one value is a constant of the API, not a choice.
			if len(values) < 2 || schemaType(schema) != "string" {
				return
			}
			for _, known := range constants {
				if !slices.ContainsFunc(values, func(v any) bool { return v != nil && !slices.Contains(known, v.(string)) }) {
					return
				}
			}
			t.Errorf("%s: no type has constants for all of %v", at, values)
		})
	}
}

// enumConstants reads the string constants of each named type from the SDK's source.
func enumConstants(t *testing.T) map[string][]string {
	t.Helper()
	files, err := filepath.Glob(filepath.Join(sdkRoot, "sparkle", "*.go"))
	if err != nil || len(files) == 0 {
		t.Fatalf("no SDK source: %v", err)
	}
	constants := map[string][]string{}
	for _, file := range files {
		parsed, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(parsed, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok || len(spec.Values) != 1 {
				return true
			}
			typ, isNamed := spec.Type.(*ast.Ident)
			value, isLiteral := spec.Values[0].(*ast.BasicLit)
			if isNamed && isLiteral && value.Kind == token.STRING {
				text, err := strconv.Unquote(value.Value)
				if err != nil {
					t.Fatal(err)
				}
				constants[typ.Name] = append(constants[typ.Name], text)
			}
			return true
		})
	}
	return constants
}

func requireSameJSON(t *testing.T, want, got any) {
	t.Helper()
	normalize := func(v any) (normalized any) {
		b, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.NewDecoder(strings.NewReader(string(b))).Decode(&normalized); err != nil {
			t.Fatal(err)
		}
		return normalized
	}
	if w, g := normalize(want), normalize(got); !reflect.DeepEqual(w, g) {
		wantJSON, _ := json.MarshalIndent(w, "", "  ")
		gotJSON, _ := json.MarshalIndent(g, "", "  ")
		t.Errorf("the response\n%s\ndecodes and encodes back as\n%s", wantJSON, gotJSON)
	}
}
