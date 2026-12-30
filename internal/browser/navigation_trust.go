package browser

import (
	"context"
	"errors"
	"net/url"
	"strings"
)

type NavigationTrust uint8

const (
	TrustedNavigation NavigationTrust = iota
	UntrustedNavigation
)

type navigationTrustContextKey struct{}

type navigationSourceContextKey struct{}

type navigationTargetContextKey struct{}

type scriptNavigationContextKey struct{}

var ErrInternalNavigationFromContent = errors.New("goosie: web content cannot open internal browser pages")

var ErrNavigationSchemeFromContent = errors.New("goosie: web content cannot navigate to this URL scheme")

func WithNavigationTrust(ctx context.Context, trust NavigationTrust) context.Context {
	return context.WithValue(ctx, navigationTrustContextKey{}, trust)
}

func NavigationTrustFromContext(ctx context.Context) NavigationTrust {
	if ctx == nil {
		return TrustedNavigation
	}
	if trust, ok := ctx.Value(navigationTrustContextKey{}).(NavigationTrust); ok {
		return trust
	}
	return TrustedNavigation
}

func WithNavigationSource(ctx context.Context, source string) context.Context {
	return context.WithValue(ctx, navigationSourceContextKey{}, source)
}

func NavigationSourceFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	source, _ := ctx.Value(navigationSourceContextKey{}).(string)
	return source
}

func WithNavigationTarget(ctx context.Context, target string) context.Context {
	return context.WithValue(ctx, navigationTargetContextKey{}, target)
}

func NavigationTargetFromContext(ctx context.Context) string {
	if ctx == nil {
		return ""
	}
	target, _ := ctx.Value(navigationTargetContextKey{}).(string)
	return target
}

func WithScriptNavigation(ctx context.Context) context.Context {
	return context.WithValue(ctx, scriptNavigationContextKey{}, true)
}

func ScriptNavigationFromContext(ctx context.Context) bool {
	if ctx == nil {
		return false
	}
	scriptNavigation, _ := ctx.Value(scriptNavigationContextKey{}).(bool)
	return scriptNavigation
}

const trustedNavigationPromptFlag uint64 = 1 << 63

func TrustedNavigationPromptKey(tabID uint64) uint64 {
	return tabID | trustedNavigationPromptFlag
}

func TrustForTabURL(tabURL string, hasPendingResubmit, hasTrustedPrompt bool) NavigationTrust {
	u, err := url.Parse(strings.TrimSpace(tabURL))
	if err != nil || !strings.EqualFold(u.Scheme, "goosie") {
		if hasPendingResubmit || hasTrustedPrompt {
			return TrustedNavigation
		}
		return UntrustedNavigation
	}
	if strings.EqualFold(u.Host, "reader") {
		return UntrustedNavigation
	}
	return TrustedNavigation
}

func TrustForTargetURL(tabTrust NavigationTrust, tabURL, targetURL string) NavigationTrust {
	if tabTrust == TrustedNavigation {
		return TrustedNavigation
	}
	source, sourceErr := url.Parse(strings.TrimSpace(tabURL))
	target, targetErr := url.Parse(strings.TrimSpace(targetURL))
	if sourceErr != nil || targetErr != nil || !strings.EqualFold(source.Scheme, "goosie") || !strings.EqualFold(source.Host, "reader") {
		return UntrustedNavigation
	}
	if strings.EqualFold(target.Scheme, "goosie") && strings.EqualFold(target.Host, "reader") {
		return TrustedNavigation
	}
	return UntrustedNavigation
}

func GateContentNavigation(ctx context.Context, u string, seedBlank bool) error {
	if NavigationTrustFromContext(ctx) != UntrustedNavigation {
		return nil
	}
	if IsInternalNavigationURL(u) {
		return ErrInternalNavigationFromContent
	}
	target := u
	if ScriptNavigationFromContext(ctx) {
		target = NavigationTargetFromContext(ctx)
	}
	blankPopup := seedBlank && IsAboutBlankURL(target)
	if !blankPopup && !NavigationSchemeAllowed(NavigationSourceFromContext(ctx), target) {
		return ErrNavigationSchemeFromContent
	}
	return nil
}
