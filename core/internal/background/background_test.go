package background

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLaunchAgent(t *testing.T) {
	tmp := t.TempDir()
	data := filepath.Join(tmp, "data")
	_ = os.MkdirAll(data, 0o700)
	l := LaunchAgent{
		Label: "app.vnvr.core", Dir: filepath.Join(tmp, "LaunchAgents"), DataDir: data,
		Args: []string{"/Applications/VNVR.app/Contents/MacOS/vnvr-core", "--data-dir", "/Users/x/Library/Application Support/VNVR & co", "--log-file"},
	}
	if l.Mode() != ModeApp {
		t.Fatal("installed before Set")
	}
	if err := l.Set(true); err != nil {
		t.Fatal(err)
	}
	if l.Mode() != ModeLogin {
		t.Fatal("not installed")
	}
	b, _ := os.ReadFile(l.path())
	for _, want := range []string{"<string>app.vnvr.core</string>", "VNVR &amp; co", "<key>RunAtLoad</key>", "<key>SuccessfulExit</key>"} {
		if !strings.Contains(string(b), want) {
			t.Fatalf("plist lacks %q:\n%s", want, b)
		}
	}
	if _, err := os.Stat(filepath.Join(data, FlagFile)); err != nil {
		t.Fatal("no keep-running flag")
	}
	if err := l.Set(false); err != nil {
		t.Fatal(err)
	}
	if l.Mode() != ModeApp {
		t.Fatal("still installed")
	}
	if _, err := os.Stat(filepath.Join(data, FlagFile)); !os.IsNotExist(err) {
		t.Fatal("flag kept")
	}
}

func TestDevBuildNeverInstalls(t *testing.T) {
	tmp := t.TempDir()
	l := LaunchAgent{Label: "app.vnvr.core", Dir: filepath.Join(tmp, "LA"), DataDir: tmp, Args: []string{"/tmp/vnvr-core"}}
	if err := l.Set(true); err != nil {
		t.Fatal(err)
	}
	if l.Mode() != ModeApp {
		t.Fatal("a development core registered itself")
	}
	if _, err := os.Stat(filepath.Join(tmp, FlagFile)); err != nil {
		t.Fatal("the flag is still written for the app")
	}
}
