package importpins

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"unicode/utf16"

	"golang.org/x/sys/windows"
)

// Mount-point reparse creation does not require the symlink privilege. Keep the
// test entirely in TempDir and close handles before the framework cleans it up.
func makeTestJunction(t *testing.T, link, target string) {
	t.Helper()
	if err := os.Mkdir(link, 0700); err != nil {
		t.Fatal(err)
	}
	sub := utf16.Encode([]rune(`\??\` + target))
	print := utf16.Encode([]rune(target))
	buf := make([]byte, 16+2*(len(sub)+len(print)+2))
	binary.LittleEndian.PutUint32(buf, windows.IO_REPARSE_TAG_MOUNT_POINT)
	binary.LittleEndian.PutUint16(buf[4:], uint16(len(buf)-8))
	binary.LittleEndian.PutUint16(buf[10:], uint16(len(sub)*2))
	binary.LittleEndian.PutUint16(buf[12:], uint16((len(sub)+1)*2))
	binary.LittleEndian.PutUint16(buf[14:], uint16(len(print)*2))
	for i, value := range append(append(append(sub, 0), print...), 0) {
		binary.LittleEndian.PutUint16(buf[16+2*i:], value)
	}
	name, err := windows.UTF16PtrFromString(link)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(name, windows.GENERIC_WRITE, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS|windows.FILE_FLAG_OPEN_REPARSE_POINT, 0)
	if err != nil {
		t.Fatal(err)
	}
	var done uint32
	err = windows.DeviceIoControl(h, windows.FSCTL_SET_REPARSE_POINT, &buf[0], uint32(len(buf)), nil, 0, &done, nil)
	closeErr := windows.CloseHandle(h)
	if err != nil || closeErr != nil {
		t.Fatal("create test junction", err, closeErr)
	}
}

func TestWindowsRejectsRootAncestorAndLeafReparse(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	if err := os.MkdirAll(filepath.Join(target, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(root, "junction")
	makeTestJunction(t, link, target)
	for _, path := range []string{link, filepath.Join(link, "nested")} {
		if d, err := openInstallationDirectory(supplyContext(t), path); err == nil {
			d.Close()
			t.Fatal("root/ancestor reparse accepted")
		}
	}
	d, err := openInstallationDirectory(supplyContext(t), root)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	for _, name := range []string{"junction", "target", "NUL"} {
		if r, err := d.OpenRegular(supplyContext(t), name); err == nil {
			r.Close()
			t.Fatal("nonregular/reparse accepted", name)
		}
	}
}

func TestWindowsComponentSwapNeverFollowsJunction(t *testing.T) {
	root := t.TempDir()
	target := filepath.Join(root, "target")
	if err := os.Mkdir(target, 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(target, "secret"), []byte("outside"), 0600); err != nil {
		t.Fatal(err)
	}
	d, err := openInstallationDirectory(supplyContext(t), root)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	link := filepath.Join(root, "link")
	makeTestJunction(t, link, target)
	plain := filepath.Join(root, "plain")
	if err := os.Mkdir(plain, 0700); err != nil {
		t.Fatal(err)
	}
	stop := make(chan struct{})
	var joined sync.WaitGroup
	joined.Add(1)
	go func() {
		defer joined.Done()
		for {
			select {
			case <-stop:
				return
			default:
			}
			_ = os.Rename(link, filepath.Join(root, "value"))
			_ = os.Rename(filepath.Join(root, "value"), link)
			_ = os.Rename(plain, filepath.Join(root, "value"))
			_ = os.Rename(filepath.Join(root, "value"), plain)
		}
	}()
	defer func() { close(stop); joined.Wait() }()
	for i := 0; i < 200; i++ {
		f, err := openWindowsComponent(d.(*localDirectory).file, "value", true)
		if err != nil {
			continue
		}
		if r, err := openWindowsComponent(f, "secret", false); err == nil {
			r.Close()
			f.Close()
			t.Fatal("followed swapped junction")
		}
		f.Close()
	}
}
