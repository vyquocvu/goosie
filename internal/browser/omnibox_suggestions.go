package browser

import (
	"sort"
	"strings"
	"time"
)

const (
	SuggestSearch = iota
	SuggestBookmark
	SuggestHistory
)

const bookmarkFrecency = 1.0

type Suggestion struct {
	Title string
	URL   string
	Kind  int
}

type SuggestionEntry struct {
	Title string
	URL   string
}

type ScoredHistoryEntry struct {
	Title  string
	URL    string
	Score  float64
	Recent time.Time
}

type SuggestionsInput struct {
	Query     string
	SearchURL string
	Bookmarks []SuggestionEntry
	History   []ScoredHistoryEntry
}

type suggestionCandidate struct {
	suggestion Suggestion
	score      float64
	recent     time.Time
	order      int
}

func addSuggestionCandidate(pool map[string]*suggestionCandidate, s Suggestion, score float64, recent time.Time, order *int) {
	if c, ok := pool[s.URL]; ok {
		if score > c.score {
			c.score = score
		}
		if recent.After(c.recent) {
			c.recent = recent
		}
		if c.suggestion.Kind == SuggestHistory && s.Kind == SuggestBookmark {
			c.suggestion.Title = s.Title
			c.suggestion.Kind = SuggestBookmark
		}
		return
	}
	*order++
	pool[s.URL] = &suggestionCandidate{
		suggestion: s,
		score:      score,
		recent:     recent,
		order:      *order,
	}
}

func suggestionMatches(lowerQ, entryURL, title string) bool {
	return strings.Contains(strings.ToLower(entryURL), lowerQ) || strings.Contains(strings.ToLower(title), lowerQ)
}

func QuerySuggestions(input SuggestionsInput) []Suggestion {
	q := strings.TrimSpace(input.Query)
	if q == "" {
		return nil
	}
	lowerQ := strings.ToLower(q)
	out := []Suggestion{
		{
			Title: "Search the web for " + q,
			URL:   input.SearchURL,
			Kind:  SuggestSearch,
		},
	}
	seen := map[string]bool{input.SearchURL: true}

	internalPages := []struct {
		Title string
		URL   string
	}{
		{"About Goosie (Version & Diagnostics)", "goosie://version"},
		{"Bookmarks Manager", "goosie://bookmarks"},
		{"Browsing History", "goosie://history"},
		{"Downloads Manager", "goosie://downloads"},
		{"Browser Settings", "goosie://settings"},
	}
	candidates := make(map[string]*suggestionCandidate)
	order := 0
	for _, p := range internalPages {
		pagePath := strings.TrimPrefix(p.URL, "goosie://")
		matchScheme := strings.HasPrefix(lowerQ, "goosie") || strings.HasPrefix(lowerQ, "about")
		matchContent := strings.Contains(strings.ToLower(p.Title), lowerQ) || strings.Contains(pagePath, lowerQ)
		if matchScheme || matchContent {
			addSuggestionCandidate(candidates, Suggestion{
				Title: p.Title,
				URL:   p.URL,
				Kind:  SuggestBookmark,
			}, bookmarkFrecency, time.Time{}, &order)
		}
	}

	for _, bm := range input.Bookmarks {
		if suggestionMatches(lowerQ, bm.URL, bm.Title) {
			addSuggestionCandidate(candidates, Suggestion{
				Title: bm.Title,
				URL:   bm.URL,
				Kind:  SuggestBookmark,
			}, bookmarkFrecency, time.Time{}, &order)
		}
	}
	for _, h := range input.History {
		if suggestionMatches(lowerQ, h.URL, h.Title) {
			addSuggestionCandidate(candidates, Suggestion{
				Title: h.Title,
				URL:   h.URL,
				Kind:  SuggestHistory,
			}, h.Score, h.Recent, &order)
		}
	}

	ranked := make([]*suggestionCandidate, 0, len(candidates))
	for _, c := range candidates {
		ranked = append(ranked, c)
	}
	sort.SliceStable(ranked, func(i, j int) bool {
		if ranked[i].score != ranked[j].score {
			return ranked[i].score > ranked[j].score
		}
		if !ranked[i].recent.Equal(ranked[j].recent) {
			return ranked[i].recent.After(ranked[j].recent)
		}
		return ranked[i].order < ranked[j].order
	})
	for _, c := range ranked {
		if seen[c.suggestion.URL] {
			continue
		}
		seen[c.suggestion.URL] = true
		out = append(out, c.suggestion)
		if len(out) >= 8 {
			return out
		}
	}

	return out
}
