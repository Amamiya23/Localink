package sharequeue

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"testing"
	"time"
)

func TestShareManifestRoundTrip(t *testing.T) {
	root := t.TempDir()
	for _, tc := range []struct {
		name, fixture string
		size          int64
	}{
		{"text", `{"version":1,"text":"你好 https://example.com","files":[]}`, 0},
		{"staged", `{"version":1,"text":"","files":[{"kind":"staged","name":"image.png","mime":"image/png","path":"local-file"}]}`, maxStaged},
		{"bookmark", `{"version":1,"text":"","files":[{"kind":"bookmark","name":"movie.mov","mime":"video/quicktime","size":20971521,"locator":"bookmark://AAECAw=="}]}`, maxStaged + 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			dir := filepath.Join(root, tc.name)
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			var queued manifest
			if err := json.Unmarshal([]byte(tc.fixture), &queued); err != nil {
				t.Fatal(err)
			}
			if tc.name == "staged" {
				path := filepath.Join(dir, queued.Files[0].Path)
				writeStaged(t, path, tc.size, &queued.Files[0])
			}
			raw, err := json.Marshal(queued)
			if err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, manifestName), raw, 0o600); err != nil {
				t.Fatal(err)
			}
			payloads, err := Consume(root)
			if err != nil || len(payloads) != 1 {
				t.Fatalf("consume: %+v, %v", payloads, err)
			}
			payload := payloads[0]
			switch tc.name {
			case "text":
				if payload.Text != queued.Text || len(payload.Files) != 0 {
					t.Fatal(payload)
				}
			case "staged":
				if file := payload.Files[0]; !file.Temporary || file.Name != "image.png" || file.Locator != filepath.Join(dir, "local-file") {
					t.Fatal(file)
				}
			case "bookmark":
				if file := payload.Files[0]; file.Temporary || file.Locator != queued.Files[0].Locator {
					t.Fatal(file)
				}
			}
			if again, err := Consume(root); len(again) != 0 || err != nil {
				t.Fatalf("consumed twice: %+v, %v", again, err)
			}
		})
	}
}

func TestShareQueueRejectsCorruptionAndCleansExpiredStaging(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"expired", "bad", "good"} {
		dir := filepath.Join(root, name)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		var queued manifest
		switch name {
		case "expired", "bad":
			queued = manifest{Version: 1, Files: []attachment{{Kind: "staged", Name: "a", MIME: "image/png", Path: "a"}}}
			writeStaged(t, filepath.Join(dir, "a"), 1024, &queued.Files[0])
			if name == "bad" {
				queued.Files[0].SHA256 = "invalid"
			}
		case "good":
			queued = manifest{Version: 1, Text: "still available"}
		}
		data, err := json.Marshal(queued)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, manifestName), data, 0o600); err != nil {
			t.Fatal(err)
		}
		if name == "expired" {
			old := time.Now().Add(-expiry - time.Hour)
			if err := os.Chtimes(dir, old, old); err != nil {
				t.Fatal(err)
			}
		}
	}
	items, err := Consume(root)
	if err == nil || len(items) != 1 || items[0].Text != "still available" {
		t.Fatalf("consume: %+v %v", items, err)
	}
	if dirs, err := os.ReadDir(root); err != nil || len(dirs) != 0 {
		t.Fatalf("remaining directories: %+v %v", dirs, err)
	}
}

func TestShareQueueRejectsOversizedStagingAndTraversal(t *testing.T) {
	raw := `{"version":1,"text":"","files":[{"kind":"staged","name":"a","mime":"image/png","size":%d,"path":%q,"sha256":"invalid"}]}`
	for _, test := range []struct {
		size int64
		path string
	}{{maxStaged + 1, "a"}, {0, "../a"}} {
		if _, err := parse(t.TempDir(), []byte(fmt.Sprintf(raw, test.size, test.path))); err == nil {
			t.Fatalf("accepted %v", test)
		}
	}
}

func TestSwiftShareQueueRoundTrip(t *testing.T) {
	swift, err := exec.LookPath("swiftc")
	if err != nil {
		t.Skip("swiftc is needed to exercise the Swift encoder")
	}
	dir := t.TempDir()
	var staged attachment
	writeStaged(t, filepath.Join(dir, "media"), 4, &staged)
	main := filepath.Join(dir, "main.swift")
	fixture := fmt.Sprintf(`import Foundation
let version = LocalinkShareManifest.schemaVersion
let text = LocalinkShareManifest(version: version, text: "你好 https://example.com", files: [])
let staged = LocalinkShareManifest.Attachment(kind: .staged, name: "image.png", mime: "image/png", size: 4, path: "media", sha256: %q, locator: nil)
let bookmark = LocalinkShareManifest.Attachment(kind: .bookmark, name: "video.mov", mime: "video/quicktime", size: 20971521, path: nil, sha256: nil, locator: "bookmark://AAECAw==")
let cases = [text, LocalinkShareManifest(version: version, text: "", files: [staged]), LocalinkShareManifest(version: version, text: "", files: [bookmark])]
FileHandle.standardOutput.write(try JSONEncoder().encode(cases))
`, staged.SHA256)
	if err := os.WriteFile(main, []byte(fixture), 0o600); err != nil {
		t.Fatal(err)
	}
	schema, err := filepath.Abs("../../ios/ShareQueueFormat.swift")
	if err != nil {
		t.Fatal(err)
	}
	name := "queue-encode"
	if runtime.GOOS == "windows" {
		name += ".exe"
	}
	program := filepath.Join(dir, name)
	if output, err := exec.CommandContext(t.Context(), swift, schema, main, "-o", program).CombinedOutput(); err != nil {
		t.Fatalf("swiftc: %v\n%s", err, output)
	}
	output, err := exec.CommandContext(t.Context(), program).Output()
	if err != nil {
		t.Fatal(err)
	}
	var manifests []json.RawMessage
	if err := json.Unmarshal(output, &manifests); err != nil || len(manifests) != 3 {
		t.Fatalf("Swift output: %s %v", output, err)
	}
	for i, raw := range manifests {
		payload, err := parse(dir, raw)
		if err != nil {
			t.Fatalf("case %d: %v", i, err)
		}
		switch i {
		case 0:
			if payload.Text != "你好 https://example.com" || len(payload.Files) != 0 {
				t.Fatal(payload)
			}
		case 1:
			if len(payload.Files) != 1 || !payload.Files[0].Temporary || payload.Files[0].Locator != filepath.Join(dir, "media") {
				t.Fatal(payload)
			}
		case 2:
			if len(payload.Files) != 1 || payload.Files[0].Temporary || payload.Files[0].Locator != "bookmark://AAECAw==" {
				t.Fatal(payload)
			}
		}
	}
}

func writeStaged(t *testing.T, path string, size int64, item *attachment) {
	t.Helper()
	file, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	if err := file.Truncate(size); err != nil {
		t.Fatal(err)
	}
	hash := sha256.New()
	if _, err := io.Copy(hash, file); err != nil {
		t.Fatal(err)
	}
	item.Size, item.SHA256 = size, hex.EncodeToString(hash.Sum(nil))
}
