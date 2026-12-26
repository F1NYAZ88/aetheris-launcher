package skins

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"strings"
	"testing"
)

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestHeadAndCache(t *testing.T) {
	c := New()
	skin := image.NewRGBA(image.Rect(0, 0, 64, 64))
	red := color.RGBA{R: 255, A: 255}
	blue := color.RGBA{B: 255, A: 255}
	skin.SetRGBA(8, 8, red)
	skin.SetRGBA(9, 8, red)
	skin.SetRGBA(41, 8, blue)
	var b bytes.Buffer
	png.Encode(&b, skin)
	const id = "00000000000000000000000000000001"
	calls := 0
	texture := "https://wergb.ru/skin/test.png"
	c.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		calls++
		var body io.Reader
		switch r.URL.String() {
		case "https://wergb.ru/authlib-injector/sessionserver/session/minecraft/profile/" + id:
			v := base64.StdEncoding.EncodeToString([]byte(`{"textures":{"SKIN":{"url":"` + texture + `"}}}`))
			body = strings.NewReader(`{"properties":[{"name":"textures","value":"` + v + `"}]}`)
		case "https://wergb.ru/skin/test.png":
			body = bytes.NewReader(b.Bytes())
		default:
			t.Fatal("unexpected request", r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(body)}, nil
	})
	src := c.Get(t.Context(), id, false)
	if src == "" || c.Get(t.Context(), id, false) != src || calls != 2 {
		t.Fatal("cache", calls)
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(src, "data:image/png;base64,"))
	if err != nil {
		t.Fatal(err)
	}
	head, err := png.Decode(bytes.NewReader(raw))
	if err != nil || head.Bounds() != skin.Bounds() {
		t.Fatal("bad head", err)
	}
	for _, x := range []int{0, 7, 8, 15} {
		expected := red
		if x >= 8 {
			expected = blue
		}
		if color.RGBAModel.Convert(head.At(x, 7)) != expected {
			t.Fatal(x)
		}
	}
	for _, texture = range []string{"https://wergb.ru.example.org/skin", "https://other@wergb.ru/", "http://wergb.ru/", "https://wergb.ru:444/"} {
		if c.Get(t.Context(), id, true) != "" {
			t.Fatal("unsafe origin", texture)
		}
	}
	if calls != 6 {
		t.Fatal(calls)
	}
	b.Reset()
	png.Encode(&b, image.NewRGBA(image.Rect(0, 0, 128, 128)))
	if renderHead(b.Bytes()) != "" || renderHead([]byte("bad")) != "" {
		t.Fatal("invalid image accepted")
	}
}

func TestCancelledContextNotCached(t *testing.T) {
	c := New()
	const id = "00000000000000000000000000000002"
	c.client.Transport = roundTrip(func(r *http.Request) (*http.Response, error) {
		return nil, r.Context().Err()
	})
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if got := c.Get(ctx, id, false); got != "" {
		t.Fatalf("expected empty head on cancelled ctx, got %q", got)
	}
	c.mu.Lock()
	_, exists := c.entries[id]
	c.mu.Unlock()
	if exists {
		t.Fatal("cancelled lookup must not poison cache")
	}
}
