package nextjs

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"strings"

	"golang.org/x/net/html"

	"github.com/tidwall/gjson"
)

func nextScript(r io.Reader) ([]byte, error) {
	z := html.NewTokenizer(r)
	for {
		switch z.Next() {
		case html.ErrorToken:
			if err := z.Err(); err != io.EOF {
				return nil, err
			}
			return nil, errors.New("Next.js page missing __NEXT_DATA__")
		case html.StartTagToken:
			name, more := z.TagName()
			if !bytes.Equal(name, []byte("script")) {
				continue
			}
			for more {
				var k, v []byte
				k, v, more = z.TagAttr()
				if bytes.Equal(k, []byte("id")) && bytes.Equal(v, []byte("__NEXT_DATA__")) {
					if z.Next() != html.TextToken {
						return nil, errors.New("empty __NEXT_DATA__")
					}
					return z.Text(), nil
				}
			}
		}
	}
}

// ErrFeedMissing indicates an absent or null feed in a valid pageProps object.
var ErrFeedMissing = errors.New("missing Next.js")

// SelectFeed returns a slice of the original response for typed decoding.
func SelectFeed(body []byte, path string, validate func(gjson.Result) error) ([]byte, error) {
	data := gjson.GetBytes(body, path)
	if !data.IsObject() {
		i := strings.LastIndexByte(path, '.')
		if data.Type != gjson.Null || i < 1 || !gjson.ValidBytes(body) {
			return nil, fmt.Errorf("missing or invalid Next.js %s", path)
		}
		props := gjson.GetBytes(body, path[:i])
		if !props.IsObject() {
			return nil, fmt.Errorf("missing or invalid Next.js %s", path[:i])
		}
		var keys []string
		props.ForEach(func(k, _ gjson.Result) bool {
			keys = append(keys, k.String())
			return true
		})
		return nil, fmt.Errorf("%w %s pageProps_keys=%q", ErrFeedMissing, path, keys)
	}
	raw := body[data.Index : data.Index+len(data.Raw)]
	if validate != nil {
		if err := validate(data); err != nil {
			return nil, err
		}
	}
	return raw, nil
}
