package engine

import "strings"

func SniffMetaCharsetLabel(body []byte) string {
	lower := make([]byte, 0, len(body))
	for i := 0; i < len(body) && i < 4096; i++ {
		b := body[i]
		if b >= 'A' && b <= 'Z' {
			b += 'a' - 'A'
		}
		lower = append(lower, b)
	}
	s := string(lower)
	for _, prefix := range []string{"charset=\"", "charset='", "charset="} {
		idx := strings.Index(s, prefix)
		if idx < 0 {
			continue
		}
		rest := string(body[idx+len(prefix):])
		end := 0
		for end < len(rest) {
			c := rest[end]
			if c == '"' || c == '\'' || c == ' ' || c == ';' || c == '>' || c == '\n' || c == '\r' || c == '\t' || c == '/' {
				break
			}
			end++
		}
		if end > 0 {
			return strings.TrimSpace(rest[:end])
		}
	}
	return ""
}

func NormalizeDocumentEncoding(label string) string {
	label = strings.TrimSpace(strings.Trim(label, "\x00\t\n\f\r "))
	switch strings.ToLower(label) {
	case "unicode-1-1-utf-8", "utf-8", "utf8", "utf-16", "utf-16be", "utf-16le":
		return "UTF-8"
	case "866", "cp866", "csibm866", "ibm866":
		return "IBM866"
	case "csisolatin2", "iso-8859-2", "iso-ir-101", "iso8859-2", "iso88592", "iso_8859-2", "iso_8859-2:1987", "l2", "latin2":
		return "ISO-8859-2"
	case "csisolatin3", "iso-8859-3", "iso-ir-109", "iso8859-3", "iso88593", "iso_8859-3", "iso_8859-3:1988", "l3", "latin3":
		return "ISO-8859-3"
	case "csisolatin4", "iso-8859-4", "iso-ir-110", "iso8859-4", "iso88594", "iso_8859-4", "iso_8859-4:1988", "l4", "latin4":
		return "ISO-8859-4"
	case "csisolatincyrillic", "cyrillic", "iso-8859-5", "iso-ir-144", "iso8859-5", "iso88595", "iso_8859-5", "iso_8859-5:1988":
		return "ISO-8859-5"
	case "arabic", "asmo-708", "csiso88596e", "csiso88596i", "csisolatinarabic", "ecma-114", "iso-8859-6", "iso-8859-6-e", "iso-8859-6-i", "iso-ir-127", "iso8859-6", "iso88596", "iso_8859-6", "iso_8859-6:1987":
		return "ISO-8859-6"
	case "csisolatingreek", "ecma-118", "elot_928", "greek", "greek8", "iso-8859-7", "iso-ir-126", "iso8859-7", "iso88597", "iso_8859-7", "iso_8859-7:1987", "sun_eu_greek":
		return "ISO-8859-7"
	case "csiso88598e", "csisolatinhebrew", "hebrew", "iso-8859-8", "iso-8859-8-e", "iso-ir-138", "iso8859-8", "iso88598", "iso_8859-8", "iso_8859-8:1988", "visual":
		return "ISO-8859-8"
	case "csiso88598i", "iso-8859-8-i", "logical":
		return "ISO-8859-8-I"
	case "csisolatin6", "iso-8859-10", "iso-ir-157", "iso8859-10", "iso885910", "l6", "latin6":
		return "ISO-8859-10"
	case "iso-8859-13", "iso8859-13", "iso885913":
		return "ISO-8859-13"
	case "iso-8859-14", "iso8859-14", "iso885914":
		return "ISO-8859-14"
	case "csisolatin9", "iso-8859-15", "iso8859-15", "iso885915", "iso_8859-15", "l9":
		return "ISO-8859-15"
	case "iso-8859-16":
		return "ISO-8859-16"
	case "cskoi8r", "koi", "koi8", "koi8-r", "koi8_r":
		return "KOI8-R"
	case "koi8-ru", "koi8-u":
		return "KOI8-U"
	case "csmacintosh", "mac", "macintosh", "x-mac-roman":
		return "macintosh"
	case "dos-874", "iso-8859-11", "iso8859-11", "iso885911", "tis-620", "windows-874":
		return "windows-874"
	case "cp1250", "windows-1250", "x-cp1250":
		return "windows-1250"
	case "cp1251", "windows-1251", "x-cp1251":
		return "windows-1251"
	case "ansi_x3.4-1968", "ascii", "cp1252", "cp819", "csisolatin1", "ibm819", "iso-8859-1", "iso-ir-100", "iso8859-1", "iso88591", "iso_8859-1", "iso_8859-1:1987", "l1", "latin1", "us-ascii", "windows-1252", "x-cp1252", "x-user-defined":
		return "windows-1252"
	case "cp1253", "windows-1253", "x-cp1253":
		return "windows-1253"
	case "cp1254", "csisolatin5", "iso-8859-9", "iso-ir-148", "iso8859-9", "iso88599", "iso_8859-9", "iso_8859-9:1989", "l5", "latin5", "windows-1254", "x-cp1254":
		return "windows-1254"
	case "cp1255", "windows-1255", "x-cp1255":
		return "windows-1255"
	case "cp1256", "windows-1256", "x-cp1256":
		return "windows-1256"
	case "cp1257", "windows-1257", "x-cp1257":
		return "windows-1257"
	case "cp1258", "windows-1258", "x-cp1258":
		return "windows-1258"
	case "x-mac-cyrillic", "x-mac-ukrainian":
		return "x-mac-cyrillic"
	case "chinese", "csgb2312", "csiso58gb231280", "gb2312", "gb_2312", "gb_2312-80", "gbk", "iso-ir-58", "x-gbk":
		return "GBK"
	case "gb18030":
		return "gb18030"
	case "big5", "big5-hkscs", "cn-big5", "csbig5", "x-x-big5":
		return "Big5"
	case "cseucpkdfmtjapanese", "euc-jp", "x-euc-jp":
		return "EUC-JP"
	case "csiso2022jp", "iso-2022-jp":
		return "ISO-2022-JP"
	case "csshiftjis", "ms932", "ms_kanji", "shift-jis", "shift_jis", "sjis", "windows-31j", "x-sjis":
		return "Shift_JIS"
	case "cseuckr", "csksc56011987", "euc-kr", "iso-ir-149", "korean", "ks_c_5601-1987", "ks_c_5601-1989", "ksc5601", "ksc_5601", "windows-949":
		return "EUC-KR"
	case "csiso2022kr", "hz-gb-2312", "iso-2022-cn", "iso-2022-cn-ext", "iso-2022-kr", "replacement":
		return "replacement"
	default:
		lower := strings.ToLower(label)
		switch lower {
		case "ibm866":
			return "IBM866"
		case "koi8-r":
			return "KOI8-R"
		case "koi8-u":
			return "KOI8-U"
		case "euc-jp":
			return "EUC-JP"
		case "iso-2022-jp":
			return "ISO-2022-JP"
		case "shift_jis":
			return "Shift_JIS"
		case "euc-kr":
			return "EUC-KR"
		case "gbk":
			return "GBK"
		case "big5":
			return "Big5"
		case "gb18030":
			return "gb18030"
		case "x-user-defined":
			return "windows-1252"
		}
		if lower == "replacement" {
			return "replacement"
		}
		return label
	}
}
