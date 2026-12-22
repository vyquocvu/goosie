// SPDX-License-Identifier: 0BSD
// SPDX-FileCopyrightText: 2026 Hajime Hoshi

//go:build ignore

// This program generates the tables of package cldr from a CLDR release. Run it with go generate.
//
// It reads the JSON data of the release (cldr-json, as published on npm) and the XML data
// for collation, regular variant codes, and number symbols missing from the root locale.
package main

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/flate"
	"compress/gzip"
	"crypto/sha256"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"go/format"
	"io"
	"log"
	"maps"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/hajimehoshi/ekuma/internal/unicode/cldrgen"
	"github.com/hajimehoshi/ekuma/internal/unicode/datafile"
)

const (
	jsonVersion = "49.0.0"
	xmlVersion  = "49"
	xmlURL      = "https://unicode.org/Public/cldr/" + xmlVersion + "/cldr-common-" + xmlVersion + ".zip"
	xmlSHA256   = "78403d8d6fb1fed6e208bf9001bf5be00bb5abfd9f8110dae062bf49309d6a89"
)

var npmChecksums = map[string]string{
	"cldr-core":              "085b1c7d83f00692505c79d575c21eea89534466eb3e70b455688851a45c87bc",
	"cldr-bcp47":             "604927d276394a03d9907709bfd454460e270ba297e4b3d35939726e60ec80ab",
	"cldr-numbers-full":      "753da9481ac5c0d0566a23ab89c3945d7e4cb1dae6f6d5a87c0329a8640e7593",
	"cldr-units-full":        "682630b8d892ed5d7aacc072d56b4f7828a6ed919741f4d0bbac2396c39eef07",
	"cldr-dates-full":        "3e194fae3317cfceb1548a223f849407d4f97c827015c1280ddd981eca4214a6",
	"cldr-localenames-full":  "d00bafb534848f142b3645d6046be81a1094fb00e809cd2c519f5e031198ba11",
	"cldr-misc-full":         "d0129e972402b1d6b32ab44c82c5a058c3f721bf61bf07b2b652c9444eba8821",
	"cldr-cal-buddhist-full": "73afac1433ceeb40de6b6163ad69c08de0c9a0c95c9bcd2f8ccbdc9ad455bfe5",
	"cldr-cal-chinese-full":  "6456fd29b64d12087bfcffc7aa5d7620f27f8b994e4fd9d4e7ad416ee70667bb",
	"cldr-cal-coptic-full":   "78ae07ddbdde3a7bf74dce9732239aa5d22db5181bf64716e31bf758d2f8753e",
	"cldr-cal-dangi-full":    "ca71dbc99d6c4f8e31917f5c5304bb7cb58d617f1eaccc4ebac755e1989d9af3",
	"cldr-cal-ethiopic-full": "60666db38b168d5a413bf7f9ebc2e5e156ad5d867dd773e358a6427c0ebfac6c",
	"cldr-cal-hebrew-full":   "32bbfceff4427d73fe680f1c298aa6594dfa93eb111546390ec2588d10488f8f",
	"cldr-cal-indian-full":   "0ba0bdbbbe4c51a699386774e650f06d2ca088218a3e0fdff453637c30e0d3c6",
	"cldr-cal-islamic-full":  "bcbf62dd904cfbd361924dd81de69a1a9aa39a7ac16a9eee3c3160ec5ad46aa2",
	"cldr-cal-japanese-full": "13170348d29f14056c50734500a63147aa8c3b6fd5cc37d1138f819f5a064f9a",
	"cldr-cal-persian-full":  "b4720cd56dda4a6891c167a3ffefd4a8450610389dea714f6583d73ab7c7f890",
	"cldr-cal-roc-full":      "21615a5aa7175f4b9bcbf7e92df70a02bc68c75d78602419ddb693452c900a7e",
}

func get(url, wantSHA256 string) []byte {
	b, err := datafile.ReadURL(url, wantSHA256)
	if err != nil {
		log.Fatal(err)
	}
	return b
}

// npmPackage returns the files of the cldr-json package name by their paths in the package.
func npmPackage(name string) map[string][]byte {
	want, ok := npmChecksums[name]
	if !ok {
		log.Fatalf("no SHA-256 checksum for %s", name)
	}
	url := "https://registry.npmjs.org/" + name + "/-/" + name + "-" + jsonVersion + ".tgz"
	gz, err := gzip.NewReader(bytes.NewReader(get(url, want)))
	if err != nil {
		log.Fatal(err)
	}
	tr := tar.NewReader(gz)
	files := map[string][]byte{}
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			log.Fatal(err)
		}
		if !strings.HasSuffix(h.Name, ".json") && h.Name != "package/LICENSE" {
			continue
		}
		b, err := io.ReadAll(tr)
		if err != nil {
			log.Fatal(err)
		}
		files[strings.TrimPrefix(h.Name, "package/")] = b
	}
	return files
}

// xmlZip is the XML release, fetched when it is first needed.
var xmlZip []byte

// xmlFiles returns the files of the XML release under the directory dir by their base names.
func xmlFiles(dir string) map[string][]byte {
	if xmlZip == nil {
		xmlZip = get(xmlURL, xmlSHA256)
	}
	b := xmlZip
	zr, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		log.Fatal(err)
	}
	files := map[string][]byte{}
	for _, f := range zr.File {
		if path.Dir(f.Name) != dir || !strings.HasSuffix(f.Name, ".xml") {
			continue
		}
		r, err := f.Open()
		if err != nil {
			log.Fatal(err)
		}
		data, err := io.ReadAll(r)
		r.Close()
		if err != nil {
			log.Fatal(err)
		}
		files[path.Base(f.Name)] = data
	}
	if len(files) == 0 {
		log.Fatalf("%s has no files in %s", xmlURL, dir)
	}
	return files
}

// decode decodes the JSON file name of files and returns the value at the path of keys.
func decode(files map[string][]byte, name string, keys ...string) any {
	b, ok := files[name]
	if !ok {
		log.Fatalf("%s is missing", name)
	}
	var v any
	if err := json.Unmarshal(b, &v); err != nil {
		log.Fatalf("%s: %v", name, err)
	}
	for _, k := range keys {
		m, ok := v.(map[string]any)
		if !ok {
			log.Fatalf("%s: %s is not an object", name, k)
		}
		if v, ok = m[k]; !ok {
			log.Fatalf("%s: %s is missing", name, k)
		}
	}
	return v
}

func object(v any) map[string]any {
	m, ok := v.(map[string]any)
	if !ok {
		log.Fatalf("%v is not an object", v)
	}
	return m
}

func str(v any) string {
	s, ok := v.(string)
	if !ok {
		log.Fatalf("%v is not a string", v)
	}
	return s
}

func strs(v any) []string {
	a, ok := v.([]any)
	if !ok {
		log.Fatalf("%v is not an array", v)
	}
	var out []string
	for _, e := range a {
		out = append(out, str(e))
	}
	return out
}

// file is a generated Go file.
type file struct {
	name string
	b    bytes.Buffer
	// embed reports whether the file embeds files.
	embed bool
}

// copyright is the copyright notice of the CLDR data, such as "2001–2026 Unicode, Inc.".
var copyright string

func newFile(name, source string) *file {
	f := &file{name: name}
	fmt.Fprintf(&f.b, "// SPDX-License-Identifier: Unicode-3.0\n// SPDX-FileCopyrightText: %s\n\n", copyright)
	fmt.Fprintf(&f.b, "// Code generated by gen.go from %s. DO NOT EDIT.\n\n", source)
	f.b.WriteString("package cldr\n")
	return f
}

// strings writes the sorted list ss as the stringTable variable name.
func (f *file) strings(doc, name string, ss []string) {
	ss = slices.Clone(ss)
	slices.Sort(ss)
	if len(slices.Compact(slices.Clone(ss))) != len(ss) {
		log.Fatalf("%s has duplicates", name)
	}
	fmt.Fprintf(&f.b, "\n// %s %s\nvar %s = %s\n", name, doc, name, stringsLiteral(ss))
}

// mapping writes m as the Map variable name.
func (f *file) mapping(doc, name string, m map[string]string) {
	keys := slices.Sorted(maps.Keys(m))
	var values []string
	for _, k := range keys {
		values = append(values, m[k])
	}
	fmt.Fprintf(&f.b, "\n// %s %s\nvar %s = Map{\n\tkeys: %s,\n\tvalues: %s,\n}\n", name, doc, name, stringsLiteral(keys), stringsLiteral(values))
}

func stringsLiteral(ss []string) string {
	var data strings.Builder
	var ends []string
	for _, s := range ss {
		data.WriteString(s)
		ends = append(ends, strconv.Itoa(data.Len()))
	}
	var b strings.Builder
	b.WriteString("stringTable{\n\t\tdata: ")
	// Split the data into lines so that the source stays readable.
	d := data.String()
	if d == "" {
		b.WriteString(`""`)
	}
	for len(d) > 0 {
		n := min(len(d), 96)
		for n < len(d) && !isBoundary(d, n) {
			n++
		}
		if b.Len() > len("stringTable{\n\t\tdata: ") {
			b.WriteString(" +\n\t\t\t")
		}
		b.WriteString(strconv.Quote(d[:n]))
		d = d[n:]
	}
	b.WriteString(",\n\t\tends: []uint32{")
	for i, e := range ends {
		if i%16 == 0 {
			b.WriteString("\n\t\t\t")
		} else {
			b.WriteString(" ")
		}
		b.WriteString(e + ",")
	}
	b.WriteString("\n\t\t},\n\t}")
	return b.String()
}

// isBoundary reports whether i is at the start of a UTF-8 sequence in s.
func isBoundary(s string, i int) bool {
	return s[i]&0xc0 != 0x80
}

// recordTable is a table that [file.records] writes.
type recordTable struct {
	name string
	// sum is the SHA-256 checksum of the keys and the values of the table.
	sum string
}

// recordTables are the tables that [file.records] writes, in the order in which it writes them.
var recordTables []recordTable

// maxDictSize is the maximum size of a preset dictionary of DEFLATE.
const maxDictSize = 32 << 10

// plainRecords are the locales whose records a table of [file.records] holds uncompressed.
// Their records are also the preset dictionary of the compressed blocks.
var plainRecords = []string{"en", "und"}

// language returns the language subtag of the locale l.
func language(l string) string {
	lang, _, _ := strings.Cut(l, "-")
	return lang
}

