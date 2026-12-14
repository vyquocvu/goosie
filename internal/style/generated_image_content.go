package style

const maxGeneratedContentItems = 256

type GeneratedImagePart struct {
	Text string
	URL  string
}

func ParseGeneratedImageContent(raw string) ([]GeneratedImagePart, bool) {
	items, ok := scanContentItems(raw)
	if !ok || len(items) > maxGeneratedContentItems {
		return nil, false
	}
	var result []GeneratedImagePart
	hasURL := false
	for i, item := range items {
		switch item.kind {
		case contentStringItem:
			result = append(result, GeneratedImagePart{Text: item.text})
		case contentURLItem:
			if item.text == "" {
				return nil, false
			}
			hasURL = true
			result = append(result, GeneratedImagePart{URL: item.text})
		case contentSlashItem:
			if !hasURL || i+2 != len(items) || items[i+1].kind != contentStringItem {
				return nil, false
			}
			return result, true
		default:
			return nil, false
		}
	}
	if !hasURL {
		return nil, false
	}
	return result, true
}
