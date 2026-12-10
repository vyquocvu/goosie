package engine_test

import (
	"testing"

	"github.com/vyquocvu/goosie/internal/ax"
)

func axRequireByID(t *testing.T, nodes []ax.Node, id string) *ax.Node {
	t.Helper()
	flat := axFlatten(nodes)
	for i := range flat {
		if flat[i].ID == id {
			return &flat[i]
		}
	}
	t.Fatalf("accessibility node id=%q missing from %+v", id, flat)
	return nil
}

func axPropValue(t *testing.T, node *ax.Node, name string) string {
	t.Helper()
	for _, p := range node.Props {
		if p.Name == name {
			return p.Value
		}
	}
	t.Fatalf("node %+v has no %q property in %+v", node, name, node.Props)
	return ""
}

func TestAccessibilityLandmarkRolesAndNames(t *testing.T) {
	s, _ := newJSSession(t, `<html><body style="margin: 0;">
<span id="lb-label">Labelledby Nav</span>
<header id="top"><p>Top header</p></header>
<nav id="primary" aria-label="Primary"><a href="/a">A</a></nav>
<nav id="plain"><a href="/b">B</a></nav>
<nav id="labelledby" aria-labelledby="lb-label"><a href="/c">C</a></nav>
<main id="main"><p>Main text</p>
<article id="art" aria-label="Art"><header id="nested-h"><p>AH</p></header><p>AB</p><footer id="nested-f"><p>AF</p></footer></article>
<section id="sec-unnamed"><p>US</p></section>
<section id="sec-named" aria-label="Named section"><p>NS</p></section>
<aside id="aside" aria-label="Aside label"><p>AS</p></aside>
</main>
<form id="form-unnamed"><input aria-label="F1"></form>
<form id="form-named" aria-label="Search formopts"><input aria-label="F2"></form>
<search id="search" aria-label="Site search"><input aria-label="S1"></search>
<footer id="bottom"><p>Bottom footer</p></footer>
<div id="eregion" role="region" aria-label="Explicit region"><p>R</p></div>
<div id="enav" role="navigation" aria-label="Explicit nav"><p>EN</p></div>
<div id="emain" role="main" aria-label="Explicit main"><p>EM</p></div>
</body></html>`)
	tree := s.AccessibilityTree()
	cases := []struct {
		id    string
		role  ax.Role
		name  string
		label string
	}{
		{"top", ax.RoleBanner, "banner", ""},
		{"primary", ax.RoleNavigation, "navigation", "Primary"},
		{"plain", ax.RoleNavigation, "navigation", ""},
		{"labelledby", ax.RoleNavigation, "navigation", "Labelledby Nav"},
		{"main", ax.RoleMain, "main", ""},
		{"art", ax.RoleArticle, "article", "Art"},
		{"sec-named", ax.RoleRegion, "region", "Named section"},
		{"aside", ax.RoleComplementary, "complementary", "Aside label"},
		{"form-unnamed", ax.RoleForm, "form", ""},
		{"form-named", ax.RoleForm, "form", "Search formopts"},
		{"search", ax.RoleSearch, "search", "Site search"},
		{"bottom", ax.RoleContentInfo, "contentinfo", ""},
		{"eregion", ax.RoleRegion, "region", "Explicit region"},
		{"enav", ax.RoleNavigation, "navigation", "Explicit nav"},
		{"emain", ax.RoleMain, "main", "Explicit main"},
	}
	for _, tc := range cases {
		node := axRequireByID(t, tree, tc.id)
		if node.Role != tc.role || node.RoleName != tc.name || node.Label != tc.label {
			t.Errorf("id=%s node = role %q/%s label %q, want %s/%q", tc.id, node.Role, node.RoleName, node.Label, tc.name, tc.label)
		}
	}
	if node := axRequireByID(t, tree, "sec-unnamed"); node.Role == ax.RoleRegion {
		t.Errorf("unnamed section announced as region: %+v", node)
	}
	if node := axRequireByID(t, tree, "nested-h"); node.Role == ax.RoleBanner {
		t.Errorf("header nested in article announced as banner: %+v", node)
	}
	if node := axRequireByID(t, tree, "nested-f"); node.Role == ax.RoleContentInfo {
		t.Errorf("footer nested in article announced as contentinfo: %+v", node)
	}
}