// records writes m, a map of locales to their records, as the Map variable name, with the
// records compressed in a binary file next to f. The records of a language are in one
// compressed block, except those of [plainRecords].
func (f *file) records(doc, name string, m map[string]string) {
	keys := slices.Sorted(maps.Keys(m))
	h := sha256.New()
	for _, k := range keys {
		if m[k] == "" {
			log.Fatalf("%s: %s has an empty record", name, k)
		}
		fmt.Fprintf(h, "%s\x00%s\x00", k, m[k])
	}
	recordTables = append(recordTables, recordTable{
		name: name,
		sum:  fmt.Sprintf("%x", h.Sum(nil)),
	})

	values := make([]string, len(keys))
	var dict string
	for i, k := range keys {
		if slices.Contains(plainRecords, k) {
			values[i] = m[k]
			dict += m[k]
		}
	}
	dict = dict[max(0, len(dict)-maxDictSize):]

	var data bytes.Buffer
	var firstKeys, dataEnds []string
	valueEnds := make([]string, len(keys))
	for start := 0; start < len(keys); {
		end := start + 1
		for end < len(keys) && language(keys[end]) == language(keys[start]) {
			end++
		}
		var block strings.Builder
		for i := start; i < end; i++ {
			if values[i] == "" {
				block.WriteString(m[keys[i]])
			}
			valueEnds[i] = strconv.Itoa(block.Len())
		}
		if block.Len() > 0 {
			w, err := flate.NewWriterDict(&data, flate.BestCompression, []byte(dict))
			if err != nil {
				log.Fatal(err)
			}
			if _, err := w.Write([]byte(block.String())); err != nil {
				log.Fatal(err)
			}
			if err := w.Close(); err != nil {
				log.Fatal(err)
			}
			firstKeys = append(firstKeys, strconv.Itoa(start))
			dataEnds = append(dataEnds, strconv.Itoa(data.Len()))
		}
		start = end
	}

	bin := strings.ToLower(name) + ".deflate"
	if len(firstKeys) == 0 {
		if err := os.Remove(bin); err != nil && !os.IsNotExist(err) {
			log.Fatal(err)
		}
		fmt.Fprintf(&f.b, "\n// %s %s\nvar %s = Map{\n\tkeys: %s,\n\tvalues: %s,\n}\n", name, doc, name, stringsLiteral(keys), stringsLiteral(values))
		return
	}
	if err := os.WriteFile(bin, data.Bytes(), 0o644); err != nil {
		log.Fatal(err)
	}
	dataName := strings.ToLower(name[:1]) + name[1:] + "Blocks"
	f.embed = true
	fmt.Fprintf(&f.b, "\n//go:embed %s\nvar %s string\n", bin, dataName)
	fmt.Fprintf(&f.b, "\n// %s %s\nvar %s = Map{\n\tkeys: %s,\n\tvalues: %s,\n", name, doc, name, stringsLiteral(keys), stringsLiteral(values))
	fmt.Fprintf(&f.b, "\tblocks: &blocks{\n\t\tdata: %s,\n\t\tfirstKeys: %s,\n\t\tdataEnds: %s,\n\t\tvalueEnds: %s,\n\t\tinflated: make([]inflatedBlock, %d),\n\t},\n}\n",
		dataName, uint32sLiteral(firstKeys), uint32sLiteral(dataEnds), uint32sLiteral(valueEnds), len(firstKeys))
}

func uint32sLiteral(ns []string) string {
	var b strings.Builder
	b.WriteString("[]uint32{")
	for i, n := range ns {
		if i%16 == 0 {
			b.WriteString("\n\t\t\t")
		} else {
			b.WriteString(" ")
		}
		b.WriteString(n + ",")
	}
	b.WriteString("\n\t\t}")
	return b.String()
}

// writeRecordSums writes the checksums of [recordTables] to a test file.
func writeRecordSums() {
	f := &file{name: "recordsums_test.go"}
	fmt.Fprintf(&f.b, "// SPDX-License-Identifier: Unicode-3.0\n// SPDX-FileCopyrightText: %s\n\n", copyright)
	f.b.WriteString("// Code generated by gen.go. DO NOT EDIT.\n\npackage cldr_test\n\nimport \"github.com/hajimehoshi/ekuma/internal/unicode/cldr\"\n\n")
	f.b.WriteString("// recordSums holds the SHA-256 checksums of the keys and the values of the tables of\n// records, each key and value followed by a zero byte.\nvar recordSums = []struct {\n\tname string\n\tm    cldr.Map\n\tsum  string\n}{\n")
	for _, t := range recordTables {
		fmt.Fprintf(&f.b, "\t{\n\t\tname: %q,\n\t\tm:    cldr.%s,\n\t\tsum:  %q,\n\t},\n", t.name, t.name, t.sum)
	}
	f.b.WriteString("}\n")
	f.write()
}

func (f *file) write() {
	if f.embed {
		f.b = *bytes.NewBufferString(strings.Replace(f.b.String(), "package cldr\n", "package cldr\n\nimport _ \"embed\"\n", 1))
	}
	src, err := format.Source(f.b.Bytes())
	if err != nil {
		log.Fatalf("%s: %v", f.name, err)
	}
	if err := os.WriteFile(f.name, src, 0o644); err != nil {
		log.Fatal(err)
	}
}

// keyword holds the BCP 47 data of a Unicode extension or transformed extension key.
type keyword struct {
	// values are the names of the values.
	values []string
	// aliases maps the aliases of values that are valid values to their names, which is how
	// a Unicode locale identifier is canonicalized.
	aliases map[string]string
	// names maps legacy and deprecated names in CLDR data to their preferred BCP 47 values.
	names map[string]string
}

// isType reports whether s matches the type production of a Unicode locale identifier.
func isType(s string) bool {
	for t := range strings.SplitSeq(s, "-") {
		if len(t) < 3 || len(t) > 8 {
			return false
		}
		for _, c := range []byte(t) {
			if !('a' <= c && c <= 'z' || '0' <= c && c <= '9') {
				return false
			}
		}
	}
	return true
}

func keywords(files map[string][]byte) map[string]*keyword {
	kws := map[string]*keyword{}
	for name := range files {
		if !strings.HasPrefix(name, "bcp47/") {
			continue
		}
		for _, ext := range object(decode(files, name, "keyword")) {
			for key, v := range object(ext) {
				kw := kws[key]
				if kw == nil {
					kw = &keyword{
						aliases: map[string]string{},
						names:   map[string]string{},
					}
					kws[key] = kw
				}
				for value, d := range object(v) {
					if strings.HasPrefix(value, "_") {
						continue
					}
					kw.values = append(kw.values, value)
					d := object(d)
					preferred := value
					if p, ok := d["_preferred"]; ok {
						preferred = str(p)
						kw.names[value] = preferred
						kw.aliases[value] = preferred
					}
					a, ok := d["_alias"]
					if !ok {
						continue
					}
					for alias := range strings.FieldsSeq(str(a)) {
						kw.names[alias] = preferred
						alias = strings.ToLower(alias)
						if preferred == value && alias != value && isType(alias) {
							kw.aliases[alias] = value
						}
					}
				}
			}
		}
	}
	// A preferred value that is an alias of another value resolves to that value.
	for _, kw := range kws {
		for alias, value := range kw.aliases {
			if v, ok := kw.aliases[value]; ok {
				kw.aliases[alias] = v
			}
		}
	}
	return kws
}

// writeLanguageMatches writes the CLDR data for best-fit matching.
func writeLanguageMatches(core map[string][]byte, source string) {
	type match struct {
		language string
		distance int
	}
	matches := map[string][]match{}
	written := object(decode(core, "supplemental/languageMatching.json", "supplemental", "languageMatching", "written-new"))
	rules := written["languageMatch"].([]any)
	for _, r := range rules {
		rule := object(r)
		desired, supported := str(rule["_desired"]), str(rule["_supported"])
		distance := int(rule["_distance"].(float64))
		if desired == "*" || strings.Contains(desired, "-") {
			continue
		}
		matches[desired] = append(matches[desired], match{
			language: supported,
			distance: distance,
		})
		if rule["_oneway"] != true {
			matches[supported] = append(matches[supported], match{
				language: desired,
				distance: distance,
			})
		}
	}
	related := map[string]string{}
	for lang, ms := range matches {
		slices.SortStableFunc(ms, func(a, b match) int { return a.distance - b.distance })
		var record strings.Builder
		for _, m := range ms {
			fmt.Fprintf(&record, "\x1e%s\x1f%d", m.language, m.distance)
		}
		related[lang] = record.String()
	}
	f := newFile("languagematching.go", source)
	f.mapping("maps languages to records of related languages and their distances in ascending distance order.", "languageMatches", related)
	f.strings("are the representative locales for language matching.", "ParadigmLocales", strs(object(written["paradigmLocales"])["_locales"]))
	containment := object(decode(core, "supplemental/territoryContainment.json", "supplemental", "territoryContainment"))
	writeScriptDistances(f, rules)
	writeRegionDistances(f, rules, object(written["matchVariables"]), containment)
	f.write()
}

// writeScriptDistances writes same-language script rules and the unmatched-script distance.
func writeScriptDistances(f *file, rules []any) {
	var entries []string
	for _, r := range rules {
		rule := object(r)
		lang, desired, ok := strings.Cut(str(rule["_desired"]), "-")
		if !ok || strings.Contains(desired, "-") {
			continue
		}
		supportedLang, supported, _ := strings.Cut(str(rule["_supported"]), "-")
		if lang != supportedLang {
			continue
		}
		distance := int(rule["_distance"].(float64))
		if lang == "*" && desired == "*" && supported == "*" {
			fmt.Fprintf(&f.b, "\n// DefaultScriptDistance is the CLDR distance between unrelated scripts.\nconst DefaultScriptDistance = %d\n", distance)
			continue
		}
		entry := func(a, b string) string {
			return fmt.Sprintf("{%q, %q, %q}: %d,\n", lang, a, b, distance)
		}
		entries = append(entries, entry(desired, supported))
		if rule["_oneway"] != true && desired != supported {
			entries = append(entries, entry(supported, desired))
		}
	}
	fmt.Fprintf(&f.b, "\nvar scriptDistances = map[[3]string]int{\n%s}\n", strings.Join(entries, ""))
}

// regionLeaves returns the territories contained in each geographical region,
// including groupings such as Latin America and the Caribbean (419).
func regionLeaves(containment map[string]any) map[string][]string {
	leaves := map[string][]string{}
	var expand func(string) []string
	expand = func(region string) []string {
		if ls, ok := leaves[region]; ok {
			return ls
		}
		if group, ok := containment[region]; ok {
			for _, child := range strs(object(group)["_contains"]) {
				leaves[region] = append(leaves[region], expand(child)...)
			}
		} else {
			leaves[region] = []string{region}
		}
		return leaves[region]
	}
	for region := range containment {
		if !strings.Contains(region, "-") {
			expand(region)
		}
	}
	return leaves
}

