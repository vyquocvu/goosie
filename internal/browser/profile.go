package browser

import (
	"fmt"
	"net/url"
	"path/filepath"
	"strings"

	"github.com/vyquocvu/goosie/internal/bookmarks"
	"github.com/vyquocvu/goosie/internal/download"
	"github.com/vyquocvu/goosie/internal/flags"
	"github.com/vyquocvu/goosie/internal/history"
	"github.com/vyquocvu/goosie/internal/js"
	"github.com/vyquocvu/goosie/internal/net"
	"github.com/vyquocvu/goosie/internal/perms"
	"github.com/vyquocvu/goosie/internal/preferences"
	"github.com/vyquocvu/goosie/internal/userscript"
)

func StateDir(homeDir, profile string) string {
	if homeDir == "" {
		return ".goosie"
	}
	base := filepath.Join(homeDir, ".goosie")
	if profile == "" {
		return base
	}
	return filepath.Join(base, "profiles", profile)
}

func EffectiveDownloadDir(cliDir string, explicit bool, profileDir string) (string, error) {
	dir := cliDir
	if !explicit && profileDir != "" {
		dir = profileDir
	}
	if dir != "" && !filepath.IsAbs(dir) {
		absolute, err := filepath.Abs(dir)
		if err != nil {
			return "", err
		}
		dir = absolute
	}
	return dir, nil
}

func DefaultTheme(theme string) string {
	if theme == "" {
		return "system"
	}
	return theme
}

func LoadProfilePreferences(file, cliDownloadDir string, explicit bool) (preferences.Settings, string, string, error) {
	settings, prefErr := preferences.Load(file)
	warning := ""
	if prefErr != nil {
		warning = fmt.Sprintf("preferences: %v", prefErr)
	}
	effectiveDir, err := EffectiveDownloadDir(cliDownloadDir, explicit, settings.DownloadDir)
	if err != nil {
		return settings, "", warning, err
	}
	settings.DownloadDir = effectiveDir
	return settings, effectiveDir, warning, nil
}

type ProfileConfig struct {
	Private       bool
	CookieFile    string
	BookmarkFile  string
	HistoryFile   string
	StateDir      string
	UserscriptDir string
	FlagsFile     string
	PermsFile     string
}

type ProfileStores struct {
	Client                net.HTTP
	PrivateClient         net.HTTP
	Bookmarks             *bookmarks.Store
	History               *history.Store
	Downloads             *download.Manager
	Storage               *js.OriginStorageRegistry
	IncognitoStorage      *js.OriginStorageRegistry
	BroadcastHub          *js.BroadcastHub
	IncognitoBroadcastHub *js.BroadcastHub
	Perms                 *perms.Manager
	Flags                 *flags.Manager
	Userscripts           *userscript.Manager
	Warnings              []string
}

func NewProfileStores(cfg ProfileConfig, effectiveDownloadDir string) ProfileStores {
	var warnings []string

	var client net.HTTP
	if cfg.Private {
		client = net.DefaultPrivateClient()
	} else {
		persistent, cerr := net.DefaultClientWithCookies(cfg.CookieFile)
		if cerr != nil {
			warnings = append(warnings, fmt.Sprintf("cookies: %v", cerr))
			client = net.DefaultClient()
		} else {
			client = persistent
		}
	}

	var bookmarkStore *bookmarks.Store
	var historyStore *history.Store
	if !cfg.Private {
		var err error
		bookmarkStore, err = bookmarks.Load(cfg.BookmarkFile)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("bookmarks: %v", err))
			bookmarkStore = nil
		}
		historyStore, err = history.Load(cfg.HistoryFile)
		if err != nil {
			warnings = append(warnings, fmt.Sprintf("history: %v", err))
			historyStore = nil
		}
	}

	return ProfileStores{
		Client:                client,
		PrivateClient:         net.DefaultPrivateClient(),
		Bookmarks:             bookmarkStore,
		History:               historyStore,
		Downloads:             download.NewManager(effectiveDownloadDir),
		Storage:               js.NewOriginStorageRegistry(filepath.Join(cfg.StateDir, "storage"), false),
		IncognitoStorage:      js.NewOriginStorageRegistry("", true),
		BroadcastHub:          js.NewBroadcastHub(),
		IncognitoBroadcastHub: js.NewBroadcastHub(),
		Perms:                 perms.NewManager(cfg.PermsFile),
		Flags:                 flags.NewManager(cfg.FlagsFile),
		Userscripts:           userscript.NewManager(cfg.UserscriptDir),
		Warnings:              warnings,
	}
}

func SettingsWithDefaults(s preferences.Settings, downloadDir string) preferences.Settings {
	if s.SearchURLTemplate == "" {
		s = preferences.Defaults()
	}
	if s.DownloadDir == "" {
		s.DownloadDir = downloadDir
	}
	return s
}

func SettingsFromValues(values url.Values, current preferences.Settings) preferences.Settings {
	candidate := preferences.Settings{
		SearchURLTemplate:   values.Get("searchURLTemplate"),
		DownloadDir:         strings.TrimSpace(values.Get("downloadDir")),
		StartupMode:         values.Get("startupMode"),
		AskDownloadLocation: values.Get("askDownloadLocation") == "1",
	}
	if candidate.DownloadDir == "" {
		candidate.DownloadDir = current.DownloadDir
	}
	if candidate.StartupMode == "" {
		candidate.StartupMode = current.StartupMode
	}
	return candidate
}