func TestAccessibilityListRolesAndLevels(t *testing.T) {
	s, _ := newJSSession(t, `<html><body style="margin: 0;">
<ul id="list"><li id="i1">One</li><li id="i2">Two <ul><li id="i3">Nested</li></ul></li></ul>
<ol id="olist"><li id="i4">Ordered</li></ol>
<div id="elist" role="list" aria-label="Explicit list"><div id="eli" role="listitem">Item</div></div>
</body></html>`)
	tree := s.AccessibilityTree()
	if node := axRequireByID(t, tree, "list"); node.Role != ax.RoleList || node.RoleName != "list" {
		t.Errorf("ul node = %+v, want list", node)
	}
	if node := axRequireByID(t, tree, "olist"); node.Role != ax.RoleList {
		t.Errorf("ol node = %+v, want list", node)
	}
	for _, tc := range []struct {
		id    string
		level int
	}{
		{"i1", 1},
		{"i2", 1},
		{"i3", 2},
		{"i4", 1},
	} {
		node := axRequireByID(t, tree, tc.id)
		if node.Role != ax.RoleListItem || node.RoleName != "listitem" || node.Level != tc.level {
			t.Errorf("li id=%s = %+v, want listitem level %d", tc.id, node, tc.level)
		}
	}
	if node := axRequireByID(t, tree, "eli"); node.Role != ax.RoleListItem || node.Label != "" {
		t.Errorf("authored listitem = %+v, want listitem with no name from its content", node)
	}
	if node := axRequireByID(t, tree, "elist"); node.Role != ax.RoleList || node.Label != "Explicit list" {
		t.Errorf("authored list = %+v, want list labelled Explicit list", node)
	}
}

func TestAccessibilityTableRoles(t *testing.T) {
	s, _ := newJSSession(t, `<html><body style="margin: 0;">
<table id="t" aria-label="Data table">
<caption id="cap">Cap text</caption>
<thead id="thead"><tr id="r1"><th id="ch1" scope="col">ColH</th><th id="ch2">PlainHead</th></tr></thead>
<tbody id="tbody">
<tr id="r2"><th id="rh1" scope="row">RowH</th><td id="c1">Cell1</td></tr>
<tr id="r3"><th id="rh2">PlainBodyTH</th><td id="c2">Cell2</td></tr>
</tbody>
<tfoot id="tfoot"><tr id="r4"><td id="c3">FootCell</td></tr></tfoot>
</table>
</body></html>`)
	tree := s.AccessibilityTree()
	if node := axRequireByID(t, tree, "t"); node.Role != ax.RoleTable || node.Label != "Data table" {
		t.Errorf("table = %+v, want table labelled Data table", node)
	}
	if node := axRequireByID(t, tree, "cap"); node.Role != ax.RoleCaption || node.Label != "" {
		t.Errorf("caption = %+v, want caption with no name of its own", node)
	}
	for _, id := range []string{"thead", "tbody", "tfoot"} {
		if node := axRequireByID(t, tree, id); node.Role != ax.RoleRowGroup {
			t.Errorf("%s = %+v, want rowgroup", id, node)
		}
	}
	for _, id := range []string{"r1", "r2", "r3", "r4"} {
		if node := axRequireByID(t, tree, id); node.Role != ax.RoleRow {
			t.Errorf("%s = %+v, want row", id, node)
		}
	}
	for _, tc := range []struct {
		id    string
		role  ax.Role
		label string
	}{
		{"ch1", ax.RoleColumnHeader, "ColH"},
		{"ch2", ax.RoleColumnHeader, "PlainHead"},
		{"rh1", ax.RoleRowHeader, "RowH"},
		{"rh2", ax.RoleRowHeader, "PlainBodyTH"},
		{"c1", ax.RoleCell, "Cell1"},
		{"c2", ax.RoleCell, "Cell2"},
		{"c3", ax.RoleCell, "FootCell"},
	} {
		node := axRequireByID(t, tree, tc.id)
		if node.Role != tc.role || node.Label != tc.label {
			t.Errorf("cell id=%s = %+v, want role %s label %q", tc.id, node, tc.role, tc.label)
		}
	}

	s2, _ := newJSSession(t, `<html><body style="margin: 0;"><table id="t2"><caption>OnlyCap</caption><tr><td>X</td></tr></table></body></html>`)
	if node := axRequireByID(t, s2.AccessibilityTree(), "t2"); node.Label != "OnlyCap" {
		t.Errorf("caption-only table = %+v, want name from its caption", node)
	}
}