func writeRegionSets(f *file, variables, containment map[string]any) map[string]string {
	leaves := regionLeaves(containment)
	sets := map[string]string{"*": "anyRegion"}
	f.b.WriteString("\nvar anyRegion = regionSet{\nexclude: true,\n}\n")
	for _, variable := range slices.Sorted(maps.Keys(variables)) {
		members := map[string]bool{}
		for root := range strings.SplitSeq(str(object(variables[variable])["_value"]), "+") {
			territories, ok := leaves[root]
			if !ok {
				log.Fatalf("%s: unknown territory %q", variable, root)
			}
			for _, member := range territories {
				members[member] = true
			}
		}
		// A macroregion can match a positive or negative variable only if
		// all its territories match. Mixed regions belong to neither set.
		var contained, overlapping []string
		for region, ls := range leaves {
			var count int
			for _, leaf := range ls {
				if members[leaf] {
					count++
				}
			}
			if count == len(ls) {
				contained = append(contained, region)
			}
			if count > 0 {
				overlapping = append(overlapping, region)
			}
		}
		slices.Sort(contained)
		slices.Sort(overlapping)
		name := strings.TrimPrefix(variable, "$")
		suffix := strings.ToUpper(name[:1]) + name[1:]
		sets[variable] = "in" + suffix
		sets["$!"+name] = "outside" + suffix
		fmt.Fprintf(&f.b, "\nvar in%s = regionSet{\nregions: %s,\n}\n", suffix, stringsLiteral(contained))
		fmt.Fprintf(&f.b, "\nvar outside%s = regionSet{\nregions: %s,\nexclude: true,\n}\n", suffix, stringsLiteral(overlapping))
	}
	return sets
}

// writeRegionDistances preserves CLDR rule order within each language and script.
func writeRegionDistances(f *file, rules []any, variables, containment map[string]any) {
	sets := writeRegionSets(f, variables, containment)
	byLanguage := map[string][]string{}
	for _, r := range rules {
		rule := object(r)
		want := strings.Split(str(rule["_desired"]), "-")
		have := strings.Split(str(rule["_supported"]), "-")
		if len(want) != 3 {
			continue
		}
		if len(have) != 3 || want[0] != have[0] || want[1] != have[1] {
			log.Fatalf("unsupported regional distance rule: %v", rule)
		}
		key := want[0]
		if want[1] != "*" {
			key += "-" + want[1]
		}
		for _, pattern := range []string{want[2], have[2]} {
			if _, ok := sets[pattern]; !ok {
				if strings.HasPrefix(pattern, "$") {
					log.Fatalf("unknown match variable %s", pattern)
				}
				sets[pattern] = "region" + pattern
				fmt.Fprintf(&f.b, "\nvar region%s = regionSet{\nregions: %s,\n}\n", pattern, stringsLiteral([]string{pattern}))
			}
		}
		entry := func(a, b string) string {
			return fmt.Sprintf("{\ndesired: %s,\nsupported: %s,\ndistance: %d,\n},\n", sets[a], sets[b], int(rule["_distance"].(float64)))
		}
		byLanguage[key] = append(byLanguage[key], entry(want[2], have[2]))
		if want[2] != have[2] && rule["_oneway"] != true {
			byLanguage[key] = append(byLanguage[key], entry(have[2], want[2]))
		}
	}
	f.b.WriteString("\nvar regionDistanceRules = map[string][]regionDistanceRule{\n")
	for _, k := range slices.Sorted(maps.Keys(byLanguage)) {
		fmt.Fprintf(&f.b, "%q: {\n%s},\n", k, strings.Join(byLanguage[k], ""))
	}
	f.b.WriteString("}\n")
}

