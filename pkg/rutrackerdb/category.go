package rutrackerdb

import (
	"fmt"
	"strings"
)

// Content categories used to keep only the dump sections that matter for fallback search.
const (
	CategoryMovies = "movies"
	CategorySeries = "series"
	CategoryMusic  = "music"
	CategoryGames  = "games"
)

var categoryForums = map[string][]string{
	CategoryMovies: {"Кино, Видео и ТВ"},
	CategorySeries: {"Сериалы"},
	CategoryMusic: {
		"Музыка",
		"Рок-музыка",
		"Электронная музыка",
		"Популярная музыка",
		"Джазовая и Блюзовая музыка",
		"Hi-Res форматы, оцифровки",
	},
	CategoryGames: {"Игры"},
}

// ForumCategory returns the top-level dump section, without CDATA wrappers.
func ForumCategory(forumName string) string {
	name := strings.TrimSpace(forumName)
	name = strings.TrimPrefix(name, "<![CDATA[")
	name = strings.TrimSuffix(name, "]]>")
	if i := strings.Index(name, " - "); i >= 0 {
		return name[:i]
	}
	return name
}

// RecordCategory maps a dump forum to movies/series/music/games.
// Empty string means the torrent is outside those sections.
func RecordCategory(forumName string) string {
	top := ForumCategory(forumName)
	for cat, names := range categoryForums {
		for _, name := range names {
			if top == name {
				return cat
			}
		}
	}
	return ""
}

// ParseCategories splits a comma-separated -keep list.
func ParseCategories(s string) ([]string, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, nil
	}
	var out []string
	seen := map[string]struct{}{}
	for _, part := range strings.Split(s, ",") {
		cat := strings.ToLower(strings.TrimSpace(part))
		if cat == "" {
			continue
		}
		if _, ok := categoryForums[cat]; !ok {
			return nil, fmt.Errorf("unknown category %q, want movies, series, music, games", cat)
		}
		if _, ok := seen[cat]; ok {
			continue
		}
		seen[cat] = struct{}{}
		out = append(out, cat)
	}
	return out, nil
}

func keepCategory(forumName string, keep []string) bool {
	if len(keep) == 0 {
		return true
	}
	cat := RecordCategory(forumName)
	for _, want := range keep {
		if cat == want {
			return true
		}
	}
	return false
}

// categoryForumNames returns top-level dump section names for the given categories.
// Unknown categories are skipped.
func categoryForumNames(categories []string) []string {
	var names []string
	seen := map[string]struct{}{}
	for _, cat := range categories {
		for _, name := range categoryForums[cat] {
			if _, ok := seen[name]; ok {
				continue
			}
			seen[name] = struct{}{}
			names = append(names, name)
		}
	}
	return names
}
