package browser

import (
	"context"
	"time"

	"github.com/vyquocvu/goosie/internal/net"
)

type DeferredAssetSession interface {
	DeferredFontsPending() int
	DeferredImagesPending() int
	LoadDeferredFonts(onReady func(loaded int))
	LoadDeferredImages(onReady func(loaded int))
	RefreshAfterFonts()
}

type DeferredAssetDeps struct {
	Track           func() func()
	SendImageResult func()
}

func LaunchDeferredAssets(sess DeferredAssetSession, deps DeferredAssetDeps) {
	if sess.DeferredFontsPending() > 0 {
		done := deps.Track()
		go func() {
			defer done()
			sess.LoadDeferredFonts(func(loaded int) {
				if loaded == 0 {
					return
				}
				sess.RefreshAfterFonts()
				deps.SendImageResult()
			})
		}()
	}
	if sess.DeferredImagesPending() > 0 {
		done := deps.Track()
		go func() {
			defer done()
			sess.LoadDeferredImages(func(loaded int) {
				if loaded == 0 {
					return
				}
				deps.SendImageResult()
			})
		}()
	}
}

func FetchManifestBody(client net.HTTP, url string) ([]byte, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	resp, err := client.Get(ctx, url)
	if err != nil || resp.StatusCode < 200 || resp.StatusCode >= 400 {
		return nil, false
	}
	return resp.Body, true
}
