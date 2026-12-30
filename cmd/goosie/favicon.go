package main

import (
	"context"
	"errors"
	"fmt"
	"image"
	"time"

	"github.com/vyquocvu/goosie/internal/browser"
	"github.com/vyquocvu/goosie/internal/dom"
	imgdecode "github.com/vyquocvu/goosie/internal/image"
	"github.com/vyquocvu/goosie/internal/net"
	"github.com/vyquocvu/goosie/internal/tabs"
)

const faviconTimeout = 5 * time.Second

func faviconURLFor(doc *dom.Node, pageURL string) string {
	return browser.FaviconURLFor(doc, pageURL)
}

func findFaviconLink(root *dom.Node, baseURL string) string {
	return browser.FindFaviconLink(root, baseURL)
}

func fetchFavicon(ctx context.Context, client net.HTTP, rawURL string) (image.Image, error) {
	if client == nil {
		return nil, errors.New("favicon: no HTTP client")
	}
	if rawURL == "" {
		return nil, errors.New("favicon: empty URL")
	}
	resp, err := client.Get(ctx, rawURL)
	if err != nil {
		return nil, err
	}
	if resp == nil {
		return nil, errors.New("favicon: empty response")
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return nil, fmt.Errorf("favicon: status %d", resp.StatusCode)
	}
	return imgdecode.Decode(resp.Body)
}

func (f *framePath) loadFavicon(tab *tabs.Tab, serial uint64, rawURL string) {
	if tab == nil || rawURL == "" {
		return
	}
	client := f.clientForTab(tab)
	ctx, cancel := context.WithTimeout(context.Background(), faviconTimeout)
	defer cancel()
	icon, err := fetchFavicon(ctx, client, rawURL)
	if err != nil || icon == nil {
		return
	}
	tab.Nav.Mu.Lock()
	current := tab.Nav.Serial
	tab.Nav.Mu.Unlock()
	if current != serial {
		return
	}
	tab.SetFavicon(icon)
}