func main() {
	core := npmPackage("cldr-core")
	bcp47 := npmPackage("cldr-bcp47")
	numbers := npmPackage("cldr-numbers-full")
	units := npmPackage("cldr-units-full")
	collation := xmlFiles("common/collation")
	jsonSource := "cldr-json " + jsonVersion

	var err error
	copyright, err = cldrgen.Copyright(core["LICENSE"], "../LICENSE", "NOTICE")
	if err != nil {
		log.Fatal(err)
	}
	kws := keywords(bcp47)

	// Available locales.
	locales := map[string]bool{}
	for _, l := range strs(decode(core, "availableLocales.json", "availableLocales", "full")) {
		locales[l] = true
	}
	for _, l := range strs(decode(core, "defaultContent.json", "defaultContent")) {
		locales[l] = true
	}
	f := newFile("availablelocales.go", jsonSource)
	f.strings("are the locales that have data, including the locales whose data is the data of their parents.", "AvailableLocales", slices.Collect(maps.Keys(locales)))
	f.write()

	// Likely subtags.
	likely := map[string]string{}
	for k, v := range object(decode(core, "supplemental/likelySubtags.json", "supplemental", "likelySubtags")) {
		likely[k] = str(v)
	}
	f = newFile("likelysubtags.go", jsonSource)
	f.mapping("maps a language tag to its likely subtags.", "LikelySubtags", likely)
	f.write()

	writeLanguageMatches(core, jsonSource)

	// Aliases.
	f = newFile("aliases.go", jsonSource)
	aliases := object(decode(core, "supplemental/aliases.json", "supplemental", "metadata", "alias"))
	for _, a := range []struct {
		name, key, doc string
	}{
		{"LanguageAliases", "languageAlias", "maps language aliases, which may include other subtags, to their replacements."},
		{"ScriptAliases", "scriptAlias", "maps script aliases to their replacements."},
		{"TerritoryAliases", "territoryAlias", "maps region aliases to their replacements, separated by spaces."},
		{"VariantAliases", "variantAlias", "maps variant aliases to their replacements."},
		{"SubdivisionAliases", "subdivisionAlias", "maps subdivision aliases to their replacements, separated by spaces."},
	} {
		m := map[string]string{}
		for k, v := range object(aliases[a.key]) {
			m[k] = str(object(v)["_replacement"])
		}
		f.mapping(a.doc, a.name, m)
	}
	f.write()

	// Parent locales.
	var parents map[string]string
	f = newFile("parentlocales.go", jsonSource)
	parentData := object(decode(core, "supplemental/parentLocales.json", "supplemental", "parentLocales"))
	for _, p := range []struct {
		name, key, doc string
	}{
		{"ParentLocales", "parentLocale", "maps locales to their parents where the parent is not the truncated locale."},
		{"CollationParentLocales", "collations", "maps locales to their parents for collation, where the parent differs from that of ParentLocales."},
	} {
		m := map[string]string{}
		for k, v := range object(parentData[p.key]) {
			v := str(v)
			if v == "root" {
				v = "und"
			}
			m[k] = v
		}
		f.mapping(p.doc, p.name, m)
		if p.name == "ParentLocales" {
			parents = m
		}
	}
	f.write()

	// Unicode extension values.
	keyAliases := map[string]string{}
	for key, kw := range kws {
		for alias, value := range kw.aliases {
			keyAliases[key+"-"+alias] = value
		}
	}
	f = newFile("bcp47.go", jsonSource)
	f.mapping(`maps a key and an alias of one of its values, joined by "-", to the value.`, "KeywordAliases", keyAliases)
	var collationTypes []string
	for _, v := range kws["co"].values {
		if v != "standard" && v != "search" {
			collationTypes = append(collationTypes, v)
		}
	}
	f.write()

	// Calendar preferences.
	cals := map[string]string{}
	for region, v := range object(decode(core, "supplemental/calendarPreferenceData.json", "supplemental", "calendarPreferenceData")) {
		var names []string
		for _, c := range strs(v) {
			if a, ok := kws["ca"].names[c]; ok {
				c = a
			}
			names = append(names, c)
		}
		cals[region] = strings.Join(names, " ")
	}
	f = newFile("calendarpreferencedata.go", jsonSource)
	f.mapping("maps regions to their calendars, most preferred first and separated by spaces.", "CalendarPreferences", cals)
	f.write()

	// Week data.
	f = newFile("weekdata.go", jsonSource)
	week := object(decode(core, "supplemental/weekData.json", "supplemental", "weekData"))
	for _, w := range []struct {
		name, key, doc string
	}{
		{"FirstDays", "firstDay", "maps regions to the first days of their weeks."},
		{"MinDays", "minDays", "maps regions to the minimum number of days in the first week of the year."},
		{"WeekendStarts", "weekendStart", "maps regions to the first days of their weekends."},
		{"WeekendEnds", "weekendEnd", "maps regions to the last days of their weekends."},
	} {
		m := map[string]string{}
		for k, v := range object(week[w.key]) {
			if strings.Contains(k, "-") {
				// A variant such as "GB-alt-variant".
				continue
			}
			m[k] = str(v)
		}
		f.mapping(w.doc, w.name, m)
	}
	f.write()

	// Time data.
	hours := map[string]string{}
	allowed := map[string]string{}
	for k, v := range object(decode(core, "supplemental/timeData.json", "supplemental", "timeData")) {
		k = strings.ReplaceAll(k, "_", "-")
		hours[k] = str(object(v)["_preferred"])
		allowed[k] = str(object(v)["_allowed"])
	}
	f = newFile("timedata.go", jsonSource)
	f.mapping(`maps regions, or languages and regions, to their preferred hour symbols in date patterns ("h", "H", "K" or "k").`, "PreferredHours", hours)
	f.mapping(`maps regions, or languages and regions, to the hour symbols that their date patterns may use, most preferred first and separated by spaces. A symbol may be followed by "b" or "B" for the day period that goes with it.`, "AllowedHours", allowed)
	f.write()

	// Numbering systems.
	digits := map[string]string{}
	for name, v := range object(decode(core, "supplemental/numberingSystems.json", "supplemental", "numberingSystems")) {
		v := object(v)
		if str(v["_type"]) == "numeric" {
			digits[name] = str(v["_digits"])
		}
	}
	defaults := map[string]string{}
	numberTree := newLocaleTree(likely, parents)
	for l := range locales {
		// A locale without its own numbers, such as a default content locale, inherits the
		// numbering system of its nearest ancestor that has them.
		src := l
		for {
			if _, ok := numbers["main/"+src+"/numbers.json"]; ok {
				break
			}
			p, ok := numberTree.parent(src)
			if !ok {
				break
			}
			src = p
		}
		name := "main/" + src + "/numbers.json"
		if _, ok := numbers[name]; !ok {
			continue
		}
		nu := str(decode(numbers, name, "main", src, "numbers", "defaultNumberingSystem"))
		if _, ok := digits[nu]; !ok {
			log.Fatalf("%s: the numbering system %s has no digits", l, nu)
		}
		if nu != "latn" {
			defaults[l] = nu
		}
	}
	f = newFile("numberingsystems.go", jsonSource)
	f.mapping("maps the numbering systems that have digits to their digits from zero to nine.", "NumberingSystemDigits", digits)
	f.mapping(`maps available locales to their default numbering systems, which are "latn" for the locales that it does not have.`, "DefaultNumberingSystems", defaults)
	f.write()

	// Currencies.
	var currencies []string
	for code := range object(decode(numbers, "main/en/currencies.json", "main", "en", "numbers", "currencies")) {
		currencies = append(currencies, code)
	}
	fractions := map[string]string{}
	for code, v := range object(decode(core, "supplemental/currencyData.json", "supplemental", "currencyData", "fractions")) {
		v := object(v)
		field := func(k, def string) string {
			if s, ok := v[k]; ok {
				return str(s)
			}
			return def
		}
		d, r := field("_digits", "2"), field("_rounding", "0")
		fractions[code] = strings.Join([]string{d, r, field("_cashDigits", d), field("_cashRounding", r)}, " ")
	}
	f = newFile("currencydata.go", jsonSource)
	f.strings("are the ISO 4217 codes of the currencies that have names.", "Currencies", currencies)
	f.mapping(`maps currency codes to their digits, rounding increments, cash digits and cash rounding increments, separated by spaces. "DEFAULT" is for the codes that it does not have.`, "CurrencyFractions", fractions)
	f.write()

	// Collations.
	colls := map[string]string{}
	coNames := kws["co"].names
	for name, data := range collation {
		tag := strings.ReplaceAll(strings.TrimSuffix(name, ".xml"), "_", "-")
		if tag == "root" {
			tag = "und"
		}
		var types []string
		d := xml.NewDecoder(bytes.NewReader(data))
		for {
			t, err := d.Token()
			if err == io.EOF {
				break
			}
			if err != nil {
				log.Fatalf("%s: %v", name, err)
			}
			e, ok := t.(xml.StartElement)
			if !ok || e.Name.Local != "collation" {
				continue
			}
			var typ string
			alt := false
			for _, a := range e.Attr {
				switch a.Name.Local {
				case "type":
					typ = a.Value
				case "alt":
					alt = true
				}
			}
			if alt || strings.HasPrefix(typ, "private-") || typ == "standard" || typ == "search" {
				continue
			}
			if a, ok := coNames[typ]; ok {
				typ = a
			}
			if !slices.Contains(collationTypes, typ) {
				// A type that no Unicode locale identifier can name.
				continue
			}
			types = append(types, typ)
		}
		if len(types) > 0 {
			slices.Sort(types)
			colls[tag] = strings.Join(slices.Compact(types), " ")
		}
	}
	f = newFile("collations.go", "the CLDR "+xmlVersion+" XML data")
	f.mapping(`maps locales to the collation types other than "standard" and "search" that they define, sorted and separated by spaces.`, "Collations", colls)
	f.write()

	// Plural rules.
	for _, p := range []struct {
		file, name, key, doc string
	}{
		{"plurals.go", "PluralRules", "plurals-type-cardinal", "maps languages to their cardinal plural rules."},
		{"ordinals.go", "OrdinalRules", "plurals-type-ordinal", "maps languages to their ordinal plural rules."},
	} {
		m := map[string]string{}
		for lang, v := range object(decode(core, "supplemental/"+strings.TrimSuffix(p.file, ".go")+".json", "supplemental", p.key)) {
			m[lang] = pluralRules(object(v))
		}
		f = newFile(p.file, jsonSource)
		f.mapping(p.doc+` A value is the categories other than "other" with their conditions, as "category:condition", separated by ";".`, p.name, m)
		f.write()
	}
	ranges := map[string]string{}
	for lang, v := range object(decode(core, "supplemental/pluralRanges.json", "supplemental", "plurals")) {
		var rs []string
		for k, r := range object(v) {
			k = strings.TrimPrefix(k, "pluralRange-start-")
			start, end, ok := strings.Cut(k, "-end-")
			if !ok {
				log.Fatalf("pluralRanges: %s", k)
			}
			rs = append(rs, start+" "+end+" "+str(r))
		}
		slices.Sort(rs)
		ranges[lang] = strings.Join(rs, ";")
	}
	f = newFile("pluralranges.go", jsonSource)
	f.mapping(`maps languages to the plural categories of ranges, as "start end result", separated by ";".`, "PluralRanges", ranges)
	f.write()

	tree := newLocaleTree(likely, parents)

	// Number symbols and patterns.
	numberData := map[string]map[string]string{}
	for name := range numbers {
		l, ok := mainLocale(name, "numbers.json")
		if !ok {
			continue
		}
		numberData[l] = numberFields(object(decode(numbers, name, "main", l, "numbers")))
	}
	mainXML := xmlFiles("common/main")
	for k, v := range rootSymbols(mainXML["root.xml"]) {
		if _, ok := numberData["und"][k]; !ok {
			numberData["und"][k] = v
		}
	}
	f = newFile("numbers.go", jsonSource)
	f.records("maps locales to their number symbols and patterns, as records in the form of [Field]. A record that a locale shares with its parent is left out.", "NumberData", tree.records(numberData))
	f.write()

	// Currency names and symbols.
	currencyData := map[string]map[string]string{}
	for name := range numbers {
		l, ok := mainLocale(name, "currencies.json")
		if !ok {
			continue
		}
		currencyData[l] = currencyFields(object(decode(numbers, name, "main", l, "numbers", "currencies")))
	}
	f = newFile("currencies.go", jsonSource)
	f.records("maps locales to the names and symbols of currencies and their own patterns and separators, as records in the form of [Field]. A record that a locale shares with its parent is left out.", "CurrencyData", tree.records(currencyData))
	f.write()

	// Unit patterns.
	unitData := map[string]map[string]string{}
	for name := range units {
		l, ok := mainLocale(name, "units.json")
		if !ok {
			continue
		}
		unitData[l] = unitFields(object(decode(units, name, "main", l, "units")))
	}
	f = newFile("units.go", "cldr-json "+jsonVersion+" (cldr-units-full)")
	f.records("maps locales to the patterns of the units of ECMA-402 and of numeric durations, as records in the form of [Field]. A record that a locale shares with its parent is left out.", "UnitData", tree.records(unitData))
	f.write()

	// Calendars. Every calendar has a table of its own with the same fields. The tables of the
	// calendars other than gregorian and generic hold only what differs from the tables that
	// they fall back to, as package date looks them up.
	dates := npmPackage("cldr-dates-full")
	datesSource := "cldr-json " + jsonVersion + " (cldr-dates-full)"
	calendarData := func(files map[string][]byte, calendar string) map[string]map[string]string {
		data := map[string]map[string]string{}
		for name := range files {
			l, ok := mainLocale(name, "ca-"+calendar+".json")
			if !ok {
				continue
			}
			data[l] = calendarFields(object(object(object(mainData(files, name)["dates"])["calendars"])[calendar]))
		}
		return data
	}
	resolved := map[string]map[string]map[string]string{}
	gregorianData := calendarData(dates, "gregorian")
	resolved["gregorian"] = gregorianData
	f = newFile("gregorian.go", datesSource)
	f.records("maps locales to the names and patterns of the gregorian calendar, as records in the form of [Field] with the keys that calendarFields in gen.go describes. A record that a locale shares with its parent is left out.", "GregorianData", tree.records(gregorianData))
	f.write()

	genericData := calendarData(dates, "generic")
	resolved["generic"] = genericData
	f = newFile("generic.go", datesSource)
	f.records("maps locales to the names and patterns of the generic calendar that differ from the gregorian calendar, as records in the form of [Field] with the keys that calendarFields in gen.go describes. A field that the calendar does not have has the value [absent].", "GenericData", tree.diffRecords(genericData, func(l, k string) (string, bool) {
		v, ok := resolved["gregorian"][l][k]
		return v, ok
	}, func(l string) []string {
		return slices.Collect(maps.Keys(resolved["gregorian"][l]))
	}))
	f.write()

	packages := map[string]map[string][]byte{}
	for _, c := range []struct {
		file, name, calendar, pkg string
		// fallback is the calendar that the table falls back to, or "" for generic and
		// gregorian.
		fallback string
		// gregorianMonths reports whether month names (M*) inherit directly from gregorian,
		// skipping generic.
		gregorianMonths bool
	}{
		{"buddhist.go", "BuddhistData", "buddhist", "buddhist", "", true},
		{"chinese.go", "ChineseData", "chinese", "chinese", "", false},
		{"coptic.go", "CopticData", "coptic", "coptic", "", false},
		{"dangi.go", "DangiData", "dangi", "dangi", "chinese", false},
		{"ethiopic.go", "EthiopicData", "ethiopic", "ethiopic", "", false},
		{"ethioaa.go", "EthioaaData", "ethiopic-amete-alem", "ethiopic", "ethiopic", false},
		{"hebrew.go", "HebrewData", "hebrew", "hebrew", "", false},
		{"indian.go", "IndianData", "indian", "indian", "", false},
		{"islamic.go", "IslamicData", "islamic", "islamic", "", false},
		{"islamiccivil.go", "IslamicCivilData", "islamic-civil", "islamic", "islamic", false},
		{"islamictbla.go", "IslamicTblaData", "islamic-tbla", "islamic", "islamic", false},
		{"islamicumalqura.go", "IslamicUmalquraData", "islamic-umalqura", "islamic", "islamic", false},
		{"japanese.go", "JapaneseData", "japanese", "japanese", "", true},
		{"persian.go", "PersianData", "persian", "persian", "", false},
		{"roc.go", "ROCData", "roc", "roc", "", true},
	} {
		files, ok := packages[c.pkg]
		if !ok {
			files = npmPackage("cldr-cal-" + c.pkg + "-full")
			packages[c.pkg] = files
		}
		data := calendarData(files, c.calendar)
		resolved[c.calendar] = data
		fallback := func(l, k string) (string, bool) {
			if c.fallback != "" {
				v, ok := resolved[c.fallback][l][k]
				return v, ok
			}
			if c.gregorianMonths && strings.HasPrefix(k, "M") {
				v, ok := resolved["gregorian"][l][k]
				return v, ok
			}
			v, ok := resolved["generic"][l][k]
			return v, ok
		}
		keys := func(l string) []string {
			if c.fallback != "" {
				return slices.Collect(maps.Keys(resolved[c.fallback][l]))
			}
			if c.gregorianMonths {
				var ks []string
				for k := range resolved["gregorian"][l] {
					if strings.HasPrefix(k, "M") {
						ks = append(ks, k)
					}
				}
				for k := range resolved["generic"][l] {
					if !strings.HasPrefix(k, "M") {
						ks = append(ks, k)
					}
				}
				return ks
			}
			return slices.Collect(maps.Keys(resolved["generic"][l]))
		}
		f = newFile(c.file, "cldr-json "+jsonVersion+" (cldr-cal-"+c.pkg+"-full)")
		f.records("maps locales to the names and patterns of the "+c.calendar+" calendar that differ from the tables it falls back to, as records in the form of [Field] with the keys that calendarFields in gen.go describes. A field that the calendar does not have has the value [absent].", c.name, tree.diffRecords(data, fallback, keys))
		f.write()
	}

	// cldr-json omits the ISO 8601 calendar.
	f = newFile("iso8601.go", "CLDR "+xmlVersion+" (common/main)")
	f.records("maps locales to the date, time and interval patterns of the ISO 8601 calendar.", "ISO8601Patterns", tree.records(tree.iso8601Patterns(mainXML, resolved["gregorian"])))
	f.write()

	// Names of date fields.
	fieldData := map[string]map[string]string{}
	for name := range dates {
		l, ok := mainLocale(name, "dateFields.json")
		if !ok {
			continue
		}
		fieldData[l] = dateFieldNames(object(object(mainData(dates, name)["dates"])["fields"]))
	}
	f = newFile("datefields.go", datesSource)
	f.records(`maps locales to the display names of date fields, as records in the form of [Field] keyed by the names of the fields in CLDR, such as "era" and "dayperiod", followed by "-short" or "-narrow" for the short and narrow names. A record that a locale shares with its parent is left out.`, "DateFieldNames", tree.records(fieldData))
	f.write()

	// Time zone names.
	zoneNames := map[string]map[string]string{}
	for name := range dates {
		l, ok := mainLocale(name, "timeZoneNames.json")
		if !ok {
			continue
		}
		zoneNames[l] = timeZoneFields(object(object(mainData(dates, name)["dates"])["timeZoneNames"]))
	}
	// The resolved JSON omits names whose inheritance CLDR blocks. Store an
	// empty field wherever walking to the parent would restore such a name.
	for l, names := range zoneNames {
		for key, value := range tree.parentFields(l, zoneNames) {
			if _, ok := names[key]; !ok && value != "" {
				names[key] = ""
			}
		}
	}
	f = newFile("timezonenames.go", datesSource)
	f.records(`maps locales to the names of time zones and their formats, as records in the form of [Field]. "h" is the hour format, "g" the GMT format, "r", "r+" and "r-" the generic, daylight and standard region formats, and "f" the fallback format. "z<zone>|<name>" is a name of a zone and "m<metazone>|<name>" a name of a metazone, where <name> is "e" for the exemplar city, or "l" or "s" for long or short followed by "g", "s" or "d" for generic, standard or daylight. A record that a locale shares with its parent is left out.`, "TimeZoneNames", tree.records(zoneNames))
	f.write()

	// Metazones.
	mz := object(decode(core, "supplemental/metaZones.json", "supplemental", "metaZones"))
	usages := map[string]string{}
	var walkZones func(prefix string, v map[string]any)
	walkZones = func(prefix string, v map[string]any) {
		for k, e := range v {
			if a, ok := e.([]any); ok {
				var us []string
				for _, u := range a {
					u := object(object(u)["usesMetazone"])
					from, to := "", ""
					if s, ok := u["_from"]; ok {
						from = metazoneTime(str(s))
					}
					if s, ok := u["_to"]; ok {
						to = metazoneTime(str(s))
					}
					usage := str(u["_mzone"]) + " " + from + " " + to
					if std, ok := u["_stdOffset"]; ok {
						for _, offset := range []any{std, u["_dstOffset"]} {
							s := str(offset)
							if len(s) == 3 {
								s += ":00"
							}
							t, err := time.Parse("-07:00", s)
							if err != nil {
								log.Fatal(err)
							}
							_, sec := t.Zone()
							usage += " " + strconv.Itoa(sec)
						}
					}
					us = append(us, usage)
				}
				usages[prefix+k] = strings.Join(us, ";")
				continue
			}
			walkZones(prefix+k+"/", object(e))
		}
	}
	walkZones("", object(object(mz["metazoneInfo"])["timezone"]))
	golden := map[string]string{}
	for _, m := range mz["metazones"].([]any) {
		m := object(object(m)["mapZone"])
		golden[str(m["_other"])+"/"+str(m["_territory"])] = str(m["_type"])
	}
	primary := map[string]string{}
	for k, v := range object(decode(core, "supplemental/primaryZones.json", "supplemental", "primaryZones")) {
		primary[k] = str(v)
	}
	zoneAliases := map[string]string{}
	for _, d := range object(decode(bcp47, "bcp47/timezone.json", "keyword", "u", "tz")) {
		d, ok := d.(map[string]any)
		if !ok {
			continue
		}
		a, ok := d["_alias"]
		if !ok {
			continue
		}
		ids := strings.Fields(str(a))
		for _, id := range ids[1:] {
			zoneAliases[id] = ids[0]
		}
	}
	f = newFile("metazones.go", jsonSource)
	f.mapping(`maps zone identifiers to semicolon-separated "metazone from to" records, optionally followed within each record by the standard and daylight UTC offsets in seconds. The bounds are Unix times in seconds, or empty for an unbounded use.`, "MetaZoneUsages", usages)
	f.mapping(`maps a metazone and a region, joined by "/", to the CLDR identifier of the zone that stands for the metazone in the region. The region "001" is for the rest of the world.`, "MetaZoneGoldenZones", golden)
	f.mapping("maps regions to the CLDR identifiers of their primary zones, for the regions that have several zones but one that is used most.", "PrimaryZones", primary)
	f.mapping("maps the identifiers of zones to their CLDR identifiers, for the identifiers that are not CLDR identifiers.", "ZoneAliases", zoneAliases)
	f.write()

	// Day period rules.
	rules := map[string]string{}
	for lang, v := range object(decode(core, "supplemental/dayPeriods.json", "supplemental", "dayPeriodRuleSet")) {
		var rs []string
		for name, r := range object(v) {
			r := object(r)
			if at, ok := r["_at"]; ok {
				rs = append(rs, name+" "+dayPeriodHour(str(at)))
				continue
			}
			rs = append(rs, name+" "+dayPeriodHour(str(r["_from"]))+" "+dayPeriodHour(str(r["_before"])))
		}
		slices.Sort(rs)
		rules[strings.ReplaceAll(lang, "_", "-")] = strings.Join(rs, ";")
	}
	f = newFile("dayperiods.go", jsonSource)
	f.mapping(`maps languages to the rules of their day periods, separated by ";": "name hour" for a period at an hour, and "name from before" for a period of hours.`, "DayPeriodRules", rules)
	f.write()

	// Territory names.
	localeNames := npmPackage("cldr-localenames-full")
	territoryData := map[string]map[string]string{}
	for name := range localeNames {
		l, ok := mainLocale(name, "territories.json")
		if !ok {
			continue
		}
		fields := map[string]string{}
		for code, n := range object(object(mainData(localeNames, name)["localeDisplayNames"])["territories"]) {
			if !strings.Contains(code, "-alt-") {
				fields[code] = str(n)
			}
		}
		territoryData[l] = fields
	}
	f = newFile("territories.go", "cldr-json "+jsonVersion+" (cldr-localenames-full)")
	f.records("maps locales to the names of regions, as records in the form of [Field] keyed by region codes. A record that a locale shares with its parent is left out.", "TerritoryNames", tree.records(territoryData))
	f.write()

	// Script metadata.
	dirs := map[string]string{}
	for script, v := range object(decode(core, "scriptMetadata.json", "scriptMetadata")) {
		switch str(object(v)["rtl"]) {
		case "YES":
			dirs[script] = "rtl"
		case "NO":
			dirs[script] = "ltr"
		}
	}
	f = newFile("scriptmetadata.go", jsonSource)
	f.mapping(`maps scripts to their directions, "ltr" or "rtl", when they are known.`, "ScriptDirections", dirs)
	f.write()

	// Relative times.
	relData := map[string]map[string]string{}
	for name := range dates {
		l, ok := mainLocale(name, "dateFields.json")
		if !ok {
			continue
		}
		relData[l] = relativeTimeFields(object(object(mainData(dates, name)["dates"])["fields"]))
	}
	f = newFile("relativetimes.go", datesSource)
	f.records(`maps locales to the patterns of relative times, as records in the form of [Field]. A key is a unit ("second", "minute", "hour", "day", "week", "month", "quarter" or "year"), a width ("l", "s" or "n" for long, short or narrow), "|", and either an offset such as "-1" for the name of a relative time, or "f" or "p" for the future or the past followed by a plural category. A record that a locale shares with its parent is left out.`, "RelativeTimeData", tree.records(relData))
	f.write()

	// List patterns.
	misc := npmPackage("cldr-misc-full")
	listData := map[string]map[string]string{}
	for name := range misc {
		l, ok := mainLocale(name, "listPatterns.json")
		if !ok {
			continue
		}
		listData[l] = listFields(object(mainData(misc, name)["listPatterns"]))
	}
	f = newFile("listpatterns.go", "cldr-json "+jsonVersion+" (cldr-misc-full)")
	f.records(`maps locales to their list patterns, as records in the form of [Field]. A key is a type ("c", "d" or "u" for conjunction, disjunction or unit), a width ("l", "s" or "n" for long, short or narrow), and the pattern ("s", "m", "e" or "2" for start, middle, end or a list of two). A record that a locale shares with its parent is left out.`, "ListPatterns", tree.records(listData))
	f.write()

	f = newFile("regularvariants.go", "CLDR "+xmlVersion+" (common/validity/variant.xml)")
	f.strings("are the variant subtags with regular status in CLDR.", "RegularVariants", regularVariants(xmlFiles("common/validity")["variant.xml"]))
	f.write()

	// Display names of locales and calendars.
	nameData := map[string]map[string]string{}
	for name := range localeNames {
		l, ok := mainLocale(name, "localeDisplayNames.json")
		if !ok {
			continue
		}
		nameData[l] = localeDisplayNameFields(localeNames, l, path.Dir(name), kws["ca"].values, kws["ca"].names)
	}
	f = newFile("localedisplaynames.go", "cldr-json "+jsonVersion+" (cldr-localenames-full)")
	f.records(`maps locales to the display names of languages, scripts, variants and calendars, the short names of regions, and the patterns of locale names, as records in the form of [Field]. "l", "s" and "v" followed by a code are the names of a language, a script or a variant, "c" followed by a Unicode calendar type the name of a calendar, and "r" followed by a region code the short name of a region. A language or script name may be followed by "|s" for its short form. "p" is the pattern of a locale name and "q" the pattern of the separator of its qualifiers. A record that a locale shares with its parent is left out.`, "LocaleDisplayNames", tree.records(nameData))
	f.write()

	writeRecordSums()
}

