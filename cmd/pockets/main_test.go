package main

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/The-Pulse-Engine/Empty-Pockets/testdata/gen"
)

func run(args ...string) (code int, stdout, stderr string) {
	var out, errOut bytes.Buffer
	code = cli(context.Background(), args, &out, &errOut)
	return code, out.String(), errOut.String()
}

func folder(t *testing.T, files map[string][]byte) string {
	t.Helper()
	dir := t.TempDir()
	for name, b := range files {
		if err := os.WriteFile(filepath.Join(dir, name), b, 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestUsage(t *testing.T) {
	for _, args := range [][]string{{}, {"nothing"}, {"show"}, {"show", "--wrong", "a"}, {"empty", "--accept-changes", "--reject-changes", "a"}, {"formats", "a"}, {"open", "a"}, {"open", "--port", "70000"}} {
		if code, _, stderr := run(args...); code != 2 || stderr == "" {
			t.Errorf("%v: code %d, stderr %q", args, code, stderr)
		}
	}
	for _, args := range [][]string{{"--help"}, {"show", "-h"}, {"empty", "--help"}, {"--version"}, {"formats"}, {"open", "-h"}} {
		if code, _, _ := run(args...); code != 0 {
			t.Errorf("%v: code %d", args, code)
		}
	}
}

func TestShowEmptyCheck(t *testing.T) {
	dir := folder(t, map[string][]byte{"photo.jpg": gen.SecretJPEG(6)})
	photo := filepath.Join(dir, "photo.jpg")
	clean := filepath.Join(dir, "photo.clean.jpg")

	if code, out, _ := run("show", photo); code != 0 || !strings.Contains(out, "GPS position") || !strings.Contains(out, "19.2183, 72.9781") {
		t.Fatalf("show: code %d, output %s", code, out)
	}
	code, out, _ := run("check", photo)
	if code != 1 || !strings.Contains(out, "jpeg.exif.gps") {
		t.Fatalf("check: code %d, output %s", code, out)
	}
	if strings.Contains(out, "19.2183") || strings.Contains(out, gen.Canary) {
		t.Fatalf("check prints a private value: %s", out)
	}
	if code, out, stderr := run("empty", photo); code != 0 || !strings.Contains(out, "[stays]") {
		t.Fatalf("empty: code %d, output %s%s", code, out, stderr)
	}
	if code, out, _ := run("check", clean); code != 0 || out != "" {
		t.Fatalf("check of the clean copy: code %d, output %s", code, out)
	}
	if code, _, stderr := run("empty", photo); code != 1 || !strings.Contains(stderr, "exists") {
		t.Fatalf("second empty: code %d, stderr %s", code, stderr)
	}
}

func TestCheckFailsOnAFileItCannotRead(t *testing.T) {
	dir := folder(t, map[string][]byte{"bad.jpg": gen.PlainJPEG()[:200], "notes.txt": []byte("text")})
	if code, _, stderr := run("check", dir); code != 1 || !strings.Contains(stderr, "damaged") {
		t.Fatalf("damaged file: code %d, stderr %s", code, stderr)
	}
	if code, _, _ := run("check", filepath.Join(dir, "notes.txt")); code != 0 {
		t.Fatalf("file with no known format: code %d", code)
	}
	if code, _, _ := run("empty", filepath.Join(dir, "notes.txt")); code != 1 {
		t.Fatalf("empty on a file with no known format: code %d", code)
	}
}

func TestShowJSON(t *testing.T) {
	dir := folder(t, map[string][]byte{"a.jpg": gen.SecretJPEG(6), "b.jpg": gen.PlainJPEG(), "c.txt": []byte("text")})
	_, out, _ := run("show", dir, "--json")
	var files []struct {
		File    string
		Leaks   bool
		Skipped string
	}
	if err := json.Unmarshal([]byte(out), &files); err != nil {
		t.Fatalf("%v in %s", err, out)
	}
	if len(files) != 3 || !files[0].Leaks || files[1].Leaks || files[2].Skipped == "" {
		t.Fatalf("files = %+v", files)
	}
	if _, out, _ := run("show", "--json", t.TempDir()); json.Unmarshal([]byte(out), &files) != nil || len(files) != 0 {
		t.Fatalf("an empty folder gives %q", out)
	}
}

func TestPathsAfterTwoDashes(t *testing.T) {
	t.Chdir(folder(t, map[string][]byte{"-photo.jpg": gen.PlainJPEG()}))
	if code, _, stderr := run("show", "--", "-photo.jpg"); code != 0 {
		t.Fatalf("code %d, stderr %s", code, stderr)
	}
}

func TestLongPathsKeepFilename(t *testing.T) {
	name := strings.Repeat("a", 205) + ".jpg"
	dir := folder(t, map[string][]byte{name: gen.SecretJPEG(6)})
	photo := filepath.Join(dir, name)
	for _, command := range []string{"show", "check", "empty"} {
		_, out, stderr := run(command, photo)
		if !strings.Contains(out, name) {
			t.Errorf("%s lost the input name: %s%s", command, out, stderr)
		}
		if command == "empty" && !strings.Contains(out, strings.TrimSuffix(name, ".jpg")+".clean.jpg") {
			t.Errorf("missing output name: %s", out)
		}
	}
	_, _, stderr := run("empty", photo)
	if !strings.Contains(stderr, name) {
		t.Errorf("missing name in error: %s", stderr)
	}
}
