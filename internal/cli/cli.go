package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"runtime"
	"strconv"
	"time"

	"github.com/Neur0toxine/bwkp/internal/app"
	"github.com/Neur0toxine/bwkp/internal/buildinfo"
	"github.com/Neur0toxine/bwkp/internal/native"
	"github.com/Neur0toxine/bwkp/internal/progress"
	"github.com/Neur0toxine/bwkp/internal/prompt"

	"github.com/Neur0toxine/bwkp/pkg/bwapi"
	"github.com/Neur0toxine/bwkp/pkg/convert"
	"github.com/Neur0toxine/bwkp/pkg/kpdb"
)

type CLI struct{ stdout, stderr io.Writer }

func New(stdout, stderr io.Writer) *CLI { return &CLI{stdout: stdout, stderr: stderr} }

func (c *CLI) Run(ctx context.Context, args []string) error {
	if len(args) == 0 {
		c.version()
		_, _ = fmt.Fprintln(c.stdout)
		c.usage()
		return errors.New("a command is required")
	}
	switch args[0] {
	case "login":
		return c.login(ctx, args[1:])
	case "export":
		return c.export(ctx, args[1:])
	case "import":
		return c.importDatabase(ctx, args[1:])
	case "version":
		c.version()
		return nil
	case "help", "-h", "--help":
		c.usage()
		return nil
	default:
		c.usage()
		return fmt.Errorf("unknown command %q", args[0])
	}
}

func (c *CLI) importDatabase(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("bwkp import", flag.ContinueOnError)
	flags.SetOutput(c.stderr)
	flags.Usage = func() { c.importUsage(flags) }
	auth := registerAuth(flags, true)
	var input string
	var keyFile, conflict string
	var keyFileOnly, noProgress, appendSource, allowLossy bool
	flags.StringVar(&input, "input", "", "source .kdbx path (required)")
	flags.StringVar(&keyFile, "key-file", "", "use an existing KeePass key file")
	flags.BoolVar(&keyFileOnly, "key-file-only", false, "do not use a database password")
	flags.BoolVar(&noProgress, "no-progress", false, "disable interactive progress bars")
	flags.BoolVar(&appendSource, "append-source", false, "append complete protected KeePassXC source metadata")
	flags.BoolVar(&allowLossy, "allow-lossy", false, "skip entries that cannot be preserved and show warnings")
	flags.StringVar(&conflict, "conflict", string(app.ConflictSkip), "existing item behavior: skip, delete, duplicate, or update")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	if err := auth.selectMode(flags); err != nil {
		return err
	}
	if input == "" {
		return errors.New("--input is required")
	}
	mode := app.ConflictMode(conflict)
	if err := mode.Validate(); err != nil {
		return err
	}
	login, credentials, err := auth.read(keyFile, keyFileOnly)
	defer clear(login.MasterPassword)
	defer clear(login.SessionData)
	defer clear(credentials.Password)
	defer clear(credentials.KeyFile)
	if err != nil {
		return err
	}

	progressRenderer := progress.NewTerminal(c.stderr, !noProgress)
	defer progressRenderer.Close()
	importer := app.NewImporter(
		bwapi.NewNativeClient(),
		kpdb.NewNativeReader(),
		convert.NewKDBXConverter(convert.ImportOptions{AppendSource: appendSource, AllowLossy: allowLossy}),
	)
	result, err := importer.Import(ctx, app.ImportRequest{
		Login: login, TOTP: auth.totp, DeviceVerification: c.deviceVerificationCode,
		Input: input, Credentials: credentials, Conflict: mode, Progress: progressRenderer,
	})
	if err != nil {
		return err
	}
	progressRenderer.Close()
	if err := writeImportWarnings(c.stderr, result.Warnings); err != nil {
		return err
	}
	_, err = fmt.Fprintf(c.stdout,
		"Imported %d entries: %d created, %d updated, %d replaced, %d duplicated, %d skipped, %d note fallbacks, %d attachments\n",
		result.Entries, result.Created, result.Updated, result.Replaced, result.Duplicated,
		result.Skipped, result.Fallbacks, result.Attachments,
	)
	return err
}