// widthLetters maps the suffixes of the widths of CLDR keys to the letters that the records use
// for them.
var widthLetters = map[string]string{
	"":        "l",
	"-short":  "s",
	"-narrow": "n",
}

// relativeTimeFields returns the fields of the records of RelativeTimeData from the date fields
// of a locale in cldr-json.
func relativeTimeFields(fields map[string]any) map[string]string {
	out := map[string]string{}
	for _, unit := range []string{"second", "minute", "hour", "day", "week", "month", "quarter", "year"} {
		for suffix, w := range widthLetters {
			v, ok := fields[unit+suffix]
			if !ok {
				continue
			}
			prefix := unit + w + "|"
			for k, p := range object(v) {
				if n, ok := strings.CutPrefix(k, "relative-type-"); ok {
					out[prefix+n] = str(p)
					continue
				}
				tense, ok := strings.CutPrefix(k, "relativeTime-type-")
				if !ok {
					continue
				}
				t := map[string]string{"future": "f", "past": "p"}[tense]
				if t == "" {
					log.Fatalf("unknown tense %s", tense)
				}
				for pk, pp := range object(p) {
					count := strings.TrimPrefix(pk, "relativeTimePattern-count-")
					c, ok := pluralCategories[count]
					if !ok {
						log.Fatalf("unknown plural category %s", count)
					}
					out[prefix+t+c] = str(pp)
				}
			}
		}
	}
	return out
}

