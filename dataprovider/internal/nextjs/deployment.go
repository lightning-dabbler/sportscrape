package nextjs

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"sync/atomic"

	"github.com/tidwall/gjson"
)

// Site shares a single immutable deployment snapshot among scrapers for one origin.
// Each provider owns its own Site. The zero value discovers metadata on first use.
type Site struct{ current atomic.Pointer[deployment] }

type deployment struct {
	buildID string
	prefix  string
	locale  string
}

func discover(body []byte) *deployment {
	fields := gjson.GetManyBytes(body, "buildId", "assetPrefix", "locale")
	if fields[0].Type != gjson.String || fields[0].Str == "" {
		return nil
	}
	prefix := strings.TrimRight(fields[1].String(), "/")
	// Only use same-origin path prefixes. Never forward provider headers to an asset host.
	if !strings.HasPrefix(prefix, "/") {
		prefix = ""
	}
	locale := fields[2].String()
	if locale == "" {
		locale = "en"
	}
	return &deployment{buildID: fields[0].Str, prefix: prefix, locale: locale}
}

func (s *Client) fetchPageData(ctx context.Context, page, key string, validate func(gjson.Result) error) ([]byte, error) {
	id := s.Site.current.Load()
	if id != nil {
		endpoint, err := url.Parse(page)
		if err != nil {
			return nil, err
		}
		endpoint.Path = id.prefix + "/_next/data/" + id.buildID + "/" + id.locale + endpoint.Path + ".json"
		endpoint.RawPath = ""
		body, err := s.getPage(ctx, endpoint.String(), true)
		if err == nil {
			return s.selectFeed(body, "pageProps", key, validate)
		}
		var response *pageError
		if !errors.As(err, &response) || response.status != http.StatusNotFound {
			return nil, err
		}
	}
	return s.fetchHTML(ctx, page, key, validate, id)
}

// fetchHTML reads embedded page data and refreshes the cached deployment.
func (s *Client) fetchHTML(ctx context.Context, page, key string, validate func(gjson.Result) error, id *deployment) ([]byte, error) {
	// Discovery and the JSON request share the same deadline.
	body, err := s.getPage(ctx, page, false)
	if err != nil {
		return nil, err
	}
	data, err := s.selectFeed(body, "props.pageProps", key, validate)
	if err != nil && !errors.Is(err, s.Retryable) {
		return nil, err
	}
	// A slow request must not overwrite a newer deployment discovered by another worker.
	s.Site.current.CompareAndSwap(id, discover(body))
	return data, err
}

func (s *Client) selectFeed(body []byte, path, key string, validate func(gjson.Result) error) ([]byte, error) {
	if s.ValidatePageProps != nil {
		if err := s.ValidatePageProps(gjson.GetBytes(body, path), body); err != nil {
			return nil, err
		}
	}
	return SelectFeed(body, path+"."+key, validate)
}
