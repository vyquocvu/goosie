package style_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/css"
	"github.com/vyquocvu/goosie/internal/dom"
	"github.com/vyquocvu/goosie/internal/style"
	"github.com/vyquocvu/goosie/test/domtest"
)

type cqCheck struct {
	id    string
	match bool
}

type cqCase struct {
	name   string
	body   string
	css    string
	checks []cqCheck
}

func TestContainerQueryChromiumParity(t *testing.T) {
	for _, tc := range containerQueryChromiumCases {
		t.Run(tc.name, func(t *testing.T) {
			doc := domtest.Parse(tc.body)
			sheet := css.Parse("html, body { margin: 0 } " + tc.css)
			res := style.ResolveViewport(doc, []*css.Stylesheet{sheet}, style.Viewport{W: 1000, H: 800}, nil)
			for _, check := range tc.checks {
				node := cqFindByID(&doc.Node, check.id)
				if node == nil {
					t.Fatalf("element %q missing from fixture", check.id)
				}
				cs := res[node.ID]
				if cs == nil {
					t.Fatalf("element %q has no computed style", check.id)
				}
				got := cs.Color.R == 255 && cs.Color.G == 0 && cs.Color.B == 0
				if got != check.match {
					t.Errorf("%q matched = %v, want %v (Chromium)", check.id, got, check.match)
				}
			}
		})
	}
}

func cqFindByID(n *dom.Node, id string) *dom.Node {
	if n == nil {
		return nil
	}
	if n.Element() && n.GetAttribute("id") == id {
		return n
	}
	for c := n.FirstChild; c != nil; c = c.NextSibling {
		if found := cqFindByID(c, id); found != nil {
			return found
		}
	}
	return nil
}

