package importpins

import (
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
)

func TestLinuxNoFollowAndNonRegularFiles(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	if err := os.MkdirAll(filepath.Join(target, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "value"), []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	if d, err := openInstallationDirectory(supplyContext(t), link); err == nil {
		d.Close()
		t.Fatal("root symlink accepted")
	}
	if d, err := openInstallationDirectory(supplyContext(t), filepath.Join(link, "nested")); err == nil {
		d.Close()
		t.Fatal("ancestor symlink accepted")
	}
	d, err := openInstallationDirectory(supplyContext(t), root)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	if err := os.Symlink(filepath.Join(target, "value"), filepath.Join(root, "leaf")); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(filepath.Join(root, "fifo"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"leaf", "fifo", "target"} {
		if r, err := d.OpenRegular(supplyContext(t), name); err == nil {
			r.Close()
			t.Fatal("nonregular accepted", name)
		}
	}
}

func TestLinuxLeafSwapNeverReadsSymlinkTarget(t *testing.T) {
	root := t.TempDir()
	dir := filepath.Join(root, "source")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(root, "outside")
	if err := os.WriteFile(out, []byte("secret"), 0600); err != nil {
		t.Fatal(err)
	}
	d, err := openInstallationDirectory(supplyContext(t), dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	stop := make(chan struct{})
	var joined sync.WaitGroup
	joined.Add(1)
	go func() {
		defer joined.Done()
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			tmp := filepath.Join(dir, "swap")
			_ = os.Remove(tmp)
			if i%2 == 0 {
				_ = os.WriteFile(tmp, []byte("safe"), 0600)
			} else {
				_ = os.Symlink(out, tmp)
			}
			_ = os.Rename(tmp, filepath.Join(dir, "value"))
		}
	}()
	defer func() { close(stop); joined.Wait() }()
	for i := 0; i < 200; i++ {
		r, err := d.OpenRegular(supplyContext(t), "value")
		if err != nil {
			continue
		}
		raw, err := readInstallation(supplyContext(t), r, 100)
		if err == nil && raw != "safe" {
			t.Fatal("followed swapped symlink", raw)
		}
	}
}
