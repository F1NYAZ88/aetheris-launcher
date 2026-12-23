package launcher

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
)

func TestCommunityServer(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "servers.dat")
	other := "\x08\x00\x02ip\x00\x0bexample.org\x0b\x00\x03mod\x00\x00\x00\x01abcd\x00"
	prefix := "\x0a\x00\x00\x09\x00\x07servers\x0a\x00\x00\x00"
	suffix := "\x03\x00\x01x1234\x00"
	match := "\x08\x00\x02ip\x00\x15159.194.243.222:25565\x00"
	for _, input := range []string{"", "\x0a\x00\x00\x00", prefix + "\x01" + other + suffix, prefix + "\x03" + match + other + match + suffix} {
		if err := os.WriteFile(path, []byte(input), 0600); err != nil {
			t.Fatal(err)
		}
		if err := ensureCommunityServer(dir); err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(path)
		if bytes.Count(got, []byte("159.194.243.222")) != 1 || !bytes.Contains(got, []byte("Aetheris")) {
			t.Fatalf("%q", got)
		}
		if len(input) > 4 && (!bytes.Contains(got, []byte(other)) || !bytes.HasSuffix(got, []byte(suffix)) || !bytes.HasPrefix(got, []byte(prefix+"\x02"))) {
			t.Fatalf("%q", got)
		}
		if err := ensureCommunityServer(dir); err != nil {
			t.Fatal(err)
		}
		twice, _ := os.ReadFile(path)
		if !bytes.Equal(got, twice) {
			t.Fatal("not idempotent")
		}
	}
	bad := []byte(prefix + "\x01\x09")
	os.WriteFile(path, bad, 0600)
	if ensureCommunityServer(dir) == nil {
		t.Fatal("accepted corrupt list")
	}
	if got, _ := os.ReadFile(path); !bytes.Equal(got, bad) {
		t.Fatal("overwritten")
	}
}

func TestPromoteQuickPlay(t *testing.T) {
	const prefix = "\x0a\x00\x00\x09\x00\x07servers\x0a\x00\x00\x00\x02"
	const hidden = "\x01\x00\x06hidden"
	const addr = "\x08\x00\x02ip\x00\x0f159.194.243.222"
	const other = "\x08\x00\x02ip\x00\x15159.194.243.222:25577" + hidden + "\x01\x00"
	got, err := serverList([]byte(prefix + hidden + "\x01\x08\x00\x04name\x00\x03Old" + addr + "\x00" + other + "\x00"))
	if err != nil || string(got) != prefix+hidden+"\x00\x08\x00\x04name\x00\x08Aetheris"+addr+"\x00"+other+"\x00" {
		t.Fatalf("%q %v", got, err)
	}
}