func TestAccessibilityAuthoredWidgetRoles(t *testing.T) {
	s, _ := newJSSession(t, `<html><body style="margin: 0;">
<div role="tablist" aria-label="Tabs" id="tablist"><div role="tab" aria-selected="true" id="tab1">Tab One</div><div role="tab" aria-selected="false" id="tab2">Tab Two</div></div>
<div role="tabpanel" aria-label="Panel1" id="tabpanel"><p>Panel text</p></div>
<div role="menu" aria-label="M" id="menu"><div role="menuitem" id="mi1">Menu Item1</div><div role="menuitemcheckbox" aria-checked="true" id="mic">Mic</div><div role="menuitemradio" aria-checked="false" id="mir">Mir</div></div>
<div role="menubar" id="menubar"><div role="menuitem">BarItem</div></div>
<div role="dialog" aria-label="Dlg" id="dialog"><p>Dialog text</p></div>
<div role="alertdialog" aria-label="AD" id="alertdialog"><p>AlertDialogText</p></div>
<div role="alert" id="alert">Alert text</div>
<div role="tree" aria-label="Tree" id="tree"><div role="treeitem" aria-expanded="true" aria-selected="true" id="ti1">TreeItem1</div></div>
<div role="radiogroup" aria-label="RG" id="radiogroup"><div role="radio" aria-checked="false" id="rg-radio">RInGroup</div></div>
<figure id="fig" aria-label="Figlabel"><figcaption>Caption text</figcaption></figure>
<hr id="sep">
</body></html>`)
	tree := s.AccessibilityTree()
	if node := axRequireByID(t, tree, "tablist"); node.Role != ax.RoleTabGroup || node.Label != "Tabs" {
		t.Errorf("tablist = %+v, want tablist labelled Tabs", node)
	}
	if node := axRequireByID(t, tree, "tab1"); node.Role != ax.RoleTab || node.Label != "Tab One" || !node.Selected {
		t.Errorf("selected tab = %+v, want tab Tab One selected", node)
	} else if got := axPropValue(t, node, "selected"); got != "true" {
		t.Errorf("selected tab selected prop = %q, want true", got)
	}
	if node := axRequireByID(t, tree, "tab2"); node.Selected {
		t.Errorf("unselected tab = %+v, want not selected", node)
	} else if got := axPropValue(t, node, "selected"); got != "false" {
		t.Errorf("unselected tab selected prop = %q, want false", got)
	}
	if node := axRequireByID(t, tree, "tabpanel"); node.Role != ax.RoleTabPanel || node.Label != "Panel1" {
		t.Errorf("tabpanel = %+v, want tabpanel labelled Panel1", node)
	}
	if node := axRequireByID(t, tree, "menu"); node.Role != ax.RoleMenu || node.Label != "M" {
		t.Errorf("menu = %+v, want menu labelled M", node)
	}
	if node := axRequireByID(t, tree, "mi1"); node.Role != ax.RoleMenuItem || node.Label != "Menu Item1" {
		t.Errorf("menuitem = %+v, want menuitem named by its content", node)
	}
	if node := axRequireByID(t, tree, "mic"); node.Role != ax.RoleMenuItem || node.RoleName != "menuitemcheckbox" {
		t.Errorf("menuitemcheckbox = %+v, want menuitem role named menuitemcheckbox", node)
	} else if got := axPropValue(t, node, "checked"); got != "true" {
		t.Errorf("menuitemcheckbox checked = %q, want true", got)
	}
	if node := axRequireByID(t, tree, "mir"); node.RoleName != "menuitemradio" {
		t.Errorf("menuitemradio = %+v, want role name menuitemradio", node)
	} else if got := axPropValue(t, node, "checked"); got != "false" {
		t.Errorf("menuitemradio checked = %q, want false", got)
	}
	if node := axRequireByID(t, tree, "menubar"); node.Role != ax.RoleMenuBar {
		t.Errorf("menubar = %+v, want menubar", node)
	}
	if node := axRequireByID(t, tree, "dialog"); node.Role != ax.RoleDialog || node.Label != "Dlg" {
		t.Errorf("dialog = %+v, want dialog labelled Dlg", node)
	} else if got := axPropValue(t, node, "modal"); got != "false" {
		t.Errorf("dialog modal = %q, want false", got)
	}
	if node := axRequireByID(t, tree, "alertdialog"); node.Role != ax.RoleAlertDialog || node.Label != "AD" {
		t.Errorf("alertdialog = %+v, want alertdialog labelled AD", node)
	}
	if node := axRequireByID(t, tree, "alert"); node.Role != ax.RoleAlert || node.Label != "" {
		t.Errorf("alert = %+v, want alert with no name from its content", node)
	}
	if node := axRequireByID(t, tree, "tree"); node.Role != ax.RoleTree || node.Label != "Tree" {
		t.Errorf("tree = %+v, want tree labelled Tree", node)
	}
	if node := axRequireByID(t, tree, "ti1"); node.Role != ax.RoleTreeItem || node.Label != "TreeItem1" || !node.Selected || node.Level != 1 {
		t.Errorf("treeitem = %+v, want selected treeitem TreeItem1 level 1", node)
	} else if got := axPropValue(t, node, "expanded"); got != "true" {
		t.Errorf("treeitem expanded = %q, want true", got)
	}
	if node := axRequireByID(t, tree, "radiogroup"); node.Role != ax.RoleRadioGroup || node.Label != "RG" {
		t.Errorf("radiogroup = %+v, want radiogroup labelled RG", node)
	}
	if node := axRequireByID(t, tree, "rg-radio"); node.Role != ax.RoleRadio {
		t.Errorf("radio in radiogroup = %+v, want radio", node)
	} else if got := axPropValue(t, node, "checked"); got != "false" {
		t.Errorf("radio in radiogroup checked = %q, want false", got)
	}
	if node := axRequireByID(t, tree, "fig"); node.Role != ax.RoleFigure || node.Label != "Figlabel" {
		t.Errorf("figure = %+v, want figure labelled Figlabel", node)
	}
	if node := axRequireByID(t, tree, "sep"); node.Role != ax.RoleSeparator {
		t.Errorf("hr = %+v, want separator", node)
	} else if got := axPropValue(t, node, "orientation"); got != "horizontal" {
		t.Errorf("hr orientation = %q, want horizontal", got)
	}
}

