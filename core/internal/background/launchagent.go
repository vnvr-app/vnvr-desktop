package background

import (
	"bytes"
	"encoding/xml"
	"errors"
	"os"
	"path/filepath"
	"strings"
)

// LaunchAgent starts the core at login on macOS
// (~/Library/LaunchAgents/<Label>.plist). It is only installed for a core
// inside an app bundle, so a development build never registers itself.
// The agent is not loaded right away: the running core keeps going, and
// launchd starts it at the next login.
type LaunchAgent struct {
	Label   string   // app.vnvr.core
	Dir     string   // ~/Library/LaunchAgents
	Args    []string // the core and its arguments
	DataDir string
}

func (l LaunchAgent) path() string { return filepath.Join(l.Dir, l.Label+".plist") }

func (l LaunchAgent) bundled() bool {
	return len(l.Args) > 0 && strings.Contains(l.Args[0], ".app/Contents/MacOS/")
}

func (l LaunchAgent) Mode() string {
	if _, err := os.Stat(l.path()); err == nil {
		return ModeLogin
	}
	return ModeApp
}

func (l LaunchAgent) Set(on bool) error {
	if err := setFlag(l.DataDir, on); err != nil {
		return err
	}
	if !on {
		// Removing the file is enough: launchd does not start it at the next
		// login. It is not booted out now, which would stop this very core.
		if err := os.Remove(l.path()); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
		return nil
	}
	if !l.bundled() {
		return nil
	}
	if err := os.MkdirAll(l.Dir, 0o755); err != nil {
		return err
	}
	b, err := l.plist()
	if err != nil {
		return err
	}
	return os.WriteFile(l.path(), b, 0o644)
}

// plist renders the agent: run at load, restart after a crash but not
// after a normal stop, stdin from /dev/null.
func (l LaunchAgent) plist() ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(xml.Header)
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n")
	b.WriteString("<plist version=\"1.0\">\n<dict>\n")
	key := func(k string) { b.WriteString("\t<key>" + k + "</key>\n") }
	str := func(indent, s string) error {
		b.WriteString(indent + "<string>")
		if err := xml.EscapeText(&b, []byte(s)); err != nil {
			return err
		}
		b.WriteString("</string>\n")
		return nil
	}
	key("Label")
	if err := str("\t", l.Label); err != nil {
		return nil, err
	}
	key("ProgramArguments")
	b.WriteString("\t<array>\n")
	for _, a := range l.Args {
		if err := str("\t\t", a); err != nil {
			return nil, err
		}
	}
	b.WriteString("\t</array>\n")
	key("RunAtLoad")
	b.WriteString("\t<true/>\n")
	key("KeepAlive")
	b.WriteString("\t<dict>\n\t\t<key>SuccessfulExit</key>\n\t\t<false/>\n\t</dict>\n")
	key("ProcessType")
	b.WriteString("\t<string>Background</string>\n")
	key("StandardInPath")
	b.WriteString("\t<string>/dev/null</string>\n")
	b.WriteString("</dict>\n</plist>\n")
	return b.Bytes(), nil
}
