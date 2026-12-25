package s3client

import (
	"strings"
	"testing"
)

func TestCacheControlPublico(t *testing.T) {
	_, preview := AlbumPhotoKeys(7, "abc", "png")
	for _, key := range []string{preview, "uploads/abc/preview.jpg"} {
		if cc := cacheControlPublico(key); !strings.Contains(cc, "immutable") {
			t.Errorf("%s: %q deveria ser imutável", key, cc)
		}
	}
	for _, key := range []string{"albums/7/cover.jpg", "profiles/7/avatar.jpg"} {
		if cc := cacheControlPublico(key); strings.Contains(cc, "immutable") {
			t.Errorf("%s é regravado na mesma key e não pode ser imutável: %q", key, cc)
		}
	}
}

func TestCapaNaoEAdivinhavel(t *testing.T) {
	a, b := NovaCapaKey(7), NovaCapaKey(7)
	if a == b || CapaAntiga(a) || !strings.HasPrefix(a, "albums/7/cover-") {
		t.Errorf("keys %q e %q", a, b)
	}
	if !CapaAntiga("albums/7/cover.jpg") {
		t.Error("formato antigo não reconhecido")
	}
}
