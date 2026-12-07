package sparkle

import (
	"context"
	"iter"
	"net/http"
	"net/url"
	"strconv"
)

// ListParams pages a listing.
type ListParams struct {
	// Limit is the items per page, up to 100; 10 when 0.
	Limit int
	// Cursor starts the listing after a page: that page's [Page.NextCursor].
	Cursor string
}

func (p *ListParams) query() url.Values {
	query := url.Values{}
	if p == nil {
		return query
	}
	if p.Limit != 0 {
		query.Set("limit", strconv.Itoa(p.Limit))
	}
	if p.Cursor != "" {
		query.Set("cursor", p.Cursor)
	}
	return query
}

// Page is one page of a listing.
type Page[T any] struct {
	Items    []T      `json:"items"`
	PageInfo PageInfo `json:"page_info"`
}

// PageInfo says where a page is in its listing.
type PageInfo struct {
	StartCursor     *string `json:"start_cursor"`
	EndCursor       *string `json:"end_cursor"`
	HasNextPage     bool    `json:"has_next_page"`
	HasPreviousPage bool    `json:"has_previous_page"`
	// Total counts the items matching the filters, on the first page of listings that count them.
	Total *int `json:"total,omitzero"`
}

// NextCursor is the [ListParams] Cursor of the page after this one; empty on the last page.
func (p *Page[T]) NextCursor() string {
	if !p.PageInfo.HasNextPage || p.PageInfo.EndCursor == nil {
		return ""
	}
	return *p.PageInfo.EndCursor
}

func listPage[T any](
	ctx context.Context, c *Client, path string, query url.Values, opts []RequestOption,
) (*Page[T], error) {
	return call[Page[T]](ctx, c, http.MethodGet, path, query, nil, opts)
}

// listAll yields the items of every page, fetching each as the loop reaches it. It yields an error
// once, last.
func listAll[T any](
	ctx context.Context, c *Client, path string, query url.Values, opts []RequestOption,
) iter.Seq2[T, error] {
	return func(yield func(T, error) bool) {
		// A copy, so that ranging again starts over.
		pageQuery := url.Values{}
		for key, values := range query {
			pageQuery[key] = values
		}
		for {
			page, err := listPage[T](ctx, c, path, pageQuery, opts)
			if err != nil {
				var zero T
				yield(zero, err)
				return
			}
			for _, item := range page.Items {
				if !yield(item, nil) {
					return
				}
			}
			cursor := page.NextCursor()
			if cursor == "" {
				return
			}
			pageQuery.Set("cursor", cursor)
		}
	}
}

// call sends a request and returns its decoded response.
func call[T any](
	ctx context.Context, c *Client, method, path string, query url.Values, in any, opts []RequestOption,
) (*T, error) {
	out := new(T)
	if err := c.do(ctx, method, path, query, in, out, opts); err != nil {
		return nil, err
	}
	return out, nil
}