var containerQueryChromiumCases = []cqCase{
	{
		name:   "basic_inside_150",
		body:   `<div style="container-type: inline-size; width: 150px"><div class="x" id="inside">in</div></div><div class="x" id="outside">out</div>`,
		css:    `@container (min-width: 200px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", false}, {"outside", false}},
	},
	{
		name:   "basic_inside_250",
		body:   `<div style="container-type: inline-size; width: 250px"><div class="x" id="inside">in</div></div><div class="x" id="outside">out</div>`,
		css:    `@container (min-width: 200px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}, {"outside", false}},
	},
	{
		name:   "named",
		body:   `<div style="container: card / inline-size; width: 300px"><div class="x" id="inside">in</div></div><div class="x" id="outside">out</div>`,
		css:    `@container card (min-width: 200px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}, {"outside", false}},
	},
	{
		name:   "named_case_sensitive",
		body:   `<div style="container: Card / inline-size; width: 300px"><div class="x" id="inside">in</div></div>`,
		css:    `@container card (min-width: 200px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", false}},
	},
	{
		name:   "named_multiple",
		body:   `<div style="container-name: other card; container-type: inline-size; width: 300px"><div class="x" id="inside">in</div></div>`,
		css:    `@container card (min-width: 200px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "name_none",
		body:   `<div style="container-name: none; container-type: inline-size; width: 300px"><div class="x" id="inside">in</div></div>`,
		css:    `@container none (min-width: 200px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", false}},
	},
	{
		name:   "container_shorthand_none",
		body:   `<div style="container: none / inline-size; width: 300px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-width: 200px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "wrong_name_then_outer",
		body:   `<div style="container: card / inline-size; width: 300px"><div style="container: other / inline-size; width: 100px"><div class="x" id="inside">in</div></div></div>`,
		css:    `@container card (min-width: 200px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "named_wrong_type_outer_size",
		body:   `<div style="container: card / size; width: 500px; height: 500px"><div style="container: card / inline-size; width: 150px"><div class="x" id="inside">in</div></div></div>`,
		css:    `@container card (min-height: 400px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "size_height",
		body:   `<div style="container-type: size; width: 300px; height: 400px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-height: 350px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "inline_height_unknown",
		body:   `<div style="container-type: inline-size; width: 300px; height: 400px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-height: 350px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", false}},
	},
	{
		name:   "nested_nearest_inline",
		body:   `<div style="container-type: size; width: 500px; height: 500px"><div style="container-type: inline-size; width: 150px"><div class="x" id="inside">in</div></div></div>`,
		css:    `@container (min-width: 400px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", false}},
	},
	{
		name:   "not_condition",
		body:   `<div style="container-type: inline-size; width: 150px"><div class="x" id="inside">in</div></div>`,
		css:    `@container not (min-width: 200px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "not_ungrouped_and_invalid",
		body:   `<div style="container-type: inline-size; width: 250px"><div class="x" id="inside">in</div></div>`,
		css:    `@container not (min-width: 300px) and (max-width: 400px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", false}},
	},
	{
		name:   "not_grouped",
		body:   `<div style="container-type: inline-size; width: 250px"><div class="x" id="inside">in</div></div>`,
		css:    `@container not ((min-width: 300px) and (max-width: 400px)) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "not_nested_paren",
		body:   `<div style="container-type: inline-size; width: 250px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (not (min-width: 300px)) and (max-width: 400px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name: "range_double_sided",
		body: `<div style="container-type: inline-size; width: 250px"><div class="x" id="inA">a</div></div>` +
			`<div style="container-type: inline-size; width: 450px"><div class="x" id="inB">b</div></div>` +
			`<div style="container-type: inline-size; width: 150px"><div class="x" id="inC">c</div></div>`,
		css:    `@container (200px < width < 400px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inA", true}, {"inB", false}, {"inC", false}},
	},
	{
		name:   "width_exact",
		body:   `<div style="container-type: inline-size; width: 300px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (width = 300px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "width_greater_equal",
		body:   `<div style="container-type: inline-size; width: 300px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (width >= 300px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "media_outer",
		body:   `<div style="container-type: inline-size; width: 300px"><div class="x" id="inside">in</div></div>`,
		css:    `@media (min-width: 100px) { @container (min-width: 200px) { .x { color: rgb(255, 0, 0) } } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "media_outer_false",
		body:   `<div style="container-type: inline-size; width: 300px"><div class="x" id="inside">in</div></div>`,
		css:    `@media (min-width: 2000px) { @container (min-width: 200px) { .x { color: rgb(255, 0, 0) } } }`,
		checks: []cqCheck{{"inside", false}},
	},
	{
		name:   "media_inner",
		body:   `<div style="container-type: inline-size; width: 300px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-width: 200px) { @media (min-width: 100px) { .x { color: rgb(255, 0, 0) } } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "no_container",
		body:   `<div class="x" id="outside">out</div>`,
		css:    `@container (min-width: 200px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"outside", false}},
	},
	{
		name:   "self_is_not_container",
		body:   `<div class="card" id="card" style="container-type: inline-size; width: 300px">c</div>`,
		css:    `@container (min-width: 200px) { .card { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"card", false}},
	},
	{
		name:   "display_contents_container_skipped",
		body:   `<div style="container-type: inline-size; width: 300px; display: contents"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-width: 200px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", false}},
	},
	{
		name:   "auto_width",
		body:   `<div style="container-type: inline-size"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-width: 900px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "auto_width_margin_950",
		body:   `<div style="container-type: inline-size; margin: 0 50px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-width: 950px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", false}},
	},
	{
		name:   "auto_width_margin_850",
		body:   `<div style="container-type: inline-size; margin: 0 50px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-width: 850px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "auto_width_padding_965",
		body:   `<div style="container-type: inline-size; padding: 20px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-width: 965px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", false}},
	},
	{
		name:   "auto_width_padding_940",
		body:   `<div style="container-type: inline-size; padding: 20px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-width: 940px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "auto_width_border_995",
		body:   `<div style="container-type: inline-size; border: 5px solid"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-width: 995px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", false}},
	},
	{
		name:   "auto_width_min_width",
		body:   `<div style="container-type: inline-size; min-width: 2000px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-width: 1500px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "auto_width_max_width_with_margin",
		body:   `<div style="container-type: inline-size; margin: 0 100px; max-width: 500px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-width: 600px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", false}},
	},
	{
		name:   "border_box_padding",
		body:   `<div style="container-type: inline-size; width: 300px; padding: 20px; border: 5px solid; box-sizing: border-box"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-width: 270px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", false}},
	},
	{
		name:   "content_box_padding",
		body:   `<div style="container-type: inline-size; width: 300px; padding: 20px; border: 5px solid; box-sizing: content-box"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-width: 270px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "percentage_width",
		body:   `<div style="width: 600px"><div style="container-type: inline-size; width: 50%"><div class="x" id="inside">in</div></div></div>`,
		css:    `@container (min-width: 400px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", false}},
	},
	{
		name:   "percentage_border_box_480",
		body:   `<div style="width: 1000px"><div style="container-type: inline-size; width: 50%; padding: 20px; box-sizing: border-box"><div class="x" id="inside">in</div></div></div>`,
		css:    `@container (min-width: 480px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", false}},
	},
	{
		name:   "percentage_border_box_440",
		body:   `<div style="width: 1000px"><div style="container-type: inline-size; width: 50%; padding: 20px; box-sizing: border-box"><div class="x" id="inside">in</div></div></div>`,
		css:    `@container (min-width: 440px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "orientation_landscape_size",
		body:   `<div style="container-type: size; width: 300px; height: 100px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (orientation: landscape) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "orientation_inline_unknown",
		body:   `<div style="container-type: inline-size; width: 300px; height: 100px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (orientation: landscape) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", false}},
	},
	{
		name:   "orientation_portrait_size",
		body:   `<div style="container-type: size; width: 100px; height: 300px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (orientation: portrait) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "aspect_ratio_range",
		body:   `<div style="container-type: size; width: 300px; height: 100px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (aspect-ratio > 2/1) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "min_aspect_ratio",
		body:   `<div style="container-type: size; width: 300px; height: 100px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-aspect-ratio: 2/1) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "aspect_ratio_inline_unknown",
		body:   `<div style="container-type: inline-size; width: 300px; height: 100px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-aspect-ratio: 2/1) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", false}},
	},
	{
		name:   "style_query_custom_property",
		body:   `<div style="container-type: normal; --theme: dark"><div class="x" id="inside">in</div></div>`,
		css:    `@container style(--theme: dark) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "style_query_inherited_no_container_type",
		body:   `<div style="--theme: dark"><div class="x" id="inside">in</div></div>`,
		css:    `@container style(--theme: dark) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "style_query_wrong_name",
		body:   `<div style="container: other; --theme: dark"><div class="x" id="inside">in</div></div>`,
		css:    `@container card style(--theme: dark) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", false}},
	},
	{
		name:   "style_query_display_contents",
		body:   `<div style="--theme: dark; display: contents"><div class="x" id="inside">in</div></div>`,
		css:    `@container style(--theme: dark) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "em_units_container_font",
		body:   `<div style="container-type: inline-size; width: 300px; font-size: 10px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-width: 25em) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "em_units_too_large",
		body:   `<div style="container-type: inline-size; width: 300px; font-size: 20px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-width: 25em) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", false}},
	},
	{
		name:   "rem_units_root_font",
		body:   `<div style="container-type: inline-size; width: 300px"><div class="x" id="inside">in</div></div>`,
		css:    `html { font-size: 20px } @container (min-width: 25rem) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", false}},
	},
	{
		name:   "calc_mixed_units",
		body:   `<div style="container-type: inline-size; width: 300px; font-size: 10px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-width: calc(100px + 10em)) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "or_condition",
		body:   `<div style="container-type: inline-size; width: 250px"><div class="x" id="inside">in</div></div>`,
		css:    `@container ((min-width: 300px) or (max-width: 400px)) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "mixed_and_or_invalid",
		body:   `<div style="container-type: inline-size; width: 250px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-width: 300px) or (max-width: 400px) and (min-width: 100px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", false}},
	},
	{
		name:   "comma_condition_invalid",
		body:   `<div style="container-type: inline-size; width: 300px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-width: 200px), (max-width: 100px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", false}},
	},
	{
		name:   "size_auto_min_height",
		body:   `<div style="container-type: size; width: 300px; min-height: 400px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-height: 300px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", false}},
	},
	{
		name:   "size_auto_height",
		body:   `<div style="container-type: size; width: 300px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-height: 1px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", false}},
	},
	{
		name:   "min_height_clamps_definite",
		body:   `<div style="container-type: size; width: 300px; height: 100px; min-height: 400px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-height: 300px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "max_height_clamps_definite",
		body:   `<div style="container-type: size; width: 300px; height: 100px; max-height: 50px"><div class="x" id="inside">in</div></div>`,
		css:    `@container (max-height: 60px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "height_border_box",
		body:   `<div style="container-type: size; width: 300px; height: 400px; padding: 20px; box-sizing: border-box"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-height: 380px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", false}},
	},
	{
		name:   "height_content_box",
		body:   `<div style="container-type: size; width: 300px; height: 400px; padding: 20px; box-sizing: content-box"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-height: 380px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
	{
		name:   "height_percentage_indefinite",
		body:   `<div style="container-type: size; width: 300px; height: 50%"><div class="x" id="inside">in</div></div>`,
		css:    `@container (min-height: 300px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", false}},
	},
	{
		name:   "height_percentage_definite",
		body:   `<div style="height: 800px"><div style="container-type: size; width: 300px; height: 50%"><div class="x" id="inside">in</div></div></div>`,
		css:    `@container (min-height: 300px) { .x { color: rgb(255, 0, 0) } }`,
		checks: []cqCheck{{"inside", true}},
	},
}