func TestAccessibilityAuthoredRangeFamilyRoles(t *testing.T) {
	s, _ := newJSSession(t, `<html><body style="margin: 0;">
<div role="slider" aria-label="Sl" aria-valuemin="0" aria-valuemax="100" aria-valuenow="30" aria-valuetext="thirty" id="sl"></div>
<div role="spinbutton" aria-label="Spin" aria-valuemin="1" aria-valuemax="5" aria-valuenow="2" id="sp"></div>
<div role="searchbox" aria-label="SB" id="sb">typed</div>
<div role="progressbar" aria-label="PB" aria-valuemin="0" aria-valuemax="50" aria-valuenow="25" id="pb"></div>
<div role="meter" aria-label="Mt" aria-valuemin="0" aria-valuemax="10" aria-valuenow="4" id="mt"></div>
<div role="checkbox" aria-checked="mixed" id="ecb">Authored CB</div>
<div role="radio" aria-checked="true" id="er">Authored Radio</div>
<div role="switch" aria-checked="false" id="esw">Authored Switch</div>
<div role="textbox" aria-label="ETB" id="etb">hello</div>
<progress id="np" value="70" max="100" aria-label="Loading"></progress>
</body></html>`)
	tree := s.AccessibilityTree()
	if node := axRequireByID(t, tree, "sl"); node.Role != ax.RoleSlider || node.Value != "30" {
		t.Errorf("slider = %+v, want slider value 30", node)
	} else {
		if got := axPropValue(t, node, "valuemin"); got != "0" {
			t.Errorf("slider valuemin = %q, want 0", got)
		}
		if got := axPropValue(t, node, "valuemax"); got != "100" {
			t.Errorf("slider valuemax = %q, want 100", got)
		}
		if got := axPropValue(t, node, "valuenow"); got != "30" {
			t.Errorf("slider valuenow = %q, want 30", got)
		}
		if got := axPropValue(t, node, "valuetext"); got != "thirty" {
			t.Errorf("slider valuetext = %q, want thirty", got)
		}
	}
	if node := axRequireByID(t, tree, "sp"); node.Role != ax.RoleSpinButton || node.Value != "2" {
		t.Errorf("spinbutton = %+v, want spinbutton value 2", node)
	} else if got := axPropValue(t, node, "valuetext"); got != "2" {
		t.Errorf("spinbutton valuetext = %q, want 2", got)
	}
	if node := axRequireByID(t, tree, "sb"); node.Role != ax.RoleSearchBox || node.Label != "SB" || node.Value != "typed" {
		t.Errorf("searchbox = %+v, want searchbox SB with value typed", node)
	}
	if node := axRequireByID(t, tree, "pb"); node.Role != ax.RoleProgressBar || node.Value != "25" {
		t.Errorf("progressbar = %+v, want progressbar value 25", node)
	} else if got := axPropValue(t, node, "valuemax"); got != "50" {
		t.Errorf("progressbar valuemax = %q, want 50", got)
	}
	if node := axRequireByID(t, tree, "mt"); node.Role != ax.RoleMeter || node.Value != "4" {
		t.Errorf("meter = %+v, want meter value 4", node)
	}
	if node := axRequireByID(t, tree, "ecb"); node.Role != ax.RoleCheckBox || node.Label != "Authored CB" {
		t.Errorf("authored checkbox = %+v, want checkbox named by its content", node)
	} else if got := axPropValue(t, node, "checked"); got != "mixed" {
		t.Errorf("authored checkbox checked = %q, want mixed", got)
	}
	if node := axRequireByID(t, tree, "er"); node.Role != ax.RoleRadio || !node.Selected {
		t.Errorf("authored radio = %+v, want selected radio", node)
	} else if got := axPropValue(t, node, "checked"); got != "true" {
		t.Errorf("authored radio checked = %q, want true", got)
	}
	if node := axRequireByID(t, tree, "esw"); node.Role != ax.RoleSwitch || node.Label != "Authored Switch" {
		t.Errorf("authored switch = %+v, want switch named by its content", node)
	} else if got := axPropValue(t, node, "checked"); got != "false" {
		t.Errorf("authored switch checked = %q, want false", got)
	}
	if node := axRequireByID(t, tree, "etb"); node.Role != ax.RoleTextField || node.Label != "ETB" || node.Value != "hello" {
		t.Errorf("authored textbox = %+v, want textbox ETB with value hello", node)
	}
	if node := axRequireByID(t, tree, "np"); node.Role != ax.RoleProgressBar || node.Value != "70/100" || node.Label != "Loading" {
		t.Errorf("native progress = %+v, want progressbar 70/100 labelled Loading", node)
	} else if got := axPropValue(t, node, "valuenow"); got != "70" {
		t.Errorf("native progress valuenow = %q, want 70", got)
	}
}

