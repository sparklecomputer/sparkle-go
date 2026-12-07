package sparkle

import (
	"net/http"
	"slices"
	"testing"
	"time"
)

func TestListWalksEveryPageKeepingItsFilters(t *testing.T) {
	first := reply(200, `{"items":[{"moment_id":"mom_1"},{"moment_id":"mom_2"}],"page_info":{"end_cursor":"c2","has_next_page":true}}`)
	last := reply(200, `{"items":[{"moment_id":"mom_3"}],"page_info":{"end_cursor":"c3","has_next_page":false}}`)
	c, tr := newTestClient(t, []http.RoundTripper{first, last, first})
	fires := c.Moments.Fires.List(t.Context(), "mdef_1", &ListFiresParams{
		ListParams:    ListParams{Limit: 2},
		Since:         time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		IncludeShadow: true,
	})

	var ids []string
	for fire, err := range fires {
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, fire.MomentID)
	}
	// Ranging again starts over, and leaving the loop fetches no further page.
	for _, err := range fires {
		if err == nil {
			break
		}
	}

	if want := []string{"mom_1", "mom_2", "mom_3"}; !slices.Equal(ids, want) {
		t.Errorf("got %v, want %v", ids, want)
	}
	const filters = "&limit=2&since=2026-12-01T00%3A00%3A00Z"
	want := []string{
		"GET /moments/mdef_1/fires?include_shadow=true" + filters,
		"GET /moments/mdef_1/fires?cursor=c2&include_shadow=true" + filters,
		"GET /moments/mdef_1/fires?include_shadow=true" + filters,
	}
	if got := tr.requests(); !slices.Equal(got, want) {
		t.Errorf("sent %q, want %q", got, want)
	}
}

func TestListYieldsAFailedPageLast(t *testing.T) {
	c, _ := newTestClient(t, []http.RoundTripper{
		reply(200, `{"items":[{"id":"cnv_1"}],"page_info":{"end_cursor":"c2","has_next_page":true}}`),
		reply(401, `{"code":"auth.invalid_api_key"}`),
	})

	var ids []string
	var failure error
	for conversation, err := range c.Conversations.List(t.Context(), nil) {
		if err != nil {
			failure = err
			continue
		}
		ids = append(ids, conversation.ID)
	}

	if !slices.Equal(ids, []string{"cnv_1"}) || asError(t, failure).Status != 401 {
		t.Errorf("got %v, then %v", ids, failure)
	}
}

func TestListPage(t *testing.T) {
	c, tr := newTestClient(t, []http.RoundTripper{
		reply(200, `{"items":[{"id":"whs_1"}],"page_info":{"end_cursor":"c1","has_next_page":true}}`),
		reply(200, `{"items":[{"id":"whs_2"}],"page_info":{"end_cursor":"c2","has_next_page":false}}`),
	})

	first, err := c.Webhooks.ListPage(t.Context(), nil)
	if err != nil {
		t.Fatal(err)
	}
	second, err := c.Webhooks.ListPage(t.Context(), &ListParams{Cursor: first.NextCursor()})
	if err != nil {
		t.Fatal(err)
	}

	if second.Items[0].ID != "whs_2" || second.NextCursor() != "" {
		t.Errorf("got %+v", second)
	}
	if want := []string{"GET /webhooks", "GET /webhooks?cursor=c1"}; !slices.Equal(tr.requests(), want) {
		t.Errorf("sent %q, want %q", tr.requests(), want)
	}
}
