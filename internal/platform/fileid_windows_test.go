package platform

import (
	"os"
	"path/filepath"
	"regexp"
	"testing"

	"golang.org/x/sys/windows"
)

func TestWindowsFileIDAndFreeSpace(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "before.txt")
	if err := os.WriteFile(path, []byte("Localink"), 0o600); err != nil {
		t.Fatal(err)
	}
	file, err := os.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	var filesystem [32]uint16
	err = windows.GetVolumeInformationByHandle(windows.Handle(file.Fd()), nil, 0, nil, nil, nil, &filesystem[0], uint32(len(filesystem)))
	file.Close()
	if err != nil {
		t.Fatal(err)
	}
	fsName := windows.UTF16ToString(filesystem[:])
	if fsName != "NTFS" {
		t.Skipf("NTFS FileIndex test requires an NTFS volume, got %s", fsName)
	}
	id, err := FileID(path)
	if err != nil || !regexp.MustCompile(`^[0-9a-f]{8}:[0-9a-f]{16}$`).MatchString(id) {
		t.Fatalf("FileID = %q, %v", id, err)
	}
	newPath := filepath.Join(dir, "after.txt")
	if err := os.Rename(path, newPath); err != nil {
		t.Fatal(err)
	}
	if got, err := FileID(newPath); err != nil || got != id {
		t.Fatalf("FileIndex changed across rename: %q, %v", got, err)
	}
	if _, err := FileID(path); !os.IsNotExist(err) {
		t.Fatalf("old file path: %v", err)
	}
	free, err := FreeSpaceBytes(dir)
	if err != nil || free == 0 {
		t.Fatalf("available disk bytes: %d, %v", free, err)
	}
	t.Logf("%s FileIndex survived rename; %d bytes available", fsName, free)
}