// listFields returns the fields of the records of ListPatterns from the list patterns of a
// locale in cldr-json.
func listFields(lists map[string]any) map[string]string {
	out := map[string]string{}
	for typ, t := range map[string]string{"standard": "c", "or": "d", "unit": "u"} {
		for suffix, w := range widthLetters {
			v, ok := lists["listPattern-type-"+typ+suffix]
			if !ok {
				log.Fatalf("listPattern-type-%s%s is missing", typ, suffix)
			}
			for k, p := range map[string]string{"start": "s", "middle": "m", "end": "e", "2": "2"} {
				out[t+w+p] = str(object(v)[k])
			}
		}
	}
	return out
}

// regularVariants reads the regular variant codes, expanding ranges of final characters.
func regularVariants(data []byte) []string {
	var doc struct {
		IDs []struct {
			Status string `xml:"idStatus,attr"`
			Codes  string `xml:",chardata"`
		} `xml:"idValidity>id"`
	}
	if err := xml.Unmarshal(data, &doc); err != nil {
		log.Fatal(err)
	}
	var codes []string
	for _, id := range doc.IDs {
		if id.Status != "regular" {
			continue
		}
		for token := range strings.FieldsSeq(id.Codes) {
			first, last, ranged := strings.Cut(token, "~")
			if !ranged {
				codes = append(codes, first)
				continue
			}
			if len(first) == 0 || len(last) != 1 || last[0] < first[len(first)-1] {
				log.Fatalf("unsupported CLDR variant range %q", token)
			}
			prefix := first[:len(first)-1]
			for c := first[len(prefix)]; c <= last[0]; c++ {
				codes = append(codes, prefix+string(c))
			}
		}
	}
	if len(codes) == 0 {
		log.Fatal("CLDR validity data has no regular variants")
	}
	return codes
}

// localeDisplayNameFields returns the fields of the records of LocaleDisplayNames of the locale
// l, whose files of cldr-localenames-full are in dir. calendarTypes are the Unicode calendar
// types, and calendarNames maps the other CLDR names of calendars to them.
func localeDisplayNameFields(files map[string][]byte, l, dir string, calendarTypes []string, calendarNames map[string]string) map[string]string {
	out := map[string]string{}
	names := func(file, kind, prefix string, alts map[string]string) {
		if _, ok := files[dir+"/"+file]; !ok {
			return
		}
		data := object(object(mainData(files, dir+"/"+file)["localeDisplayNames"])[kind])
		for k, v := range data {
			code, alt, isAlt := strings.Cut(k, "-alt-")
			if strings.Contains(code, "-menu-") {
				continue
			}
			if !isAlt {
				out[prefix+code] = str(v)
				continue
			}
			if s, ok := alts[alt]; ok {
				out[prefix+code+s] = str(v)
			}
		}
	}
	names("languages.json", "languages", "l", map[string]string{"short": "|s"})
	names("scripts.json", "scripts", "s", map[string]string{"short": "|s"})
	names("variants.json", "variants", "v", nil)
	if _, ok := files[dir+"/territories.json"]; ok {
		for k, v := range object(object(mainData(files, dir+"/territories.json")["localeDisplayNames"])["territories"]) {
			if code, ok := strings.CutSuffix(k, "-alt-short"); ok {
				out["r"+code] = str(v)
			}
		}
	}
	ldn := object(mainData(files, dir+"/localeDisplayNames.json")["localeDisplayNames"])
	pat := object(ldn["localeDisplayPattern"])
	out["p"] = str(pat["localePattern"])
	out["q"] = str(pat["localeSeparator"])
	if types, ok := ldn["types"]; ok {
		if cals, ok := object(types)["calendar"]; ok {
			for k, v := range object(cals) {
				if strings.HasPrefix(k, "_") || strings.Contains(k, "-alt-") {
					continue
				}
				if t, ok := calendarNames[k]; ok && !slices.Contains(calendarTypes, k) {
					k = t
				}
				out["c"+k] = str(v)
			}
		}
	}
	return out
}

// pluralCategories maps the plural categories of CLDR to the letters that the records of
// locale data use for them.
var pluralCategories = map[string]string{
	"zero":  "z",
	"one":   "o",
	"two":   "t",
	"few":   "f",
	"many":  "m",
	"other": "x",
}

// pluralRules returns the rules of v, the plural rules of a language in cldr-json, without
// their samples and without the rule of "other".
func pluralRules(v map[string]any) string {
	var rules []string
	for k, r := range v {
		c := strings.TrimPrefix(k, "pluralRule-count-")
		cond, _, _ := strings.Cut(str(r), "@")
		cond = strings.Join(strings.Fields(cond), " ")
		if c == "other" {
			if cond != "" {
				log.Fatalf("the rule of other has a condition: %s", cond)
			}
			continue
		}
		if _, ok := pluralCategories[c]; !ok {
			log.Fatalf("unknown plural category %s", c)
		}
		rules = append(rules, c+":"+cond)
	}
	order := []string{"zero", "one", "two", "few", "many"}
	slices.SortFunc(rules, func(a, b string) int {
		ca, _, _ := strings.Cut(a, ":")
		cb, _, _ := strings.Cut(b, ":")
		return slices.Index(order, ca) - slices.Index(order, cb)
	})
	return strings.Join(rules, ";")
}

// mainLocale returns the locale of the file name in the main directory of a cldr-json
// package, if its base name is base.
func mainLocale(name, base string) (string, bool) {
	dir, file := path.Split(name)
	if file != base || !strings.HasPrefix(dir, "main/") {
		return "", false
	}
	l := strings.Trim(strings.TrimPrefix(dir, "main/"), "/")
	if l == "root" {
		return "und", true
	}
	// Variants are lower case in canonical form.
	subtags := strings.Split(l, "-")
	for i, s := range subtags {
		if i > 0 && (len(s) >= 5 || len(s) == 4 && '0' <= s[0] && s[0] <= '9') {
			subtags[i] = strings.ToLower(s)
		}
	}
	return strings.Join(subtags, "-"), true
}

// localeTree computes the parents of locales as package locale does at run time.
type localeTree struct {
	likely  map[string]string
	parents map[string]string
}

func newLocaleTree(likely, parents map[string]string) *localeTree {
	return &localeTree{
		likely:  likely,
		parents: parents,
	}
}

// parent returns the parent of the locale l, with "und" for the root locale, and reports
// false for the root locale.
func (t *localeTree) parent(l string) (string, bool) {
	if l == "und" {
		return "", false
	}
	if p, ok := t.parents[l]; ok {
		return p, true
	}
	subtags := strings.Split(l, "-")
	lang, rest := subtags[0], subtags[1:]
	var script, region string
	if len(rest) > 0 && len(rest[0]) == 4 && !('0' <= rest[0][0] && rest[0][0] <= '9') {
		script, rest = rest[0], rest[1:]
	}
	if len(rest) > 0 && (len(rest[0]) == 2 || len(rest[0]) == 3 && '0' <= rest[0][0] && rest[0][0] <= '9') {
		region, rest = rest[0], rest[1:]
	}
	join := func(ss ...string) string {
		var out []string
		for _, s := range ss {
			if s != "" {
				out = append(out, s)
			}
		}
		return strings.Join(out, "-")
	}
	switch {
	case len(rest) > 0:
		return join(append([]string{lang, script, region}, rest[:len(rest)-1]...)...), true
	case region != "":
		return join(lang, script), true
	case script != "":
		max := strings.Split(t.likely[lang], "-")
		if len(max) < 2 || max[1] != script {
			return "und", true
		}
		return lang, true
	}
	return "und", true
}

func (t *localeTree) parentFields(l string, data map[string]map[string]string) map[string]string {
	for p, ok := t.parent(l); ok; p, ok = t.parent(p) {
		if fields, ok := data[p]; ok {
			return fields
		}
	}
	return nil
}

// records returns the records of the locales in data, each without the fields whose values
// equal those of the nearest ancestor that has data.
func (t *localeTree) records(data map[string]map[string]string) map[string]string {
	out := map[string]string{}
	for l, fields := range data {
		inherited := t.parentFields(l, data)
		var b strings.Builder
		for _, k := range slices.Sorted(maps.Keys(fields)) {
			v := fields[k]
			if iv, ok := inherited[k]; ok && iv == v {
				continue
			}
			if strings.ContainsAny(k, "\x1e\x1f") || strings.ContainsAny(v, "\x1e\x1f") {
				log.Fatalf("%s: %q: %q contains a separator", l, k, v)
			}
			b.WriteString("\x1e" + k + "\x1f" + v)
		}
		if b.Len() > 0 {
			out[l] = b.String()
		}
	}
	return out
}