func TestAccessibilityNativeCheckboxAndRadio(t *testing.T) {
	s, _ := newJSSession(t, `<html><body style="margin: 0;">
<input id="cb1" type="checkbox" aria-label="CB unchecked">
<label for="cb2">Labelled CB</label><input id="cb2" type="checkbox" checked>
<input id="cb3" type="checkbox" aria-label="CB disabled" disabled checked>
<input id="cbmix" type="checkbox" aria-label="CB mixed">
<input id="r1" type="radio" name="g" aria-label="R1">
<input id="r2" type="radio" name="g" checked aria-label="R2 checked">
</body></html>`)
	if _, err := s.EvaluateJS(`document.getElementById("cbmix").indeterminate = true`); err != nil {
		t.Fatalf("set indeterminate: %v", err)
	}
	tree := s.AccessibilityTree()
	if node := axRequireByID(t, tree, "cb1"); node.Role != ax.RoleCheckBox || node.Label != "CB unchecked" || node.Selected {
		t.Errorf("unchecked checkbox = %+v, want checkbox CB unchecked not selected", node)
	} else if got := axPropValue(t, node, "checked"); got != "false" {
		t.Errorf("unchecked checkbox checked = %q, want false", got)
	}
	if node := axRequireByID(t, tree, "cb2"); node.Label != "Labelled CB" || !node.Selected {
		t.Errorf("labelled checkbox = %+v, want Labelled CB selected", node)
	} else if got := axPropValue(t, node, "checked"); got != "true" {
		t.Errorf("checked checkbox checked = %q, want true", got)
	}
	if node := axRequireByID(t, tree, "cb3"); !node.Disabled {
		t.Errorf("disabled checkbox = %+v, want disabled", node)
	} else if got := axPropValue(t, node, "disabled"); got != "true" {
		t.Errorf("disabled checkbox disabled prop = %q, want true", got)
	}
	if node := axRequireByID(t, tree, "cbmix"); node.Selected {
		t.Errorf("mixed checkbox = %+v, want not selected", node)
	} else if got := axPropValue(t, node, "checked"); got != "mixed" {
		t.Errorf("mixed checkbox checked = %q, want mixed", got)
	}
	if node := axRequireByID(t, tree, "r1"); node.Role != ax.RoleRadio || node.Selected {
		t.Errorf("unchecked radio = %+v, want radio not selected", node)
	} else if got := axPropValue(t, node, "checked"); got != "false" {
		t.Errorf("unchecked radio checked = %q, want false", got)
	}
	if node := axRequireByID(t, tree, "r2"); node.Role != ax.RoleRadio || !node.Selected {
		t.Errorf("checked radio = %+v, want selected radio", node)
	} else if got := axPropValue(t, node, "checked"); got != "true" {
		t.Errorf("checked radio checked = %q, want true", got)
	}
}

