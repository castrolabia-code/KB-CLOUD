package files

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func paths(items []Entry) string {
	var out []string
	for _, e := range items {
		out = append(out, e.Path)
	}
	return strings.Join(out, ",")
}

func TestSearch(t *testing.T) {
	f := setup(t)
	f.write(f.pathA, "Fotos/Playa 2024.JPG", "aaaa")
	f.write(f.pathA, "Fotos/sierra.png", "aaaaaaaaaa")
	f.write(f.pathA, "Docs/factura playa.pdf", "a")
	f.write(f.pathA, "Docs/notas.txt", "aaaaaaaaaaaaaaaaaaaa")
	f.write(f.pathA, "Privado/playa secreta.jpg", "a")
	if err := os.Mkdir(filepath.Join(f.pathA, "Fotos", "playa vieja"), 0o755); err != nil {
		t.Fatal(err)
	}
	old := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	_ = os.Chtimes(filepath.Join(f.pathA, "Docs", "notas.txt"), old, old)
	// Something in the trash must never be found.
	f.write(f.pathA, "borrar playa.txt", "x")
	if _, err := f.svc.Trash(f.ctx, f.admin, f.areaA.ID, "borrar playa.txt"); err != nil {
		t.Fatal(err)
	}
	find := func(a Actor, rel string, q SearchQuery) string {
		t.Helper()
		r, err := f.svc.Search(f.ctx, a, f.areaA.ID, rel, q)
		if err != nil {
			t.Fatal(err)
		}
		return paths(r.Items)
	}
	sorted := func(s string) string {
		p := strings.Split(s, ",")
		for i := range p {
			for j := i + 1; j < len(p); j++ {
				if p[j] < p[i] {
					p[i], p[j] = p[j], p[i]
				}
			}
		}
		return strings.Join(p, ",")
	}
	if got := sorted(find(f.admin, "", SearchQuery{Name: "PLAYA"})); got != "Docs/factura playa.pdf,Fotos/Playa 2024.JPG,Fotos/playa vieja,Privado/playa secreta.jpg" {
		t.Fatalf("name: %s", got)
	}
	if got := sorted(find(f.admin, "", SearchQuery{Name: "playa", Kind: "image"})); got != "Fotos/Playa 2024.JPG,Privado/playa secreta.jpg" {
		t.Fatalf("kind: %s", got)
	}
	if got := find(f.admin, "", SearchQuery{Name: "*.txt"}); got != "Docs/notas.txt" {
		t.Fatalf("pattern: %s", got)
	}
	if got := sorted(find(f.admin, "", SearchQuery{Exts: []string{"PNG", ".pdf"}})); got != "Docs/factura playa.pdf,Fotos/sierra.png" {
		t.Fatalf("ext: %s", got)
	}
	if got := sorted(find(f.admin, "", SearchQuery{MinSize: 5, MaxSize: 15})); got != "Fotos/sierra.png" {
		t.Fatalf("size: %s", got)
	}
	if got := find(f.admin, "", SearchQuery{Before: time.Date(2021, 1, 1, 0, 0, 0, 0, time.UTC), Kind: "document"}); got != "Docs/notas.txt" {
		t.Fatalf("date: %s", got)
	}
	if got := find(f.admin, "", SearchQuery{Kind: "folder", Name: "vieja"}); got != "Fotos/playa vieja" {
		t.Fatalf("folder: %s", got)
	}
	for _, bad := range []SearchQuery{{Kind: "exe"}, {MinSize: 10, MaxSize: 5}, {Name: "[a*"}} {
		if _, err := f.svc.Search(f.ctx, f.admin, f.areaA.ID, "", bad); !errors.Is(err, ErrInvalidSearch) {
			t.Fatalf("invalid %+v: %v", bad, err)
		}
	}
	// A user with a grant on Fotos only finds things there, and nothing at the root.
	if _, err := f.svc.SetGrant(f.ctx, f.admin, f.areaA.ID, f.user.ID, "Fotos", "read"); err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.Search(f.ctx, f.user, f.areaA.ID, "", SearchQuery{Name: "playa"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("root without access: %v", err)
	}
	if got := sorted(find(f.user, "Fotos", SearchQuery{Name: "playa"})); got != "Fotos/Playa 2024.JPG,Fotos/playa vieja" {
		t.Fatalf("granted: %s", got)
	}
}

func TestDuplicates(t *testing.T) {
	f := setup(t)
	big := strings.Repeat("0123456789abcdef", 8192) // 128 KiB: confirmed by a full hash
	f.write(f.pathA, "Fotos/a.jpg", big)
	f.write(f.pathA, "Copia/a (1).jpg", big)
	f.write(f.pathA, "Copia/otro nombre.jpg", big)
	f.write(f.pathA, "Fotos/casi.jpg", big[:len(big)-1]+"X") // same size and head, different tail
	f.write(f.pathA, "Docs/x.txt", "hola")
	f.write(f.pathA, "Docs/y.txt", "hola")
	f.write(f.pathA, "Docs/a.jpg", "same name, different content")
	f.write(f.pathA, "Docs/vacio1", "")
	f.write(f.pathA, "Docs/vacio2", "")
	var last, total int64
	rep, err := f.svc.Duplicates(f.ctx, f.admin, f.areaA.ID, "", 0, func(d, t int64) { last, total = d, t })
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Groups) != 2 {
		t.Fatalf("groups: %+v", rep.Groups)
	}
	g := rep.Groups[0]
	if paths(g.Items) != "Copia/a (1).jpg,Copia/otro nombre.jpg,Fotos/a.jpg" || g.Size != int64(len(big)) || len(g.Hash) != 64 {
		t.Fatalf("big group: %+v", g)
	}
	if paths(rep.Groups[1].Items) != "Docs/x.txt,Docs/y.txt" {
		t.Fatalf("small group: %+v", rep.Groups[1])
	}
	if rep.Reclaimable != 2*int64(len(big))+4 || rep.Files != 9 || last != total || total == 0 {
		t.Fatalf("report: %+v progress %d/%d", rep, last, total)
	}
	// minSize skips small files; nothing was deleted.
	rep, _ = f.svc.Duplicates(f.ctx, f.admin, f.areaA.ID, "", 1000, nil)
	if len(rep.Groups) != 1 || !exists(f.pathA, "Copia/a (1).jpg") {
		t.Fatalf("minSize: %+v", rep.Groups)
	}
	if _, err := f.svc.Duplicates(f.ctx, f.user, f.areaA.ID, "", 0, nil); !errors.Is(err, ErrNotFound) {
		t.Fatalf("no access: %v", err)
	}
}
