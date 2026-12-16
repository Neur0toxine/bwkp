package cli

import (
	"bytes"
	"encoding/base64"
	"flag"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSessionSelection(t *testing.T) {
	var output bytes.Buffer
	c := New(&output, &output)
	if err := c.writeSession([]byte(`{"endpoints":{"vaultUrl":"https://vault.bitwarden.com"}}`), []byte("fixture")); err != nil {
		t.Fatal(err)
	}
	value := strings.TrimPrefix(strings.SplitN(output.String(), "\n", 2)[0], "Session: ")
	if output.String() != "Session: "+value+"\nPass it via BWKP_SESSION environment variable or via --session argument.\n" {
		t.Fatal("unexpected output")
	}
	for _, test := range []struct {
		name, env    string
		args         []string
		resume, fail bool
	}{
		{"environment", value, nil, true, false},
		{"flag", "broken", []string{"--session", value}, true, false},
		{"server", value, []string{"--server", "https://vault.bitwarden.com/"}, true, false},
		{"region", value, []string{"--region", "us", "--session", value}, true, false},
		{"missing session", "", []string{"--region", "us"}, false, true},
		{"fresh", value, []string{"--email", "user", "--region", "us", "--session", "broken"}, false, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Setenv("BWKP_SESSION", test.env)
			flags := flag.NewFlagSet("export", flag.ContinueOnError)
			a := registerAuth(flags, true)
			if err := flags.Parse(test.args); err != nil {
				t.Fatal(err)
			}
			if err := a.selectMode(flags); (err != nil) != test.fail || a.resume != test.resume {
				t.Fatal("wrong authentication mode")
			}
			if !test.resume {
				return
			}
			login, creds, err := a.read("", false)
			if err != nil || string(login.SessionData) != `{"endpoints":{"vaultUrl":"https://vault.bitwarden.com"}}` || string(creds.Password) != "fixture" || login.MasterPassword != nil {
				t.Fatal("session was not restored")
			}
			path := filepath.Join(t.TempDir(), "override")
			if err := os.WriteFile(path, []byte("other"), 0600); err != nil {
				t.Fatal(err)
			}
			a.databasePasswordFile = path
			_, creds, err = a.read("", false)
			if err != nil || string(creds.Password) != "other" {
				t.Fatal("override ignored")
			}
			_, creds, err = a.read(path, true)
			if err != nil || len(creds.Password) != 0 || string(creds.KeyFile) != "other" {
				t.Fatal("key-only mode ignored")
			}
		})
	}
}

func TestSessionErrors(t *testing.T) {
	t.Setenv("BWKP_SESSION", "invalid-secret")
	for _, args := range [][]string{{"export", "--output", "file", "--no-progress"}, {"import", "--input", "file", "--no-progress"}} {
		var output bytes.Buffer
		err := New(&output, &output).Run(t.Context(), args)
		if err == nil || !strings.Contains(err.Error(), "bwkp login") || strings.Contains(err.Error(), "invalid-secret") || output.Len() != 0 {
			t.Fatal("expected sanitized session error without prompts or progress")
		}
	}
	for _, raw := range []string{`{}`, `{"Version":2,"State":"e30=","Database":"YQ=="}`, `{"Version":1,"State":"e30="}`} {
		if _, err := decodeSession(base64.StdEncoding.EncodeToString([]byte(raw))); err == nil {
			t.Fatal("accepted invalid envelope")
		}
	}
}

func TestSessionTargetForBothTransfers(t *testing.T) {
	var output bytes.Buffer
	c := New(&output, &output)
	if err := c.writeSession([]byte(`{"endpoints":{"vaultUrl":"https://vault.bitwarden.com"}}`), []byte("fixture")); err != nil {
		t.Fatal(err)
	}
	value := strings.Fields(output.String())[1]
	t.Setenv("BWKP_SESSION", value)
	for _, cmd := range [][]string{{"export", "--output", "file"}, {"import", "--input", "file"}} {
		for _, opts := range [][]string{{"--server", "https://example.test"}, {"--region", "eu", "--session", value}} {
			err := c.Run(t.Context(), append(cmd, opts...))
			if err == nil || !strings.Contains(err.Error(), "session does not match") {
				t.Fatalf("%s: expected session target mismatch, got %v", cmd[0], err)
			}
		}
	}
}