func TestAccessibilityNativeRangeNumberAndSearch(t *testing.T) {
	s := newFocusSession(t, `<html><body style="margin: 0;">
<input id="rg1" type="range" min="10" max="100" value="42" aria-label="Range1">
<input id="rg2" type="range" aria-label="Range default">
<input id="rg3" type="range" min="0" max="10" value="5" aria-valuetext="five" aria-label="RangeVT">
<input id="rgc" type="range" min="10" max="20" value="99" aria-label="ClampR">
<input id="num" type="number" min="1" max="9" value="3" aria-label="Num">
<input id="numdef" type="number" value="5" aria-label="NumDef">
<input id="se" type="search" value="qq" aria-label="SearchInput">
<label for="em">Email label</label><input id="em" type="email" value="a@b.c">
<input id="tx" type="text" value="hello" aria-label="TextInput">
</body></html>`)
	tree := s.AccessibilityTree()
	if node := axRequireByID(t, tree, "rg1"); node.Role != ax.RoleSlider || node.Value != "42" || node.Label != "Range1" {
		t.Errorf("range = %+v, want slider Range1 value 42", node)
	} else {
		if got := axPropValue(t, node, "valuemin"); got != "10" {
			t.Errorf("range valuemin = %q, want 10", got)
		}
		if got := axPropValue(t, node, "valuemax"); got != "100" {
			t.Errorf("range valuemax = %q, want 100", got)
		}
		if got := axPropValue(t, node, "valuenow"); got != "42" {
			t.Errorf("range valuenow = %q, want 42", got)
		}
		if got := axPropValue(t, node, "valuetext"); got != "42" {
			t.Errorf("range valuetext = %q, want 42", got)
		}
	}
	if node := axRequireByID(t, tree, "rg2"); node.Value != "50" {
		t.Errorf("default range = %+v, want value 50", node)
	} else if got := axPropValue(t, node, "valuemax"); got != "100" {
		t.Errorf("default range valuemax = %q, want 100", got)
	}
	if node := axRequireByID(t, tree, "rg3"); node.Value != "5" {
		t.Errorf("range with valuetext = %+v, want value 5", node)
	} else if got := axPropValue(t, node, "valuetext"); got != "five" {
		t.Errorf("range valuetext = %q, want five", got)
	}
	if node := axRequireByID(t, tree, "rgc"); node.Value != "20" {
		t.Errorf("clamped range = %+v, want value 20", node)
	}
	if node := axRequireByID(t, tree, "num"); node.Role != ax.RoleSpinButton || node.Value != "3" {
		t.Errorf("number = %+v, want spinbutton value 3", node)
	} else {
		if got := axPropValue(t, node, "valuemin"); got != "1" {
			t.Errorf("number valuemin = %q, want 1", got)
		}
		if got := axPropValue(t, node, "valuemax"); got != "9" {
			t.Errorf("number valuemax = %q, want 9", got)
		}
		if got := axPropValue(t, node, "valuetext"); got != "3" {
			t.Errorf("number valuetext = %q, want 3", got)
		}
	}
	if node := axRequireByID(t, tree, "numdef"); node.Role != ax.RoleSpinButton {
		t.Errorf("default number = %+v, want spinbutton", node)
	} else if got := axPropValue(t, node, "valuemax"); got != "0" {
		t.Errorf("default number valuemax = %q, want 0", got)
	}
	if node := axRequireByID(t, tree, "se"); node.Role != ax.RoleSearchBox || node.Value != "qq" || node.Label != "SearchInput" {
		t.Errorf("search input = %+v, want searchbox SearchInput value qq", node)
	}
	if node := axRequireByID(t, tree, "em"); node.Role != ax.RoleTextField || node.Label != "Email label" || node.Value != "a@b.c" {
		t.Errorf("email input = %+v, want textbox Email label value a@b.c", node)
	}
	if node := axRequireByID(t, tree, "tx"); node.Role != ax.RoleTextField || node.Value != "hello" {
		t.Errorf("text input = %+v, want textbox value hello", node)
	}
}

