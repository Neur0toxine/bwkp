package e2e

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func (e *testEnvironment) reusableSession(t *testing.T, email string) string {
	t.Helper()
	args := []string{"login", "--server", e.server, "--email", email, "--master-password-file", e.masterFile, "--database-password-file", e.databaseFile}
	if email == sourceEmail {
		args = append(args, "--totp-file", e.totpFile)
	}
	out, err := e.command(t, nil, nil, filepath.Join(e.root, "dist", "bwkp"), args...)
	if err != nil {
		t.Fatalf("login: %v", err)
	}
	value, ok := strings.CutPrefix(out, "Session: ")
	value, end := strings.CutSuffix(value, "\nPass it via BWKP_SESSION environment variable or via --session argument.\n")
	if !ok || !end || value == "" {
		t.Fatal("unexpected session output")
	}
	return value
}

// Simulate the passage of time without waiting for the server's access token TTL.
func expiredSession(t *testing.T, value string, rejected bool) string {
	t.Helper()
	var envelope struct {
		Version         int
		State, Database []byte
	}
	raw, err := base64.StdEncoding.DecodeString(value)
	if err != nil || json.Unmarshal(raw, &envelope) != nil {
		t.Fatal("invalid session")
	}
	var state map[string]json.RawMessage
	var tokens map[string]any
	if json.Unmarshal(envelope.State, &state) != nil || json.Unmarshal(state["tokens"], &tokens) != nil {
		t.Fatal("invalid tokens")
	}
	tokens["expires_on"] = 0
	if rejected {
		tokens["refresh_token"] = "invalid"
	}
	state["tokens"], _ = json.Marshal(tokens)
	envelope.State, _ = json.Marshal(state)
	raw, _ = json.Marshal(envelope)
	return base64.StdEncoding.EncodeToString(raw)
}

func (e *testEnvironment) scheduledExport(t *testing.T) string {
	t.Helper()
	path := filepath.Join(e.output, "vault.kdbx")
	binary := filepath.Join(e.root, "dist", "bwkp")
	session := e.reusableSession(t, sourceEmail)
	if _, err := e.command(t, nil, []string{"BWKP_SESSION=" + session}, binary, "export", "--server", e.server, "--output", path); err != nil {
		t.Fatalf("scheduled export: %v", err)
	}
	args := []string{"export", "--output", path, "--force", "--no-progress", "--append-source", "--kdf-memory-kib", "8192", "--kdf-parallelism", "1", "--kdf-iterations", "10", "--session"}
	if _, err := e.command(t, nil, nil, binary, append(args, session)...); err != nil {
		t.Fatalf("repeat backup: %v", err)
	}
	before := readFile(t, path)
	out, err := e.command(t, nil, nil, binary, append(args, expiredSession(t, session, true))...)
	if err == nil || !strings.Contains(out, "invalid or expired session") {
		t.Fatal("rejected session did not produce session error")
	}
	if !bytes.Equal(before, readFile(t, path)) {
		t.Fatal("rejected session changed backup")
	}
	e.keepass(t, "db-info", "-q", path)
	if _, err = e.command(t, nil, []string{"BWKP_SESSION=ignored"}, binary, append(args, expiredSession(t, session, false))...); err != nil {
		t.Fatalf("renewal: %v", err)
	}
	return path
}
