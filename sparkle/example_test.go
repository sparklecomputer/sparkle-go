package sparkle_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"

	"github.com/sparklecomputer/sparkle-go/sparkle"
)

// The examples run against a stand-in for the API, found through the environment as a real one is.
func TestMain(m *testing.M) {
	responses := map[string]string{
		"POST /conversations":            `{"conversation":{"id":"cnv_1","status":"live"},"receivers":[]}`,
		"POST /conversations/{id}/turns": `null`,
		"GET /conversations/{id}/stream": `id: 1-0
data: {"id":"evt_1","type":"moment.detected","data":{"kind":"request.do","text":"I'll get the SSO fix out by Friday.","speaker":{"key":"spk_2","name":"Dana"}}}

id: 2-0
data: {"id":"evt_2","type":"conversation.ended","data":{"summary":{"moments_count":1}}}

`,
		"PUT /webhooks/{id}":     `{"id":"whs_1","is_active":false}`,
		"POST /moments/evaluate": `{"hits":1,"expected":2,"false_fires":0,"misses":[{"turn":"t_40","text":"Could you do nine a seat?"}]}`,
	}
	mux := http.NewServeMux()
	for pattern, body := range responses {
		mux.HandleFunc(pattern, func(w http.ResponseWriter, _ *http.Request) { _, _ = fmt.Fprint(w, body) })
	}
	mux.HandleFunc("GET /conversations", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("cursor") == "" {
			_, _ = fmt.Fprint(w, `{"items":[{"id":"cnv_2","status":"live"}],"page_info":{"end_cursor":"c1","has_next_page":true}}`)
			return
		}
		_, _ = fmt.Fprint(w, `{"items":[{"id":"cnv_1","status":"ended"}],"page_info":{"has_next_page":false}}`)
	})
	mux.HandleFunc("GET /conversations/{id}", func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = fmt.Fprint(w, `{"code":"not_found.conversation","detail":"Conversation not found"}`)
	})

	server := httptest.NewServer(mux)
	for name, value := range map[string]string{"SPARKLE_API_KEY": "spk_test_key", "SPARKLE_BASE_URL": server.URL} {
		if err := os.Setenv(name, value); err != nil {
			log.Fatal(err)
		}
	}
	code := m.Run()
	server.Close()
	os.Exit(code)
}

func Example() {
	ctx := context.Background()
	client, err := sparkle.New() // reads SPARKLE_API_KEY
	if err != nil {
		log.Fatal(err)
	}

	created, err := client.Conversations.Create(ctx, sparkle.CreateConversationParams{Title: "Acme renewal"})
	if err != nil {
		log.Fatal(err)
	}
	err = client.Conversations.Turns.Send(ctx, created.Conversation.ID, []sparkle.TurnInput{{
		ID:      "t_812",
		Final:   true,
		Speaker: "spk_2",
		Name:    "Dana",
		Channel: sparkle.ChannelRemote,
		Start:   778.2,
		End:     781.0,
		Text:    "I'll get the SSO fix out by Friday.",
	}})
	if err != nil {
		log.Fatal(err)
	}

	for event, err := range client.Conversations.Stream(ctx, created.Conversation.ID, nil) {
		if err != nil {
			log.Fatal(err)
		}
		switch data := event.Data.(type) {
		case *sparkle.Moment:
			fmt.Printf("%s %s: %s\n", data.Kind, data.Speaker, data.Text)
		case *sparkle.ConversationEnded:
			fmt.Println("ended, moments:", data.Summary.MomentsCount)
		}
	}
	// Output:
	// request.do Dana: I'll get the SSO fix out by Friday.
	// ended, moments: 1
}

func ExampleVerifyWebhook() {
	http.HandleFunc("POST /hooks/sparkle", func(w http.ResponseWriter, r *http.Request) {
		event, err := sparkle.VerifyWebhook(r, os.Getenv("SPARKLE_WEBHOOK_SECRET"))
		if err != nil {
			http.Error(w, "invalid webhook", http.StatusBadRequest)
			return
		}
		if moment, ok := event.Data.(*sparkle.Moment); ok && moment.Kind == sparkle.KindRequestDo {
			log.Println("follow up on", moment.Text)
		}
		w.WriteHeader(http.StatusNoContent)
	})
}

func ExampleEvent_unknownType() {
	var event sparkle.Event
	body := `{"id":"evt_1","type":"conversation.paused","data":{"id":"cnv_1"}}`
	if err := json.Unmarshal([]byte(body), &event); err != nil {
		log.Fatal(err)
	}
	if data, ok := event.Data.(json.RawMessage); ok {
		fmt.Printf("%s %s\n", event.Type, data)
	}
	// Output: conversation.paused {"id":"cnv_1"}
}

func ExampleConversationService_List() {
	client, err := sparkle.New()
	if err != nil {
		log.Fatal(err)
	}
	for conversation, err := range client.Conversations.List(context.Background(), &sparkle.ListParams{Limit: 100}) {
		if err != nil {
			log.Fatal(err)
		}
		fmt.Println(conversation.ID, conversation.Status)
	}
	// Output:
	// cnv_2 live
	// cnv_1 ended
}

func ExampleError() {
	client, err := sparkle.New()
	if err != nil {
		log.Fatal(err)
	}
	_, err = client.Conversations.Get(context.Background(), "cnv_missing")
	var apiErr *sparkle.Error
	if errors.As(err, &apiErr) {
		fmt.Println(apiErr.Status, apiErr.Code, apiErr.Retryable())
	}
	// Output: 404 not_found.conversation false
}

func ExampleWebhookService_Update() {
	client, err := sparkle.New()
	if err != nil {
		log.Fatal(err)
	}
	// Only the fields that are set change.
	webhook, err := client.Webhooks.Update(context.Background(), "whs_1", sparkle.UpdateWebhookParams{
		IsActive: sparkle.Ptr(false),
	})
	if err != nil {
		log.Fatal(err)
	}
	fmt.Println(webhook.IsActive)
	// Output: false
}

func ExampleMomentService_EvaluateDraft() {
	client, err := sparkle.New()
	if err != nil {
		log.Fatal(err)
	}
	result, err := client.Moments.EvaluateDraft(context.Background(), sparkle.EvaluateCustomMomentDraftParams{
		Definition: sparkle.CreateCustomMomentParams{
			Name:    "pricing_objection",
			When:    "The customer pushes back on price, asks for a discount, or compares us to a cheaper option.",
			NotWhen: "Price is only mentioned, or asked about without resistance.",
		},
		ConversationID: "cnv_1",
		Expected:       []string{"t_12", "t_40"},
	})
	if err != nil {
		log.Fatal(err)
	}
	// Hits and the other scores are set because the evaluation had Expected turns.
	fmt.Printf("%d of %d caught\n", *result.Hits, *result.Expected)
	for _, miss := range result.Misses {
		fmt.Println("missed:", miss.Text)
	}
	// Output:
	// 1 of 2 caught
	// missed: Could you do nine a seat?
}