func TestAccessibilityNativeFileDateTimeAndColor(t *testing.T) {
	s := newFocusSession(t, `<html><body style="margin: 0;">
<input id="fi1" type="file" aria-label="FileInput">
<input id="fi2" type="file">
<input id="da" type="date" value="2026-01-02" aria-label="DateInput">
<input id="ti" type="time" value="13:45" aria-label="TimeInput">
<input id="dt" type="datetime-local" value="2026-01-02T13:45" aria-label="DTInput">
<input id="mo" type="month" value="2026-03" aria-label="MonthInput">
<input id="wk" type="week" value="2026-W10" aria-label="WeekInput">
<input id="co" type="color" value="#FF0000" aria-label="ColorInput">
<input id="codef" type="color" aria-label="Color default">
</body></html>`)
	tree := s.AccessibilityTree()
	if node := axRequireByID(t, tree, "fi1"); node.Role != ax.RoleButton || node.Label != "FileInput" || node.Value != "No file chosen" {
		t.Errorf("file input = %+v, want button FileInput value No file chosen", node)
	}
	if node := axRequireByID(t, tree, "fi2"); node.Role != ax.RoleButton || node.Label != "Choose File" {
		t.Errorf("unlabelled file input = %+v, want button Choose File", node)
	}
	if node := axRequireByID(t, tree, "da"); node.Role != ax.RoleDate || node.RoleName != "Date" || node.Value != "2026-01-02" || node.Label != "DateInput" {
		t.Errorf("date input = %+v, want Date DateInput value 2026-01-02", node)
	}
	if node := axRequireByID(t, tree, "ti"); node.Role != ax.RoleTime || node.RoleName != "InputTime" || node.Value != "13:45" {
		t.Errorf("time input = %+v, want InputTime value 13:45", node)
	}
	if node := axRequireByID(t, tree, "dt"); node.Role != ax.RoleDateTime || node.RoleName != "DateTime" || node.Value != "2026-01-02T13:45" {
		t.Errorf("datetime-local input = %+v, want DateTime value 2026-01-02T13:45", node)
	}
	if node := axRequireByID(t, tree, "mo"); node.Role != ax.RoleDateTime || node.Value != "2026-03" {
		t.Errorf("month input = %+v, want DateTime value 2026-03", node)
	}
	if node := axRequireByID(t, tree, "wk"); node.Role != ax.RoleDateTime || node.Value != "2026-W10" {
		t.Errorf("week input = %+v, want DateTime value 2026-W10", node)
	}
	if node := axRequireByID(t, tree, "co"); node.Role != ax.RoleColorWell || node.RoleName != "ColorWell" || node.Value != "#ff0000" {
		t.Errorf("color input = %+v, want ColorWell value #ff0000", node)
	}
	if node := axRequireByID(t, tree, "codef"); node.Value != "#000000" {
		t.Errorf("default color input = %+v, want value #000000", node)
	}
}

func axCheckLabel(t *testing.T, tree []ax.Node, id, want string) {
	t.Helper()
	if node := axRequireByID(t, tree, id); node.Label != want {
		t.Errorf("id=%s name = %q, want %q (Chromium 153 anchor)", id, node.Label, want)
	}
}

func axForBothSessions(t *testing.T, html string, check func(t *testing.T, tree []ax.Node)) {
	t.Helper()
	t.Run("js", func(t *testing.T) {
		s, _ := newJSSession(t, html)
		check(t, s.AccessibilityTree())
	})
	t.Run("nojs", func(t *testing.T) {
		s := newFocusSession(t, html)
		check(t, s.AccessibilityTree())
	})
}

func TestAccessibilityAccNameLabelledBy(t *testing.T) {
	axForBothSessions(t, `<html><body style="margin: 0;">
<button id="basic" aria-labelledby="l1">Ignored</button><span id="l1">Hello</span>
<button id="multi" aria-labelledby="a b">Ignored</button><span id="a">A</span><span id="b">B</span>
<button id="hiddenref" aria-labelledby="h">Ignored</button><span id="h" style="display:none">Hidden ref</span>
<button id="hiddenchild" aria-labelledby="r">Ignored</button><span id="r">Keep<span style="display:none">Drop</span></span>
<button id="reflabel" aria-labelledby="rl">Ignored</button><span id="rl" aria-label="RefLabel">RefText</span>
<button id="missing" aria-labelledby="nope" aria-label="Fallback">Content</button>
<button id="missingcontent" aria-labelledby="nope">Content</button>
<button id="self" aria-labelledby="self">Content</button>
<button id="chain" aria-labelledby="ca">C</button><span id="ca" aria-labelledby="cb">A</span><span id="cb">B</span>
<button id="emptyref" aria-labelledby="empty a">Content</button><span id="empty"></span>
</body></html>`, func(t *testing.T, tree []ax.Node) {
		axCheckLabel(t, tree, "basic", "Hello")
		axCheckLabel(t, tree, "multi", "A B")
		axCheckLabel(t, tree, "hiddenref", "Hidden ref")
		axCheckLabel(t, tree, "hiddenchild", "Keep")
		axCheckLabel(t, tree, "reflabel", "RefLabel")
		axCheckLabel(t, tree, "missing", "Fallback")
		axCheckLabel(t, tree, "missingcontent", "Content")
		axCheckLabel(t, tree, "self", "Content")
		axCheckLabel(t, tree, "chain", "A")
		axCheckLabel(t, tree, "emptyref", "A")
	})
}

