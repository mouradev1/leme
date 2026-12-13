package podfiles

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type entry struct {
	name, body string
	typ        byte
	link       string
}

func archive(t *testing.T, entries ...entry) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	tw := tar.NewWriter(&buf)
	for _, e := range entries {
		h := &tar.Header{Name: e.name, Typeflag: e.typ, Mode: 0o644, Size: int64(len(e.body)), Linkname: e.link}
		if e.typ == 0 {
			h.Typeflag = tar.TypeReg
		}
		if h.Typeflag != tar.TypeReg {
			h.Size = 0
		}
		if err := tw.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Size > 0 {
			_, _ = tw.Write([]byte(e.body))
		}
	}
	_ = tw.Close()
	return &buf
}

func read(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestExtractFolderIsConfinedAndSkipsLinks(t *testing.T) {
	dest := t.TempDir()
	a := archive(t,
		entry{name: "./conf/", typ: tar.TypeDir},
		entry{name: "./conf/app.yaml", body: "port: 8080"},
		entry{name: "./conf/sub/x.txt", body: "x"},
		entry{name: "./conf/../../escape.txt", body: "no"},
		entry{name: "/etc/passwd", body: "no"},
		entry{name: "./other/file", body: "no"},
		entry{name: "./conf/link", typ: tar.TypeSymlink, link: "/etc/passwd"},
		entry{name: "./conf/hard", typ: tar.TypeLink, link: "./conf/app.yaml"},
	)
	res, err := Extract(a, dest, "conf")
	if err != nil {
		t.Fatal(err)
	}
	if res.Path != filepath.Join(dest, "conf") || res.Files != 2 || res.Bytes != int64(len("port: 8080")+1) {
		t.Fatalf("%+v", res)
	}
	if read(t, filepath.Join(dest, "conf", "app.yaml")) != "port: 8080" || read(t, filepath.Join(dest, "conf", "sub", "x.txt")) != "x" {
		t.Fatal("content")
	}
	for _, p := range []string{"escape.txt", "conf/link", "conf/hard", "other", "etc"} {
		if _, err := os.Lstat(filepath.Join(dest, p)); err == nil {
			t.Fatalf("%s must not exist", p)
		}
	}
	if _, err := os.Lstat(filepath.Join(filepath.Dir(dest), "escape.txt")); err == nil {
		t.Fatal("escaped the destination")
	}
}

func TestExtractSingleFileGetsFreeName(t *testing.T) {
	dest := t.TempDir()
	if err := os.WriteFile(filepath.Join(dest, "dump.sql"), []byte("old"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := Extract(archive(t, entry{name: "./dump.sql", body: "new"}), dest, "dump.sql")
	if err != nil {
		t.Fatal(err)
	}
	if res.Path != filepath.Join(dest, "dump (2).sql") || read(t, res.Path) != "new" || read(t, filepath.Join(dest, "dump.sql")) != "old" {
		t.Fatalf("%+v", res)
	}
}

func TestExtractNothing(t *testing.T) {
	if _, err := Extract(archive(t, entry{name: "./other", body: "x"}), t.TempDir(), "conf"); err == nil {
		t.Fatal("empty copy accepted")
	}
	if _, err := Extract(archive(t), t.TempDir(), "../x"); err == nil {
		t.Fatal("bad top accepted")
	}
}

func TestRemoteParts(t *testing.T) {
	for in, want := range map[string]string{
		"/etc/app/conf.yaml": "/etc/app|./conf.yaml",
		"/tmp/-rf/":          "/tmp|./-rf",
		"/data":              "/|./data",
	} {
		d, b, err := remoteParts(in)
		if err != nil || d+"|"+b != want {
			t.Errorf("%s: %s|%s %v", in, d, b, err)
		}
	}
	for _, bad := range []string{"", "relative/x", "/", "/.."} {
		if _, _, err := remoteParts(bad); err == nil {
			t.Errorf("%q accepted", bad)
		}
	}
}

func TestPackRoundTrip(t *testing.T) {
	src := t.TempDir()
	_ = os.MkdirAll(filepath.Join(src, "site", "css"), 0o755)
	_ = os.WriteFile(filepath.Join(src, "site", "index.html"), []byte("<h1>"), 0o644)
	_ = os.WriteFile(filepath.Join(src, "site", "css", "a.css"), []byte("a{}"), 0o644)
	_ = os.WriteFile(filepath.Join(src, "notes.txt"), []byte("hi"), 0o644)
	_ = os.Symlink("/etc/passwd", filepath.Join(src, "site", "secret"))

	var buf bytes.Buffer
	res, err := Pack(&buf, []string{filepath.Join(src, "site"), filepath.Join(src, "notes.txt")})
	if err != nil || res.Files != 3 {
		t.Fatalf("%+v %v", res, err)
	}
	var names []string
	tr := tar.NewReader(bytes.NewReader(buf.Bytes()))
	for {
		h, err := tr.Next()
		if err != nil {
			break
		}
		names = append(names, h.Name)
	}
	got := strings.Join(names, ",")
	if got != "site/,site/css/,site/css/a.css,site/index.html,notes.txt" {
		t.Fatal(got)
	}
}
