package blockedlist

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestSearchInternationalizedDomains(t *testing.T) {
	dir := t.TempDir()
	bundled, err := catalogDomainASCII("магазин.рф")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "domains_all.lst"), []byte(bundled+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	prefix := "203.0.113.8/29"
	if err := os.WriteFile(filepath.Join(dir, "ipsum.lst"), []byte(prefix+"\n"), 0600); err != nil {
		t.Fatal(err)
	}
	personal, err := Personal(nil).Edit("пример.рф", false)
	if err != nil {
		t.Fatal(err)
	}
	index := new(Index)
	for _, tc := range []struct {
		query string
		want  string
		owned bool
	}{
		{"пример.рф", personal[0], true},
		{"  ПрИмЕр.РФ.  ", personal[0], true},
		{"рим", personal[0], true},
		{personal[0], personal[0], true},
		{"магазин.рф", bundled, false},
		{"газин", bundled, false},
		{"203.0.113.10", prefix, false},
	} {
		t.Run(tc.query, func(t *testing.T) {
			result := index.Search(dir, tc.query, personal)
			items, _ := result["items"].([]string)
			owners, _ := result["personal"].([]string)
			if len(items) != 1 || items[0] != tc.want || slices.Contains(owners, tc.want) != tc.owned {
				t.Fatalf("search returned items=%v, personal=%v, want %q (personal=%t)", items, owners, tc.want, tc.owned)
			}
		})
	}
}