func TestAccessibilityAccNameNativeSources(t *testing.T) {
	axForBothSessions(t, `<html><body style="margin: 0;">
<label for="t1">ForLabel</label><input id="t1" type="text">
<label>WrapLabel<input id="t2" type="text"></label>
<label for="t3">One</label><label for="t3">Two</label><input id="t3" type="text">
<input id="t4" type="text" title="Ti" placeholder="Ph">
<input id="t5" type="text" placeholder="Ph">
<input id="t6" type="submit">
<input id="t7" type="reset">
<label for="t8">Send label</label><input id="t8" type="submit">
<input id="t9" type="button" value="Do">
<select id="t10"><option>O</option></select>
<label for="t11">Sel label</label><select id="t11"><option>O</option></select>
<img id="t12" src="x.png" width="20" height="20" alt="Alt text">
<img id="t13" src="x.png" width="20" height="20" title="Title text">
<img id="t14" src="x.png" width="20" height="20" alt="" title="Ti">
<fieldset id="t15"><legend>Leg</legend></fieldset>
<table id="t16"><caption>Cap</caption><tr><td>X</td></tr></table>
<label><input id="t17" type="checkbox">Check me</label>
<label for="t18">ForL</label><label><input id="t18" type="radio">WrapL</label>
<input id="t19" type="file">
<label for="t20">File label</label><input id="t20" type="file">
<label for="t21">Prog label</label><progress id="t21" value="5" max="10"></progress>
</body></html>`, func(t *testing.T, tree []ax.Node) {
		axCheckLabel(t, tree, "t1", "ForLabel")
		axCheckLabel(t, tree, "t2", "WrapLabel")
		axCheckLabel(t, tree, "t3", "One Two")
		axCheckLabel(t, tree, "t4", "Ti")
		axCheckLabel(t, tree, "t5", "Ph")
		axCheckLabel(t, tree, "t6", "Submit")
		axCheckLabel(t, tree, "t7", "Reset")
		axCheckLabel(t, tree, "t8", "Send label")
		axCheckLabel(t, tree, "t9", "Do")
		axCheckLabel(t, tree, "t10", "")
		axCheckLabel(t, tree, "t11", "Sel label")
		axCheckLabel(t, tree, "t12", "Alt text")
		axCheckLabel(t, tree, "t13", "Title text")
		axCheckLabel(t, tree, "t14", "")
		axCheckLabel(t, tree, "t15", "Leg")
		axCheckLabel(t, tree, "t16", "Cap")
		axCheckLabel(t, tree, "t17", "Check me")
		axCheckLabel(t, tree, "t18", "ForL WrapL")
		axCheckLabel(t, tree, "t19", "Choose File")
		axCheckLabel(t, tree, "t20", "File label")
		axCheckLabel(t, tree, "t21", "Prog label")
	})
}

func TestAccessibilityAccNameAuthoredTooltip(t *testing.T) {
	s, _ := newJSSession(t, `<html><body style="margin: 0;"><div id="tip" role="tooltip">Tip <span>text</span></div></body></html>`)
	axCheckLabel(t, s.AccessibilityTree(), "tip", "Tip text")
}

func TestAccessibilityAccNameContentRules(t *testing.T) {
	axForBothSessions(t, `<html><body style="margin: 0;">
<button id="c1">Keep<span style="display:none">Drop</span></button>
<button id="c2">Keep<span aria-hidden="true">Drop</span></button>
<button id="c3"><img src="x.png" alt="Icon">Go</button>
<h2 id="c4">Keep<span aria-hidden="true">Drop</span> Tail</h2>
<table><tr><td id="c5"><img src="x.png" alt="Pic"></td></tr></table>
<a id="c6" href="/x">Link <b>text</b></a>
</body></html>`, func(t *testing.T, tree []ax.Node) {
		axCheckLabel(t, tree, "c1", "Keep")
		axCheckLabel(t, tree, "c2", "Keep")
		axCheckLabel(t, tree, "c3", "Icon Go")
		axCheckLabel(t, tree, "c4", "Keep Tail")
		axCheckLabel(t, tree, "c5", "Pic")
		axCheckLabel(t, tree, "c6", "Link text")
	})
}
