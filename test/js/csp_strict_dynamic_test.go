package js_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/js"
)

const strictDynamicDocument = "https://page.example/index.html"

func TestCSPStrictDynamicIgnoresHostAndSelfSources(t *testing.T) {
	policy := js.ParseCSP("script-src 'self' https://cdn.example 'strict-dynamic' 'nonce-known'")

	for _, src := range []string{
		"https://cdn.example/app.js",
		"https://page.example/app.js",
	} {
		if policy.AllowsScript(src, strictDynamicDocument) {
			t.Errorf("AllowsScript(%q) = true under 'strict-dynamic'; host and 'self' sources must be ignored", src)
		}
	}
	if policy.AllowsDynamicScript("https://cdn.example/app.js", strictDynamicDocument) {
		t.Error("a dynamically inserted script was trusted before any nonce-authorized script ran")
	}
	if !policy.AllowsScriptWithNonce("https://cross.example/app.js", "known", strictDynamicDocument) {
		t.Error("a script carrying the policy nonce was rejected")
	}
	if policy.AllowsScriptWithNonce("https://cross.example/app.js", "unknown", strictDynamicDocument) {
		t.Error("a script with the wrong nonce was accepted")
	}
	if !policy.AllowsInlineScriptWithNonce("known") {
		t.Error("an inline script carrying the policy nonce was rejected")
	}
	if policy.AllowsInlineScriptWithNonce("unknown") {
		t.Error("an inline script with the wrong nonce was accepted")
	}
}

func TestCSPStrictDynamicNoncePropagatesTrustToInsertedScripts(t *testing.T) {
	policy := js.ParseCSP("script-src 'self' 'strict-dynamic' 'nonce-known'")

	if policy.AllowsDynamicScript("https://cross.example/module.js", strictDynamicDocument) {
		t.Fatal("cross-origin insertion was trusted before the nonce-authorized script ran")
	}
	if !policy.AllowsInlineScriptWithNonce("known") {
		t.Fatal("the nonce-authorized script was rejected")
	}
	if !policy.AllowsDynamicScript("https://cross.example/module.js", strictDynamicDocument) {
		t.Error("insertion by the nonce-authorized script was not trusted")
	}
	if policy.AllowsScript("https://cross.example/module.js", strictDynamicDocument) {
		t.Error("the trust latch re-enabled host-source matching")
	}
}

func TestCSPStrictDynamicTrustDoesNotReachParserInsertedScripts(t *testing.T) {
	policy := js.ParseCSP("script-src 'self' https://cdn.example 'strict-dynamic' 'nonce-known'")

	if !policy.AllowsInlineScriptWithNonce("known") {
		t.Fatal("the nonce-authorized script was rejected")
	}
	for _, src := range []string{
		"https://cdn.example/parser.js",
		"https://page.example/parser.js",
	} {
		if policy.AllowsScript(src, strictDynamicDocument) {
			t.Errorf("AllowsScript(%q) = true after trust; parser-inserted scripts still need a nonce", src)
		}
	}
	if !policy.AllowsDynamicScript("https://cdn.example/dynamic.js", strictDynamicDocument) {
		t.Error("the dynamic path lost trust after the nonce-authorized script ran")
	}
}

func TestCSPStrictDynamicTrustRequiresEveryEnforcingPolicy(t *testing.T) {
	policy := js.ComposeCSP(
		js.ParseCSP("script-src 'strict-dynamic' 'nonce-known'"),
		js.ParseCSP("script-src 'self'"),
	)
	if !policy.AllowsScriptWithNonce("https://page.example/app.js", "known", strictDynamicDocument) {
		t.Fatal("a script admitted by nonce in one policy and 'self' in the other was rejected")
	}
	if policy.AllowsDynamicScript("https://cross.example/module.js", strictDynamicDocument) {
		t.Error("trust was recorded without every enforcing policy accepting the nonce")
	}
}

func TestCSPHostSourcesStillApplyWithoutStrictDynamic(t *testing.T) {
	policy := js.ParseCSP("script-src 'self' https://cdn.example 'nonce-known'")

	if !policy.AllowsScript("https://cdn.example/app.js", strictDynamicDocument) {
		t.Error("an allowlisted host was rejected without 'strict-dynamic'")
	}
	if !policy.AllowsScript("https://page.example/app.js", strictDynamicDocument) {
		t.Error("'self' was rejected without 'strict-dynamic'")
	}
	if policy.AllowsScript("https://cross.example/app.js", strictDynamicDocument) {
		t.Error("a host outside the allowlist was accepted")
	}
	if policy.AllowsDynamicScript("https://cross.example/app.js", strictDynamicDocument) {
		t.Error("the trust latch applied to a policy without 'strict-dynamic'")
	}
	if !policy.AllowsInlineScriptWithNonce("known") {
		t.Error("the nonce was rejected without 'strict-dynamic'")
	}
	if !policy.AllowsScriptWithNonce("https://cross.example/app.js", "known", strictDynamicDocument) {
		t.Error("a nonce-authorized cross-origin script was rejected without 'strict-dynamic'")
	}
}

func TestCSPStrictDynamicSuppressesUnsafeInline(t *testing.T) {
	policy := js.ParseCSP("script-src 'unsafe-inline' 'strict-dynamic' 'nonce-known'")

	if policy.AllowsInlineScript() {
		t.Error("'unsafe-inline' survived 'strict-dynamic'")
	}
	if !policy.AllowsInlineScriptWithNonce("known") {
		t.Error("the nonce no longer admitted an inline script")
	}
}
