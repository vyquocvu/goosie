// Oracle for the accessibility role expansion: which role, name, value and
// role-defining properties does Chromium expose for landmarks, lists, tables,
// authored widgets and native input types?
//
// Every expectation below was copied out of a Chromium 153.0.8010.12
// Accessibility.getFullAXTree dump on this host (the same browser the
// verify-optionax-* anchors measured), not written from a specification.
// accessibility.getFullAXTree answers a flat list, so the tree is rebuilt
// from the childId graph and ignored wrappers are spliced through, exactly
// as in verify-optionax-roles.js.
//
// Shapes measured but deliberately not asserted here, because Goosie takes
// the ARIA-in-HTML reading instead and the divergence is disclosed in the
// engine tests: a tbody reports as an ignored `none` wrapper here while
// Goosie names it rowgroup; a table with no caption, header cell or scope
// reports as LayoutTable here while Goosie names every table element
// `table`; a header/footer inside sectioning content reports as
// sectionheader/sectionfooter here while Goosie keeps the generic group;
// date/time/month/week inputs carry spinbutton segment children and a
// picker button here while Goosie emits the single Date/InputTime/DateTime
// node; an authored slider's aria-valuetext reports "" here while Goosie
// echoes it (and falls back to the value, as a native range does here).
//
// Run: node scripts/verify-ax-roles.js
//      (needs playwright chromium: `npm i -D playwright && npx playwright install chromium`)
const { chromium } = require('playwright');

const propsOf = (n) => {
  const out = {};
  for (const p of n.properties || []) {
    out[p.name] = p.value && (p.value.value !== undefined ? p.value.value : p.value);
  }
  return out;
};

const axOf = async (page) => {
  const client = await page.context().newCDPSession(page);
  await client.send('Accessibility.enable');
  const { nodes } = await client.send('Accessibility.getFullAXTree');
  await client.detach();
  const byId = new Map(nodes.map((n) => [n.nodeId, n]));
  const shape = (n) => ({
    role: n.role ? n.role.value : undefined,
    name: n.name ? n.name.value : undefined,
    value: n.value ? n.value.value : undefined,
    props: propsOf(n),
    children: (n.childIds || []).map((id) => byId.get(id)).filter(Boolean).flatMap((k) => {
      const walk = (m) => (m.ignored
        ? (m.childIds || []).map((id) => byId.get(id)).filter(Boolean).flatMap(walk)
        : [shape(m)]);
      return walk(k);
    }),
  });
  const root = nodes.find((n) => n.role && n.role.value === 'RootWebArea');
  const tree = root ? shape(root) : undefined;
  const flat = [];
  const walk = (n) => { flat.push(n); for (const k of n.children || []) walk(k); };
  if (tree) walk(tree);
  return flat.filter((n) => n.role !== 'RootWebArea');
};

const checks = [];
const check = (label, got, want) => {
  const ok = JSON.stringify(got) === JSON.stringify(want);
  checks.push({ label, ok, got, want });
  console.log(`${ok ? '  ok  ' : ' FAIL '} ${label}: ${JSON.stringify(got)}${ok ? '' : ' != ' + JSON.stringify(want)}`);
};

const byRole = (flat, role) => flat.filter((n) => n.role === role);
const names = (flat, role) => byRole(flat, role).map((n) => n.name);
const first = (flat, role, name) => byRole(flat, role).find((n) => n.name === name);

