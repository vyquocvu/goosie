package main

import (
	"fmt"
	"os"

	"github.com/vyquocvu/goosie/internal/bookmarks"
	"github.com/vyquocvu/goosie/internal/browser"
	"github.com/vyquocvu/goosie/internal/download"
	"github.com/vyquocvu/goosie/internal/flags"
	"github.com/vyquocvu/goosie/internal/history"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/net"
	"github.com/vyquocvu/goosie/internal/perms"
	"github.com/vyquocvu/goosie/internal/preferences"
	"github.com/vyquocvu/goosie/internal/raster"
	"github.com/vyquocvu/goosie/internal/userscript"
)

type profile struct {
	client                net.HTTP
	privateClient         net.HTTP
	fonts                 *raster.Fonts
	bookmarks             *bookmarks.Store
	history               *history.Store
	downloads             *download.Manager
	storage               *js.OriginStorageRegistry
	incognitoStorage      *js.OriginStorageRegistry
	broadcastHub          *js.BroadcastHub
	incognitoBroadcastHub *js.BroadcastHub
	perms                 *perms.Manager
	preferences           preferences.Settings
	flags                 *flags.Manager
	userscripts           *userscript.Manager
	theme                 string
}

func buildProfile(c config) (*profile, error) {
	profilePreferences, effectiveDir, warning, err := browser.LoadProfilePreferences(c.preferencesFile, c.downloadDir, c.downloadDirExplicit)
	if warning != "" {
		fmt.Fprintf(os.Stderr, "goosie: %s\n", warning)
	}
	if err != nil {
		return nil, fmt.Errorf("goosie: download directory: %w", err)
	}

	fonts, err := raster.NewFonts()
	if err != nil {
		return nil, fmt.Errorf("goosie: %w", err)
	}

	stores := browser.NewProfileStores(browser.ProfileConfig{
		Private:       c.private,
		CookieFile:    c.cookieFile,
		BookmarkFile:  c.bookmarkFile,
		HistoryFile:   c.historyFile,
		StateDir:      c.stateDir(),
		UserscriptDir: c.userscriptDir,
		FlagsFile:     c.flagsFile,
		PermsFile:     c.permsFile,
	}, effectiveDir)
	for _, w := range stores.Warnings {
		fmt.Fprintf(os.Stderr, "goosie: %s\n", w)
	}

	p := &profile{
		client:                stores.Client,
		privateClient:         stores.PrivateClient,
		fonts:                 fonts,
		bookmarks:             stores.Bookmarks,
		history:               stores.History,
		downloads:             stores.Downloads,
		storage:               stores.Storage,
		incognitoStorage:      stores.IncognitoStorage,
		broadcastHub:          stores.BroadcastHub,
		incognitoBroadcastHub: stores.IncognitoBroadcastHub,
		perms:                 stores.Perms,
		preferences:           profilePreferences,
		flags:                 stores.Flags,
		userscripts:           stores.Userscripts,
		theme:                 browser.DefaultTheme(c.theme),
	}
	if !c.paced() && p.userscripts != nil {
		_ = p.userscripts.Load()
	}
	if !c.paced() && p.flags != nil {
		_ = p.flags.Load()
	}
	if !c.paced() && p.perms != nil {
		_ = p.perms.Load()
	}
	return p, nil
}

func (p *profile) close() {
	if p.client != nil {
		if err := p.client.Close(); err != nil {
			fmt.Fprintln(os.Stderr, programErrorLine(err))
		}
	}
	if p.privateClient != nil {
		_ = p.privateClient.Close()
	}
}
