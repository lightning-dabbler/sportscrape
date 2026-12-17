package nextjs

import (
	"bytes"
	"errors"
	"fmt"
	"golang.org/x/net/html"
	"io"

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

// SelectFeed returns a slice of the original response for typed decoding.
func SelectFeed(body []byte, path string, validate func(gjson.Result) error) ([]byte, error) {
	data := gjson.GetBytes(body, path)
	if !data.IsObject() {
		return nil, fmt.Errorf("missing Next.js %s", path)
	}
	raw := body[data.Index : data.Index+len(data.Raw)]
	if validate != nil {
		if err := validate(data); err != nil {
			return nil, err
		}
	}
	return raw, nil
}