// diffRecords returns the records of the resolved data by locale for a lookup that walks a
// locale and its ancestors in the records and then falls back to fallback, the resolved data of
// the locale in the tables after these. keys returns the keys of that fallback data. A field
// that data does not have but the fallback has gets the value [absent].
func (t *localeTree) diffRecords(data map[string]map[string]string, fallback func(l, k string) (string, bool), keys func(l string) []string) map[string]string {
	depth := func(l string) int {
		n := 0
		for p, ok := t.parent(l); ok; p, ok = t.parent(p) {
			n++
		}
		return n
	}
	locales := slices.Collect(maps.Keys(data))
	slices.SortFunc(locales, func(a, b string) int {
		if c := depth(a) - depth(b); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	stored := map[string]map[string]string{}
	out := map[string]string{}
	for _, l := range locales {
		inherited := func(k string) (string, bool) {
			for p, ok := t.parent(l); ok; p, ok = t.parent(p) {
				if v, ok := stored[p][k]; ok {
					return v, true
				}
			}
			return "", false
		}
		all := map[string]struct{}{}
		for k := range data[l] {
			all[k] = struct{}{}
		}
		for _, k := range keys(l) {
			all[k] = struct{}{}
		}
		fields := map[string]string{}
		for k := range all {
			want, ok := data[l][k]
			if !ok {
				want = absent
			}
			got, ok := inherited(k)
			if !ok {
				if got, ok = fallback(l, k); !ok {
					got = absent
				}
			}
			if got != want {
				fields[k] = want
			}
		}
		stored[l] = fields
		var b strings.Builder
		for _, k := range slices.Sorted(maps.Keys(fields)) {
			v := fields[k]
			if strings.ContainsAny(k, "\x1e\x1f") || strings.ContainsAny(v, "\x1e\x1f") {
				log.Fatalf("%s: %q: %q contains a separator", l, k, v)
			}
			b.WriteString("\x1e" + k + "\x1f" + v)
		}
		if b.Len() > 0 {
			out[l] = b.String()
		}
	}
	return out
}

// absent is the value of a field that a calendar does not have, as cldr.absent.
const absent = "\x00"

// numberSymbols maps the names of number symbols in CLDR to the keys of the records of
// NumberData.
var numberSymbols = map[string]string{
	"decimal":           "d",
	"group":             "g",
	"percentSign":       "p",
	"plusSign":          "+",
	"minusSign":         "-",
	"approximatelySign": "~",
	"exponential":       "e",
	"perMille":          "m",
	"infinity":          "i",
	"nan":               "n",
}

// currencySymbols maps the names of the number symbols in CLDR that override decimal and
// group for currency formats to the keys of the records of NumberData. Few locales have them.
var currencySymbols = map[string]string{
	"currencyDecimal": "$d",
	"currencyGroup":   "$g",
}

// rootSymbols returns the fields of NumberData of the number symbols that root.xml, the root
// locale of the XML data, has for numbering systems other than "latn". cldr-json leaves them
// out of the root locale.
func rootSymbols(root []byte) map[string]string {
	var doc struct {
		Symbols []struct {
			NumberSystem string    `xml:"numberSystem,attr"`
			Alias        *struct{} `xml:"alias"`
			Fields       []struct {
				XMLName xml.Name
				Value   string `xml:",chardata"`
			} `xml:",any"`
		} `xml:"numbers>symbols"`
	}
	if err := xml.Unmarshal(root, &doc); err != nil {
		log.Fatal(err)
	}
	out := map[string]string{}
	for _, sy := range doc.Symbols {
		if sy.Alias != nil || sy.NumberSystem == "latn" {
			continue
		}
		for _, f := range sy.Fields {
			if k, ok := numberSymbols[f.XMLName.Local]; ok {
				out[sy.NumberSystem+"."+k] = f.Value
			}
		}
	}
	return out
}

// numberFields returns the fields of the records of NumberData from the numbers of a locale
// in cldr-json.
func numberFields(n map[string]any) map[string]string {
	out := map[string]string{
		"g": str(n["minimumGroupingDigits"]),
	}
	compact := func(prefix string, v any) {
		if v == nil {
			return
		}
		for k, p := range object(v) {
			// Keys are in the form of "1000-count-one" or "1000-count-1".
			mag, count, ok := strings.Cut(k, "-count-")
			if !ok {
				continue
			}
			if c, ok := pluralCategories[count]; ok {
				count = c
			} else if count != "0" && count != "1" {
				continue
			}
			out[prefix+strconv.Itoa(len(mag)-1)+"."+count] = str(p)
		}
	}
	for k, v := range n {
		kind, nu, ok := strings.Cut(k, "-numberSystem-")
		if !ok {
			continue
		}
		v := object(v)
		switch kind {
		case "symbols":
			for name, key := range numberSymbols {
				out[nu+"."+key] = str(v[name])
			}
			for name, key := range currencySymbols {
				if s, ok := v[name]; ok {
					out[nu+"."+key] = str(s)
				}
			}
		case "decimalFormats":
			out[nu+".D"] = str(v["standard"])
			compact(nu+".l", object(object(v["long"])["decimalFormat"]))
			compact(nu+".s", object(object(v["short"])["decimalFormat"]))
		case "percentFormats":
			out[nu+".P"] = str(v["standard"])
		case "scientificFormats":
			out[nu+".S"] = str(v["standard"])
		case "currencyFormats":
			out[nu+".C"] = str(v["standard"])
			out[nu+".A"] = str(v["accounting"])
			spacing := object(v["currencySpacing"])
			out[nu+".B"] = str(object(spacing["beforeCurrency"])["insertBetween"])
			out[nu+".b"] = str(object(spacing["afterCurrency"])["insertBetween"])
			if s, ok := v["short"]; ok {
				compact(nu+".c", object(object(s)["standard"]))
			}
			for k, p := range v {
				if count, ok := strings.CutPrefix(k, "unitPattern-count-"); ok {
					if c, ok := pluralCategories[count]; ok {
						out[nu+".U"+c] = str(p)
					}
				}
			}
		case "miscPatterns":
			out[nu+".R"] = str(v["range"])
			out[nu+".X"] = str(v["approximately"])
		}
	}
	return out
}

// currencyFields returns the fields of the records of CurrencyData from the currencies of a
// locale in cldr-json.
func currencyFields(cs map[string]any) map[string]string {
	out := map[string]string{}
	for code, v := range cs {
		for k, s := range object(v) {
			switch k {
			case "symbol":
				out[code+"s"] = str(s)
			case "symbol-alt-narrow":
				out[code+"n"] = str(s)
			case "displayName":
				out[code+"d"] = str(s)
			case "pattern":
				out[code+"p"] = str(s)
			case "decimal":
				out[code+"."] = str(s)
			case "group":
				out[code+","] = str(s)
			default:
				if count, ok := strings.CutPrefix(k, "displayName-count-"); ok {
					if c, ok := pluralCategories[count]; ok {
						out[code+c] = str(s)
					}
				}
			}
		}
	}
	return out
}

// sanctionedUnits are the sanctioned single unit identifiers of ECMA-402.
var sanctionedUnits = []string{
	"acre", "bit", "byte", "celsius", "centimeter", "day", "degree", "fahrenheit", "fluid-ounce",
	"foot", "gallon", "gigabit", "gigabyte", "gram", "hectare", "hour", "inch", "kilobit",
	"kilobyte", "kilogram", "kilometer", "liter", "megabit", "megabyte", "meter", "microsecond",
	"mile", "mile-scandinavian", "milliliter", "millimeter", "millisecond", "minute", "month",
	"nanosecond", "ounce", "percent", "petabyte", "pound", "second", "stone", "terabit",
	"terabyte", "week", "yard", "year",
}

// unitFields returns the fields of the records of UnitData from the units of a locale in
// cldr-json: the sanctioned units and the units that CLDR has for the division of two of
// them, and "D" followed by "hm", "hms" or "ms" for the patterns of durations in hours and
// minutes, hours, minutes and seconds, or minutes and seconds.
func unitFields(us map[string]any) map[string]string {
	out := map[string]string{}
	for _, k := range []string{"hm", "hms", "ms"} {
		out["D"+k] = str(object(us["durationUnit-type-"+k])["durationUnitPattern"])
	}
	for width, w := range map[string]string{"long": "l", "short": "s", "narrow": "n"} {
		units := object(us[width])
		if per, ok := units["per"]; ok {
			out[w+"/"] = str(object(per)["compoundUnitPattern"])
		}
		for k, v := range units {
			_, unit, ok := strings.Cut(k, "-")
			if !ok {
				continue
			}
			valid := slices.Contains(sanctionedUnits, unit)
			if num, den, ok := strings.Cut(unit, "-per-"); ok && slices.Contains(sanctionedUnits, num) && slices.Contains(sanctionedUnits, den) {
				valid = true
			}
			if !valid {
				continue
			}
			for f, p := range object(v) {
				if f == "perUnitPattern" {
					out[w+unit+".p"] = str(p)
					continue
				}
				if count, ok := strings.CutPrefix(f, "unitPattern-count-"); ok {
					if c, ok := pluralCategories[count]; ok {
						out[w+unit+"."+c] = str(p)
					}
				}
			}
		}
	}
	return out
}

// mainData returns the data of the only locale of the file name in the main directory of a
// cldr-json package.
func mainData(files map[string][]byte, name string) map[string]any {
	m := object(decode(files, name, "main"))
	if len(m) != 1 {
		log.Fatalf("%s: %d locales", name, len(m))
	}
	for _, v := range m {
		return object(v)
	}
	return nil
}

// iso8601Patterns reads the ISO calendar patterns using the record keys of calendarFields.
func (t *localeTree) iso8601Patterns(files map[string][]byte, gregorian map[string]map[string]string) map[string]map[string]string {
	type pattern struct {
		ID    string `xml:"id,attr"`
		Count string `xml:"count,attr"`
		Draft string `xml:"draft,attr"`
		Value string `xml:",chardata"`
	}
	type style struct {
		Style   string `xml:"type,attr"`
		Formats []struct {
			Type    string `xml:"type,attr"`
			Pattern string `xml:"pattern"`
		} `xml:",any"`
	}
	hasAtTime := func(lengths []style) bool {
		for _, length := range lengths {
			for _, f := range length.Formats {
				if f.Type == "atTime" && f.Pattern != "" && f.Pattern != "↑↑↑" {
					return true
				}
			}
		}
		return false
	}
	var gregorianAtTime []string
	isoAtTime := map[string]bool{}
	data := map[string]map[string]string{}
	for name, b := range files {
		if !bytes.Contains(b, []byte(`<calendar type="iso8601">`)) && !bytes.Contains(b, []byte(`<dateTimeFormat type="atTime">`)) {
			continue
		}
		var doc struct {
			Calendars []struct {
				Type      string    `xml:"type,attr"`
				Date      []style   `xml:"dateFormats>dateFormatLength"`
				Time      []style   `xml:"timeFormats>timeFormatLength"`
				DateTime  []style   `xml:"dateTimeFormats>dateTimeFormatLength"`
				Available []pattern `xml:"dateTimeFormats>availableFormats>dateFormatItem"`
				Fallback  string    `xml:"dateTimeFormats>intervalFormats>intervalFormatFallback"`
				Intervals []struct {
					ID          string    `xml:"id,attr"`
					Differences []pattern `xml:"greatestDifference"`
				} `xml:"dateTimeFormats>intervalFormats>intervalFormatItem"`
			} `xml:"dates>calendars>calendar"`
		}
		if err := xml.Unmarshal(b, &doc); err != nil {
			log.Fatal(err)
		}
		l := strings.ReplaceAll(strings.TrimSuffix(name, ".xml"), "_", "-")
		if l == "root" {
			l = "und"
		}
		for _, cal := range doc.Calendars {
			if cal.Type == "gregorian" && hasAtTime(cal.DateTime) {
				gregorianAtTime = append(gregorianAtTime, l)
			}
			if cal.Type != "iso8601" {
				continue
			}
			fields := map[string]string{}
			for prefix, lengths := range map[string][]style{"F": cal.Date, "T": cal.Time, "C": cal.DateTime} {
				for _, length := range lengths {
					for _, f := range length.Formats {
						key := prefix
						if f.Type == "atTime" {
							key = "A"
						}
						if f.Pattern != "" {
							fields[key+styles[length.Style]] = f.Pattern
						}
					}
				}
			}
			for _, p := range cal.Available {
				if (p.Count == "" || p.Count == "other") && p.Draft != "unconfirmed" {
					fields["S"+p.ID] = p.Value
				}
			}
			if cal.Fallback != "" {
				fields["I"] = cal.Fallback
			}
			for _, interval := range cal.Intervals {
				for _, p := range interval.Differences {
					fields["I"+interval.ID+"/"+p.ID] = p.Value
				}
			}
			isoAtTime[l] = hasAtTime(cal.DateTime)
			data[l] = fields
		}
	}
	// ICU falls back to the nearest Gregorian atTime resource when ISO has
	// none. Each resource supplies all four styles. CLDR JSON resolves the
	// widths, while XML distinguishes an explicit resource from an alias
	// to a locale's standard Gregorian separator.
gregorianLocales:
	for _, l := range gregorianAtTime {
		for p, ok := l, true; ok; p, ok = t.parent(p) {
			if isoAtTime[p] {
				continue gregorianLocales
			}
		}
		if data[l] == nil {
			data[l] = map[string]string{}
		}
		for _, width := range styles {
			key := "A" + width
			v := gregorian[l][key]
			if v == "" {
				log.Fatalf("%s: missing Gregorian atTime pattern %s", l, width)
			}
			data[l][key] = v
		}
	}
	return data
}

// widths maps the widths of names in CLDR to the letters that the records of calendar data
// use for them.
var widths = map[string]string{
	"abbreviated": "a",
	"narrow":      "n",
	"short":       "s",
	"wide":        "w",
}

// contexts maps the contexts of names in CLDR to the letters that the records of calendar
// data use for them.
var contexts = map[string]string{
	"format":      "f",
	"stand-alone": "s",
}

// styles maps the styles of patterns in CLDR to the letters that the records of calendar data
// use for them.
var styles = map[string]string{
	"full":   "f",
	"long":   "l",
	"medium": "m",
	"short":  "s",
}

// pattern returns the pattern v, which is either a string or an object with the pattern as
// its "_value".
func pattern(v any) string {
	if m, ok := v.(map[string]any); ok {
		return str(m["_value"])
	}
	return str(v)
}

// calendarFields returns the fields of the records of the calendar data from a calendar of a
// locale in cldr-json. The keys are:
//
//   - "M", "D", "Q" and "P" followed by a context and a width, and the CLDR key of a month, a
//     day, a quarter or a day period;
//   - "E" followed by "n", "a" or "r" for the names, abbreviations or narrow names of eras,
//     and the CLDR key of an era;
//   - "F", "T", "C" and "A" followed by a style for the date, time, date-time and "at time"
//     date-time patterns;
//   - "N" followed by a style for the date pattern's field numbering override;
//   - "S" followed by a skeleton for an available format;
//   - "I" followed by a skeleton, "/" and a pattern letter for an interval format, and "I"
//     alone for the fallback of interval formats;
//   - "Y" followed by the name of a field for its append item;
//   - "L" followed by a context ("n" for numeric), a width ("l" for numeric) and "leap" for
//     the pattern of a leap month;
//   - "U" followed by a number from 1 to 60 for the name of a year of the sexagenary cycle.
func calendarFields(cal map[string]any) map[string]string {
	out := map[string]string{}
	names := func(prefix string, v any) {
		if v == nil {
			return
		}
		for ctx, c := range object(v) {
			cl, ok := contexts[ctx]
			if !ok {
				log.Fatalf("unknown context %s", ctx)
			}
			for width, w := range object(c) {
				wl, ok := widths[width]
				if !ok {
					log.Fatalf("unknown width %s", width)
				}
				for k, n := range object(w) {
					if !strings.Contains(k, "-alt-") {
						out[prefix+cl+wl+k] = str(n)
					}
				}
			}
		}
	}
	names("M", cal["months"])
	// The patterns of leap months, with "n" for the numeric context and "l" for its only
	// width.
	if mp, ok := cal["monthPatterns"]; ok {
		for ctx, c := range object(mp) {
			cl, ok := contexts[ctx]
			if !ok && ctx == "numeric" {
				cl, ok = "n", true
			}
			if !ok {
				log.Fatalf("unknown context %s", ctx)
			}
			for width, w := range object(c) {
				wl, ok := widths[width]
				if !ok && width == "all" {
					wl, ok = "l", true
				}
				if !ok {
					log.Fatalf("unknown width %s", width)
				}
				for k, p := range object(w) {
					out["L"+cl+wl+k] = str(p)
				}
			}
		}
	}
	// The abbreviated names of the years of the sexagenary cycle.
	if cn, ok := cal["cyclicNameSets"]; ok {
		if years, ok := object(cn)["years"]; ok {
			for k, n := range object(object(object(years)["format"])["abbreviated"]) {
				out["U"+k] = str(n)
			}
		}
	}
	names("D", cal["days"])
	names("Q", cal["quarters"])
	names("P", cal["dayPeriods"])
	if eras, ok := cal["eras"]; ok {
		for kind, letter := range map[string]string{"eraNames": "n", "eraAbbr": "a", "eraNarrow": "r"} {
			e, ok := object(eras)[kind]
			if !ok {
				continue
			}
			for k, n := range object(e) {
				if !strings.Contains(k, "-alt-") {
					out["E"+letter+k] = str(n)
				}
			}
		}
	}
	stylePatterns := func(prefix string, v any) {
		if v == nil {
			return
		}
		for k, p := range object(v) {
			if s, ok := styles[k]; ok {
				out[prefix+s] = pattern(p)
				if prefix == "F" {
					// A date style with ordinary digits must clear any inherited override.
					out["N"+s] = ""
					if m, ok := p.(map[string]any); ok {
						switch n := m["_numbers"]; n {
						case "y=jpanyear", "d=hanidays":
							out["N"+s] = str(n)
						}
					}
				}
			}
		}
	}
	stylePatterns("F", cal["dateFormats"])
	stylePatterns("T", cal["timeFormats"])
	dt := object(cal["dateTimeFormats"])
	stylePatterns("C", dt)
	if at, ok := cal["dateTimeFormats-atTime"]; ok {
		stylePatterns("A", object(at)["standard"])
	}
	if af, ok := dt["availableFormats"]; ok {
		af := object(af)
		for k, p := range af {
			if strings.Contains(k, "-alt-") {
				continue
			}
			skel, count, ok := strings.Cut(k, "-count-")
			if ok {
				// A skeleton with plural forms has the pattern of "other" for numbers in
				// general.
				if _, ok := af[skel]; ok || count != "other" {
					continue
				}
			}
			out["S"+skel] = str(p)
		}
	}
	if items, ok := dt["appendItems"]; ok {
		for k, p := range object(items) {
			out["Y"+k] = str(p)
		}
	}
	if iv, ok := dt["intervalFormats"]; ok {
		for skel, v := range object(iv) {
			switch skel {
			case "intervalFormatFallback":
				out["I"] = str(v)
				continue
			case "intervalFormatRanges":
				continue
			}
			for letter, p := range object(v) {
				if !strings.Contains(letter, "-alt-") {
					out["I"+skel+"/"+letter] = str(p)
				}
			}
		}
	}
	return out
}

// dateFieldNames returns the fields of the records of DateFieldNames from the date fields of
// a locale in cldr-json. The keys are the names of the fields, followed by "-short" or
// "-narrow" for the short and narrow names.
func dateFieldNames(fields map[string]any) map[string]string {
	out := map[string]string{}
	for k, v := range fields {
		if _, width, ok := strings.Cut(k, "-"); ok && width != "short" && width != "narrow" {
			continue
		}
		if n, ok := object(v)["displayName"]; ok {
			out[k] = str(n)
		}
	}
	return out
}

// timeZoneFields returns the fields of the records of TimeZoneNames from the time zone names
// of a locale in cldr-json.
func timeZoneFields(tz map[string]any) map[string]string {
	out := map[string]string{}
	for k, key := range map[string]string{
		"hourFormat":                 "h",
		"gmtFormat":                  "g",
		"regionFormat":               "r",
		"regionFormat-type-daylight": "r+",
		"regionFormat-type-standard": "r-",
		"fallbackFormat":             "f",
	} {
		if v, ok := tz[k]; ok {
			out[key] = str(v)
		}
	}
	names := func(prefix string, v map[string]any) {
		for k, n := range v {
			switch k {
			case "exemplarCity":
				out[prefix+"e"] = str(n)
			case "long", "short":
				for t, s := range object(n) {
					var l string
					switch t {
					case "generic":
						l = "g"
					case "standard":
						l = "s"
					case "daylight":
						l = "d"
					default:
						continue
					}
					out[prefix+k[:1]+l] = str(s)
				}
			}
		}
	}
	var walk func(prefix string, v map[string]any)
	walk = func(prefix string, v map[string]any) {
		for k, e := range v {
			e := object(e)
			if t, ok := e["_type"]; ok && str(t) == "zone" {
				names("z"+prefix+k+"|", e)
				continue
			}
			walk(prefix+k+"/", e)
		}
	}
	if z, ok := tz["zone"]; ok {
		walk("", object(z))
	}
	if m, ok := tz["metazone"]; ok {
		for k, e := range object(m) {
			names("m"+k+"|", object(e))
		}
	}
	return out
}

// metazoneTime returns the time s of the use of a metazone, "yyyy-MM-dd HH:mm" with optional
// seconds in UTC, as a Unix time in seconds.
func metazoneTime(s string) string {
	layout := "2006-01-02 15:04"
	if strings.Count(s, ":") == 2 {
		layout += ":05"
	}
	t, err := time.Parse(layout, s)
	if err != nil {
		log.Fatal(err)
	}
	return strconv.FormatInt(t.Unix(), 10)
}

// dayPeriodHour returns the hour of the time s, "HH:00", of a day period rule.
func dayPeriodHour(s string) string {
	h, ok := strings.CutSuffix(s, ":00")
	if !ok {
		log.Fatalf("day period rule at %s", s)
	}
	n, err := strconv.Atoi(h)
	if err != nil {
		log.Fatal(err)
	}
	return strconv.Itoa(n)
}
