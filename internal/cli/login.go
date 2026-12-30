package cli

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"

	"github.com/Neur0toxine/bwkp/internal/app"
	"github.com/Neur0toxine/bwkp/internal/prompt"
	"github.com/Neur0toxine/bwkp/pkg/bwapi"
	"github.com/Neur0toxine/bwkp/pkg/kpdb"
)

type authOptions struct {
	region, server, apiURL, identityURL, caCert, email, masterPasswordFile, totpFile, databasePasswordFile string
	session                                                                                                string
	resume                                                                                                 bool
}

func registerAuth(flags *flag.FlagSet, transfer bool) *authOptions {
	a := &authOptions{}
	flags.StringVar(&a.region, "region", "", "Bitwarden cloud region: us or eu")
	flags.StringVar(&a.server, "server", "", "self-hosted Vaultwarden base URL")
	flags.StringVar(&a.apiURL, "api-url", "", "advanced API endpoint override")
	flags.StringVar(&a.identityURL, "identity-url", "", "advanced identity endpoint override")
	flags.StringVar(&a.caCert, "ca-cert", "", "PEM certificate authority for a self-hosted server")
	flags.StringVar(&a.email, "email", "", "Bitwarden account email")
	flags.StringVar(&a.masterPasswordFile, "master-password-file", "", "read the master password from a file")
	flags.StringVar(&a.totpFile, "totp-file", "", "read authenticator TOTP from a file")
	flags.StringVar(&a.databasePasswordFile, "database-password-file", "", "read the database password from a file")
	if transfer {
		flags.StringVar(&a.session, "session", "", "base64 session from bwkp login (defaults to BWKP_SESSION, optional --server or --region must match)")
	}
	return a
}

func (a *authOptions) selectMode(flags *flag.FlagSet) error {
	fresh := flags.Lookup("session") == nil
	flags.Visit(func(f *flag.Flag) {
		switch f.Name {
		case "email", "identity-url", "api-url", "ca-cert", "master-password-file", "totp-file":
			fresh = true
		case "session":
			a.resume = true
		}
	})
	if fresh {
		a.resume = false
	} else if !a.resume {
		a.session = os.Getenv("BWKP_SESSION")
		a.resume = a.session != ""
	}
	if !a.resume && a.email == "" {
		return errors.New("--email is required")
	}
	return nil
}

func (a *authOptions) totp(context.Context) (string, error) {
	return prompt.Code("Authenticator code", a.totpFile)
}

type envelope struct {
	Version  int
	State    []byte
	Database []byte
}

func decodeSession(value string) (envelope, error) {
	raw, err := base64.StdEncoding.Strict().DecodeString(value)
	defer clear(raw)
	var e envelope
	if err != nil || json.Unmarshal(raw, &e) != nil || e.Version != 1 || !json.Valid(e.State) || len(e.Database) == 0 {
		clear(e.State)
		clear(e.Database)
		return envelope{}, errors.New("invalid or expired session. Run 'bwkp login' again")
	}
	return e, nil
}

func (a *authOptions) read(keyFile string, keyOnly bool) (login bwapi.LoginRequest, credentials kpdb.Credentials, err error) {
	if a.resume {
		e, decodeErr := decodeSession(a.session)
		if decodeErr != nil {
			return login, credentials, decodeErr
		}
		login.SessionData = e.State
		if a.server != "" || a.region != "" {
			target, resolveErr := bwapi.ResolveEndpoints(bwapi.Region(a.region), a.server, "", "", nil)
			if resolveErr != nil {
				clear(e.Database)
				return login, credentials, resolveErr
			}
			if err = bwapi.CheckSessionTarget(e.State, target.VaultURL); err != nil {
				clear(e.Database)
				return
			}
		}
		if keyOnly || a.databasePasswordFile != "" {
			clear(e.Database)
		} else {
			credentials.Password = e.Database
		}
	} else {
		ca, readErr := readOptional(a.caCert)
		if readErr != nil {
			return login, credentials, fmt.Errorf("read CA certificate: %w", readErr)
		}
		login.Endpoints, err = bwapi.ResolveEndpoints(bwapi.Region(a.region), a.server, a.apiURL, a.identityURL, ca)
		if err != nil {
			return
		}
		login.Email = a.email
		login.MasterPassword, err = prompt.Secret("Master password", a.masterPasswordFile, false)
		if err != nil {
			return
		}
	}
	if !keyOnly && credentials.Password == nil {
		credentials.Password, err = prompt.Secret("Database password", a.databasePasswordFile, true)
		if err != nil {
			return
		}
	}
	credentials.KeyFile, err = readOptional(keyFile)
	if err != nil {
		err = fmt.Errorf("read key file: %w", err)
	}
	return
}

func (c *CLI) login(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("bwkp login", flag.ContinueOnError)
	flags.SetOutput(c.stderr)
	a := registerAuth(flags, false)
	flags.Usage = func() {
		_, _ = fmt.Fprintln(c.stderr, `Create a reusable session. Keep the output secret. It includes the vault key and database password.

Usage:
  bwkp login (--region us|eu | --server URL) --email EMAIL [options]

Options:`)
		c.printFlagDefaults(flags)
		_, _ = fmt.Fprintln(c.stderr, "\nExamples:\n  bwkp login --region us --email alice@example.com")
	}
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	if err := a.selectMode(flags); err != nil {
		return err
	}
	login, credentials, err := a.read("", false)
	defer clear(login.MasterPassword)
	defer clear(credentials.Password)
	if err != nil {
		return err
	}
	if len(credentials.Password) == 0 {
		return errors.New("a nonempty database password is required")
	}
	state, err := app.Login(ctx, bwapi.NewNativeClient(), login, a.totp, c.deviceVerificationCode)
	defer clear(state)
	if err != nil {
		return err
	}
	return c.writeSession(state, credentials.Password)
}

func (c *CLI) writeSession(state, password []byte) error {
	raw, err := json.Marshal(envelope{Version: 1, State: state, Database: password})
	if err != nil {
		return err
	}
	defer clear(raw)
	encoded := base64.StdEncoding.AppendEncode(nil, raw)
	defer clear(encoded)
	_, err = fmt.Fprintf(c.stdout, "Session: %s\nPass it via BWKP_SESSION environment variable or via --session argument.\n", encoded)
	return err
}
