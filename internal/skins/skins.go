// Package skins renders public Drasl textures locally. Neither credentials nor
// texture URLs cross the webview bridge.
package skins

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/draw"
	"image/png"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"aetheris-launcher/internal/auth"
)

type result struct {
	head    string
	expires time.Time
	ready   chan struct{}
}
type Cache struct {
	mu      sync.Mutex
	entries map[string]*result
	client  *http.Client
}

func New() *Cache {
	return &Cache{entries: make(map[string]*result), client: &http.Client{
		Timeout: 6 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
}

// Get coalesces sidebar and account requests, caching misses briefly.
func (c *Cache) Get(ctx context.Context, uuid string, force bool) string {
	id := strings.ToLower(strings.ReplaceAll(uuid, "-", ""))
	if _, err := hex.DecodeString(id); len(id) != 32 || err != nil {
		return ""
	}
	c.mu.Lock()
	if old := c.entries[id]; old != nil && (old.expires.IsZero() || (!force && time.Now().Before(old.expires))) {
		c.mu.Unlock()
		select {
		case <-old.ready:
			return old.head
		case <-ctx.Done():
			return ""
		}
	}
	if len(c.entries) >= 64 {
		var victim string
		for k, v := range c.entries {
			if !v.expires.IsZero() && (victim == "" || v.expires.Before(c.entries[victim].expires)) {
				victim = k
			}
		}
		if victim == "" {
			c.mu.Unlock()
			return ""
		}
		delete(c.entries, victim)
	}
	item := &result{ready: make(chan struct{})}
	c.entries[id] = item
	c.mu.Unlock()
	head := c.load(ctx, id)
	if head == "" && ctx.Err() != nil {
		c.mu.Lock()
		if c.entries[id] == item {
			delete(c.entries, id)
		}
		close(item.ready)
		c.mu.Unlock()
		return ""
	}
	ttl := 10 * time.Minute
	if head == "" {
		ttl = 30 * time.Second
	}
	c.mu.Lock()
	item.head = head
	item.expires = time.Now().Add(ttl)
	close(item.ready)
	c.mu.Unlock()
	return head
}
func (c *Cache) fetch(ctx context.Context, raw string, limit int64) ([]byte, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host != "wergb.ru" || u.User != nil {
		return nil, errors.New("invalid skin origin")
	}
	req, err := http.NewRequestWithContext(ctx, "GET", u.String(), nil)
	if err != nil {
		return nil, err
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK || resp.ContentLength > limit {
		return nil, errors.New("invalid skin response")
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if int64(len(data)) > limit {
		return nil, errors.New("skin too large")
	}
	return data, err
}

func (c *Cache) load(ctx context.Context, id string) string {
	data, err := c.fetch(ctx, auth.DraslURL+"/authlib-injector/sessionserver/session/minecraft/profile/"+id, 128<<10)
	var profile struct {
		Properties []struct{ Name, Value string }
	}
	if err != nil || json.Unmarshal(data, &profile) != nil {
		return ""
	}
	for _, p := range profile.Properties {
		if p.Name != "textures" {
			continue
		}
		payload, err := base64.StdEncoding.DecodeString(p.Value)
		var texture struct {
			Textures struct{ Skin struct{ URL string } }
		}
		if err != nil || json.Unmarshal(payload, &texture) != nil {
			return ""
		}
		skin, err := c.fetch(ctx, texture.Textures.Skin.URL, 1<<20)
		if err != nil {
			return ""
		}
		return renderHead(skin)
	}
	return ""
}

func renderHead(data []byte) string {
	cfg, err := png.DecodeConfig(bytes.NewReader(data))
	if err != nil || cfg.Width != 64 || (cfg.Height != 64 && cfg.Height != 32) {
		return ""
	}
	skin, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		return ""
	}
	face := image.NewRGBA(image.Rect(0, 0, 8, 8))
	draw.Draw(face, face.Bounds(), skin, image.Pt(8, 8), draw.Src)
	draw.Draw(face, face.Bounds(), skin, image.Pt(40, 8), draw.Over)
	out := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := range 64 {
		for x := range 64 {
			out.SetRGBA(x, y, face.RGBAAt(x/8, y/8))
		}
	}
	var buf bytes.Buffer
	if png.Encode(&buf, out) != nil {
		return ""
	}
	return "data:image/png;base64," + base64.StdEncoding.EncodeToString(buf.Bytes())
}