(async () => {
  const browser = await chromium.launch();
  console.log(`browser version ${browser.version()}`);

  {
    const page = await browser.newPage();
    await page.setContent(`<!doctype html><html><body>
      <header><p>Top header text</p></header>
      <nav aria-label="Primary"><a href="/a">A</a></nav>
      <nav><a href="/b">B</a></nav>
      <main><p>Main text</p>
        <section><p>Unnamed section</p></section>
        <section aria-label="Named section"><p>Named section text</p></section>
        <article aria-label="Art"><header><p>Article header</p></header><p>Article body</p><footer><p>Article footer</p></footer></article>
        <aside aria-label="Aside label"><p>Aside text</p></aside>
      </main>
      <form><input aria-label="F1"></form>
      <form aria-label="Search formopts"><input aria-label="F2"></form>
      <search aria-label="Site search"><input aria-label="S1"></search>
      <footer><p>Top footer</p></footer>
    </body></html>`);
    await page.waitForTimeout(30);
    const flat = await axOf(page);
    check('banner count (nested header is no banner)', byRole(flat, 'banner').length, 1);
    check('contentinfo count (nested footer is no contentinfo)', byRole(flat, 'contentinfo').length, 1);
    check('navigation names', names(flat, 'navigation'), ['Primary', '']);
    check('main count', byRole(flat, 'main').length, 1);
    check('region names (unnamed section stays generic)', names(flat, 'region'), ['Named section']);
    check('article names', names(flat, 'article'), ['Art']);
    check('complementary names', names(flat, 'complementary'), ['Aside label']);
    check('form names (both forms are landmarks)', names(flat, 'form'), ['', 'Search formopts']);
    check('search names', names(flat, 'search'), ['Site search']);
    await page.close();
  }

  {
    const page = await browser.newPage();
    await page.setContent(`<!doctype html><html><body>
      <ul><li>One</li><li>Two <ul><li>Nested</li></ul></li></ul>
      <table aria-label="T">
        <caption>Cap text</caption>
        <thead><tr><th scope="col">ColH</th><th>PlainHead</th></tr></thead>
        <tbody><tr><th scope="row">RowH</th><td>Cell1</td></tr>
        <tr><th>PlainBodyTH</th><td>Cell2</td></tr></tbody>
      </table>
      <table id="t2"><caption>OnlyCap</caption><tr><td>X</td></tr></table>
    </body></html>`);
    await page.waitForTimeout(30);
    const flat = await axOf(page);
    check('list count (outer, nested)', byRole(flat, 'list').length, 2);
    check('listitem levels', byRole(flat, 'listitem').map((n) => n.props.level), [1, 1, 2]);
    check('table names', names(flat, 'table'), ['T', 'OnlyCap']);
    check('caption count', byRole(flat, 'caption').length, 2);
    check('columnheader names', names(flat, 'columnheader'), ['ColH', 'PlainHead']);
    check('rowheader names', names(flat, 'rowheader'), ['RowH', 'PlainBodyTH']);
    check('cell names', names(flat, 'cell'), ['Cell1', 'Cell2', 'X']);
    await page.close();
  }

  {
    const page = await browser.newPage();
    await page.setContent(`<!doctype html><html><body>
      <div role="tablist" aria-label="Tabs"><div role="tab" aria-selected="true">Tab One</div><div role="tab" aria-selected="false">Tab Two</div></div>
      <div role="tabpanel" aria-label="Panel1"><p>Panel text</p></div>
      <div role="menu" aria-label="M"><div role="menuitem">Menu Item1</div><div role="menuitemcheckbox" aria-checked="true">Mic</div><div role="menuitemradio" aria-checked="false">Mir</div></div>
      <div role="menubar"><div role="menuitem">BarItem</div></div>
      <div role="dialog" aria-label="Dlg"><p>Dialog text</p></div>
      <div role="alert">Alert text</div>
      <div role="tree" aria-label="Tree"><div role="treeitem" aria-expanded="true" aria-selected="true">TreeItem1</div></div>
    </body></html>`);
    await page.waitForTimeout(30);
    const flat = await axOf(page);
    check('tablist name', names(flat, 'tablist'), ['Tabs']);
    check('tablist orientation', first(flat, 'tablist', 'Tabs').props.orientation, 'horizontal');
    check('tab selected props', byRole(flat, 'tab').map((n) => n.props.selected), [true, false]);
    check('tabpanel names', names(flat, 'tabpanel'), ['Panel1']);
    check('menu names', names(flat, 'menu'), ['M']);
    check('menuitem names', names(flat, 'menuitem'), ['Menu Item1', 'BarItem']);
    check('menuitemcheckbox checked', first(flat, 'menuitemcheckbox', 'Mic').props.checked, 'true');
    check('menuitemradio checked', first(flat, 'menuitemradio', 'Mir').props.checked, 'false');
    check('menubar count', byRole(flat, 'menubar').length, 1);
    check('dialog names', names(flat, 'dialog'), ['Dlg']);
    check('dialog modal', first(flat, 'dialog', 'Dlg').props.modal, false);
    check('alert names (content is not the name)', names(flat, 'alert'), ['']);
    check('tree names', names(flat, 'tree'), ['Tree']);
    const ti = first(flat, 'treeitem', 'TreeItem1');
    check('treeitem level/expanded/selected', [ti.props.level, ti.props.expanded, ti.props.selected], [1, true, true]);
    await page.close();
  }

  {
    const page = await browser.newPage();
    await page.setContent(`<!doctype html><html><body>
      <div role="slider" aria-label="Sl" aria-valuemin="0" aria-valuemax="100" aria-valuenow="30"></div>
      <div role="spinbutton" aria-label="Spin" aria-valuemin="1" aria-valuemax="5" aria-valuenow="2"></div>
      <div role="searchbox" aria-label="SB">typed</div>
      <div role="progressbar" aria-label="PB" aria-valuemin="0" aria-valuemax="50" aria-valuenow="25"></div>
      <div role="meter" aria-label="Mt" aria-valuemin="0" aria-valuemax="10" aria-valuenow="4"></div>
      <div role="checkbox" aria-checked="mixed">Authored CB text</div>
      <div role="switch" aria-checked="false">Authored Switch text</div>
    </body></html>`);
    await page.waitForTimeout(30);
    const flat = await axOf(page);
    const slider = first(flat, 'slider', 'Sl');
    check('authored slider value/min/max', [slider.value, slider.props.valuemin, slider.props.valuemax], [30, 0, 100]);
    const spin = first(flat, 'spinbutton', 'Spin');
    check('authored spinbutton value/min/max', [spin.value, spin.props.valuemin, spin.props.valuemax], [2, 1, 5]);
    const sb = first(flat, 'searchbox', 'SB');
    check('authored searchbox value', sb.value, 'typed');
    const pb = first(flat, 'progressbar', 'PB');
    check('authored progressbar value/min/max', [pb.value, pb.props.valuemin, pb.props.valuemax], [25, 0, 50]);
    const mt = first(flat, 'meter', 'Mt');
    check('authored meter value/min/max', [mt.value, mt.props.valuemin, mt.props.valuemax], [4, 0, 10]);
    check('authored checkbox checked mixed', first(flat, 'checkbox', 'Authored CB text').props.checked, 'mixed');
    check('authored switch checked false', first(flat, 'switch', 'Authored Switch text').props.checked, 'false');
    await page.close();
  }

  {
    const page = await browser.newPage();
    await page.setContent(`<!doctype html><html><body>
      <input type="checkbox" aria-label="CB unchecked">
      <input type="checkbox" checked aria-label="CB checked">
      <input type="checkbox" id="cbmix" aria-label="CB mixed">
      <input type="radio" name="r" aria-label="R1">
      <input type="radio" name="r" checked aria-label="R2 checked">
      <input type="range" min="10" max="100" value="42" aria-label="Range1">
      <input type="range" aria-label="Range default">
      <input type="range" min="10" max="20" value="99" aria-label="ClampR">
      <input type="number" min="1" max="9" value="3" aria-label="Num">
      <input type="number" value="5" aria-label="NumDef">
      <input type="search" value="qq" aria-label="SearchInput">
      <input type="file" aria-label="FileInput">
      <input type="file">
      <input type="date" value="2026-01-02" aria-label="DateInput">
      <input type="time" value="13:45" aria-label="TimeInput">
      <input type="month" value="2026-03" aria-label="MonthInput">
      <input type="color" value="#ff0000" aria-label="ColorInput">
      <input type="color" aria-label="Color default">
      <script>document.getElementById('cbmix').indeterminate = true;</script>
    </body></html>`);
    await page.waitForTimeout(30);
    const flat = await axOf(page);
    check('checkbox checked props', byRole(flat, 'checkbox').map((n) => n.props.checked), ['false', 'true', 'mixed']);
    check('radio checked props', byRole(flat, 'radio').map((n) => n.props.checked), ['false', 'true']);
    const r1 = first(flat, 'slider', 'Range1');
    check('range value/min/max/text', [r1.value, r1.props.valuemin, r1.props.valuemax, r1.props.valuetext], [42, 10, 100, '42']);
    check('default range value', first(flat, 'slider', 'Range default').value, 50);
    check('clamped range value', first(flat, 'slider', 'ClampR').value, 20);
    const num = first(flat, 'spinbutton', 'Num');
    check('number value/min/max/text', [num.value, num.props.valuemin, num.props.valuemax, num.props.valuetext], [3, 1, 9, '3']);
    const numDef = first(flat, 'spinbutton', 'NumDef');
    check('default number valuemin/valuemax', [numDef.props.valuemin, numDef.props.valuemax], [0, 0]);
    check('search input is searchbox', first(flat, 'searchbox', 'SearchInput').value, 'qq');
    const files = byRole(flat, 'button').filter((n) => n.value === 'No file chosen');
    check('file input button names/values', files.map((n) => [n.name, n.value]), [['FileInput', 'No file chosen'], ['Choose File', 'No file chosen']]);
    check('date input', (() => { const n = first(flat, 'Date', 'DateInput'); return n && [n.value]; })(), ['2026-01-02']);
    check('time input', (() => { const n = first(flat, 'InputTime', 'TimeInput'); return n && [n.value]; })(), ['13:45']);
    check('month input is DateTime', (() => { const n = first(flat, 'DateTime', 'MonthInput'); return n && [n.value]; })(), ['2026-03']);
    check('color input', (() => { const n = first(flat, 'ColorWell', 'ColorInput'); return n && [n.value]; })(), ['#ff0000']);
    check('default color value', (() => { const n = first(flat, 'ColorWell', 'Color default'); return n && [n.value]; })(), ['#000000']);
    await page.close();
  }

  await browser.close();
  const failed = checks.filter((x) => !x.ok);
  failed.forEach((x) => console.log(`\nFAILED ${x.label}: got ${JSON.stringify(x.got)} want ${JSON.stringify(x.want)}`));
  console.log(`\n${checks.length} checks, ${failed.length} failed`);
  console.log(failed.length ? '\nAX ROLE ORACLE FAILED' : '\nAX ROLE ORACLE OK');
  process.exit(failed.length ? 1 : 0);
})().catch((e) => { console.error(e); process.exit(1); });