func (c *CLI) export(ctx context.Context, args []string) error {
	flags := flag.NewFlagSet("bwkp export", flag.ContinueOnError)
	flags.SetOutput(c.stderr)
	flags.Usage = func() { c.exportUsage(flags) }
	auth := registerAuth(flags, true)
	var output string
	var keyFile string
	var force, keyFileOnly, noProgress, appendSource, allowLossy bool
	var cipher, compression string
	var memory uint64
	var iterations uint64
	var parallelism uint
	var target time.Duration
	flags.StringVar(&output, "output", "", "target .kdbx path (required)")
	flags.BoolVar(&force, "force", false, "atomically replace an existing target")
	flags.StringVar(&keyFile, "key-file", "", "use an existing KeePass key file")
	flags.BoolVar(&keyFileOnly, "key-file-only", false, "do not add a database password")
	flags.BoolVar(&noProgress, "no-progress", false, "disable interactive progress bars")
	flags.BoolVar(&appendSource, "append-source", false, "append complete protected Bitwarden source metadata")
	flags.BoolVar(&allowLossy, "allow-lossy", false, "skip items that cannot be converted and show warnings")
	flags.StringVar(&cipher, "cipher", string(kpdb.CipherAES256), "KDBX cipher: aes256 or chacha20")
	flags.StringVar(&compression, "compression", string(kpdb.CompressionGZip), "KDBX compression: gzip or none")
	flags.Uint64Var(&memory, "kdf-memory-kib", 64*1024, "Argon2id memory in KiB")
	flags.Uint64Var(&iterations, "kdf-iterations", 0, "fixed Argon2id iterations; disables calibration")
	flags.UintVar(&parallelism, "kdf-parallelism", uint(min(runtime.NumCPU(), 4)), "Argon2id parallel lanes")
	flags.DurationVar(&target, "kdf-target", time.Second, "calibrated KDF duration")
	if err := flags.Parse(args); err != nil {
		if errors.Is(err, flag.ErrHelp) {
			return nil
		}
		return err
	}
	if flags.NArg() != 0 {
		return errors.New("unexpected positional arguments")
	}
	if err := auth.selectMode(flags); err != nil {
		return err
	}
	if output == "" {
		return errors.New("--output is required")
	}

	login, credentials, err := auth.read(keyFile, keyFileOnly)
	defer clear(login.MasterPassword)
	defer clear(login.SessionData)
	defer clear(credentials.Password)
	defer clear(credentials.KeyFile)
	if err != nil {
		return err
	}
	options := kpdb.DefaultOptions()
	options.Cipher, options.Compression = kpdb.Cipher(cipher), kpdb.Compression(compression)
	options.MemoryKiB, options.Parallelism = memory, uint32(parallelism)
	if iterations > 0 {
		options.Iterations, options.TargetTime = iterations, 0
	} else {
		options.TargetTime = target
	}

	progressRenderer := progress.NewTerminal(c.stderr, !noProgress)
	defer progressRenderer.Close()
	exporter := app.New(bwapi.NewNativeClient(), convert.NewWithOptions(convert.Options{
		AppendSource: appendSource,
		AllowLossy:   allowLossy,
	}), kpdb.NewNativeWriter())
	report, err := exporter.Export(ctx, app.Request{
		Login: login, TOTP: auth.totp, DeviceVerification: c.deviceVerificationCode,
		Output: output, Force: force, Credentials: credentials, Options: options, Progress: progressRenderer,
	})
	if err != nil {
		return err
	}
	progressRenderer.Close()
	if err := writeWarnings(c.stderr, report.Warnings); err != nil {
		return err
	}
	_, err = fmt.Fprintf(c.stdout, "Exported %d items as %d entries with %d attachments to %s\n", report.Items, report.Entries, report.Attachments, output)
	return err
}

func (c *CLI) deviceVerificationCode(_ context.Context, message string) (string, error) {
	if _, err := fmt.Fprintf(c.stderr, "Warning: %s\n", message); err != nil {
		return "", err
	}
	return prompt.Code("Device verification code", "")
}

func writeWarnings(writer io.Writer, warnings []convert.Warning) error {
	for _, warning := range warnings {
		if _, err := fmt.Fprintf(writer, "Warning: skipped item %q (%s): %s\n", warning.ItemName, warning.ItemID, warning.Message); err != nil {
			return err
		}
	}
	return nil
}

func writeImportWarnings(writer io.Writer, warnings []convert.ImportWarning) error {
	for _, warning := range warnings {
		if _, err := fmt.Fprintf(writer, "Warning: KDBX entry %q (%s): %s\n", warning.Title, warning.EntryUUID, warning.Message); err != nil {
			return err
		}
	}
	return nil
}

func readOptional(path string) ([]byte, error) {
	if path == "" {
		return nil, nil
	}
	return os.ReadFile(path)
}

func (c *CLI) version() {
	_, _ = fmt.Fprintf(c.stdout,
		"bwkp %s (%s, %s, %s/%s)\nDependencies:\n - KeePassXC: %s\n - Bitwarden SDK: %s\n",
		buildinfo.Version, buildinfo.Commit, buildinfo.Date, runtime.GOOS, runtime.GOARCH,
		native.KeePassXCVersion(), native.BitwardenSDKVersion())
}

func (c *CLI) usage() {
	_, _ = fmt.Fprint(c.stderr, `Usage:
  bwkp login (--server URL | --region us|eu) --email EMAIL [options]
  bwkp export --output FILE [--session SESSION] [options]
  bwkp import --input FILE [--session SESSION] [options]
  bwkp export --server URL --email EMAIL --output FILE [options]
  bwkp export --region us|eu --email EMAIL --output FILE [options]
  bwkp import --server URL --email EMAIL --input FILE [options]
  bwkp import --region us|eu --email EMAIL --input FILE [options]
  bwkp version

Run 'bwkp login --help', 'bwkp export --help' or 'bwkp import --help' for command options and examples.
`)
}

func (c *CLI) exportUsage(flags *flag.FlagSet) {
	_, _ = fmt.Fprintln(c.stderr, `Export a Bitwarden or Vaultwarden vault to an encrypted KeePassXC database.

Usage:
  bwkp export --output FILE [--session SESSION] [options]
  bwkp export --region us|eu --email EMAIL --output FILE [options]
  bwkp export --server URL --email EMAIL --output FILE [options]

Options:`)
	c.printFlagDefaults(flags)
	_, _ = fmt.Fprintln(c.stderr, `
Examples:
  bwkp export --region us --email alice@example.com --output vault.kdbx
  bwkp export --server https://vault.example.com --email alice@example.com --output vault.kdbx
  bwkp export --region eu --email alice@example.com --output vault.kdbx --key-file key.xml --force
  bwkp export --region us --email alice@example.com --output vault.kdbx --master-password-file master.txt --database-password-file database.txt --totp-file totp.txt --no-progress`)
}

func (c *CLI) importUsage(flags *flag.FlagSet) {
	_, _ = fmt.Fprintln(c.stderr, `Import an encrypted KeePassXC database into a Bitwarden or Vaultwarden vault.

Usage:
  bwkp import --input FILE [--session SESSION] [options]
  bwkp import --region us|eu --email EMAIL --input FILE [options]
  bwkp import --server URL --email EMAIL --input FILE [options]

Options:`)
	c.printFlagDefaults(flags)
	_, _ = fmt.Fprintln(c.stderr, `
Examples:
  bwkp import --region us --email alice@example.com --input vault.kdbx
  bwkp import --server https://vault.example.com --email alice@example.com --input vault.kdbx
  bwkp import --region eu --email alice@example.com --input vault.kdbx --conflict update --key-file key.xml
  bwkp import --region us --email alice@example.com --input vault.kdbx --master-password-file master.txt --database-password-file database.txt --totp-file totp.txt --no-progress`)
}

func (c *CLI) printFlagDefaults(flags *flag.FlagSet) {
	flags.VisitAll(func(option *flag.Flag) {
		valueName, usage := flag.UnquoteUsage(option)
		if valueName != "" {
			valueName = " " + valueName
		}
		_, _ = fmt.Fprintf(c.stderr, "  --%s%s\n      %s", option.Name, valueName, usage)
		if option.DefValue != "" && option.DefValue != "false" && option.DefValue != "0" {
			_, _ = fmt.Fprintf(c.stderr, " (default %q)", option.DefValue)
		}
		_, _ = fmt.Fprintln(c.stderr)
	})
}

func ExitCode(err error) int {
	if err == nil {
		return 0
	}
	if errors.Is(err, context.Canceled) {
		return 130
	}
	if _, ok := errors.AsType[*strconv.NumError](err); ok {
		return 2
	}
	return 1
}
