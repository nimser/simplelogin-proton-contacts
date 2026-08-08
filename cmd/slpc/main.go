// Command slpc keeps Proton contact cards for SimpleLogin reverse aliases, and
// mints new ones on demand.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/nimser/simplelogin-proton-contacts/internal/api"
	"github.com/nimser/simplelogin-proton-contacts/internal/engine"
	"github.com/nimser/simplelogin-proton-contacts/internal/protonx"
	"github.com/nimser/simplelogin-proton-contacts/internal/sl"
	"github.com/nimser/simplelogin-proton-contacts/internal/store"
	"golang.org/x/term"
)

const usage = `slpc - SimpleLogin reverse aliases as Proton contacts

Usage:
  slpc login                       Interactive Proton login, once per session lifetime
  slpc sync                        Reconcile every SimpleLogin contact into Proton
  slpc new <email> --alias <alias> Create a reverse alias and its Proton card
  slpc aliases                     List aliases
  slpc serve [--addr :8099]        Serve the API the app and extension call

Environment:
  SLPC_SL_API_KEY   SimpleLogin API key
  SLPC_SL_BASE_URL  SimpleLogin base URL (default https://app.simplelogin.io)
  SLPC_SECRET       Passphrase encrypting the stored Proton session
  SLPC_API_TOKEN    Bearer token clients present to 'slpc serve'
  SLPC_STATE_DIR    Where session and state live (default $XDG_STATE_HOME/slpc)
`

func main() {
	if err := run(os.Args[1:]); err != nil {
		fmt.Fprintln(os.Stderr, "slpc:", err)
		os.Exit(1)
	}
}

func run(args []string) error {
	if len(args) == 0 {
		fmt.Print(usage)
		return nil
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch args[0] {
	case "login":
		return cmdLogin(ctx)
	case "sync":
		return cmdSync(ctx)
	case "new":
		return cmdNew(ctx, args[1:])
	case "aliases":
		return cmdAliases(ctx)
	case "serve":
		return cmdServe(ctx, args[1:])
	case "-h", "--help", "help":
		fmt.Print(usage)
		return nil
	default:
		return fmt.Errorf("unknown command %q\n\n%s", args[0], usage)
	}
}

func stateDir() string {
	if dir := os.Getenv("SLPC_STATE_DIR"); dir != "" {
		return dir
	}
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return ".slpc"
		}
		base = filepath.Join(home, ".local", "state")
	}
	return filepath.Join(base, "slpc")
}

func secret() ([]byte, error) {
	s := os.Getenv("SLPC_SECRET")
	if s == "" {
		return nil, errors.New("SLPC_SECRET is not set")
	}
	return []byte(s), nil
}

func cmdLogin(ctx context.Context) error {
	sec, err := secret()
	if err != nil {
		return err
	}

	in := bufio.NewReader(os.Stdin)
	username, err := prompt(in, "Proton username: ")
	if err != nil {
		return err
	}
	password, err := promptSecret("Proton password: ")
	if err != nil {
		return err
	}
	mailbox, err := promptSecret("Mailbox password (empty if single-password account): ")
	if err != nil {
		return err
	}
	totp, err := prompt(in, "TOTP code (empty if 2FA is off): ")
	if err != nil {
		return err
	}

	if err := protonx.Login(ctx, filepath.Join(stateDir(), "session.enc"), sec, username, password, mailbox, totp); err != nil {
		return err
	}
	fmt.Println("session stored; further runs need no interaction")
	return nil
}

func cmdSync(ctx context.Context) error {
	eng, closeAll, err := build(ctx)
	if err != nil {
		return err
	}
	defer closeAll()

	stats, err := eng.Sync(ctx)
	if err != nil {
		return err
	}
	fmt.Printf("aliases=%d contacts=%d created=%d updated=%d deleted=%d\n",
		stats.Aliases, stats.Contacts, stats.Created, stats.Updated, stats.Deleted)
	return nil
}

func cmdNew(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("new", flag.ContinueOnError)
	alias := fs.String("alias", "", "alias to send from")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		return errors.New("usage: slpc new <email> --alias <alias>")
	}

	eng, closeAll, err := build(ctx)
	if err != nil {
		return err
	}
	defer closeAll()

	res, err := eng.ReverseAlias(ctx, *alias, fs.Arg(0))
	if err != nil {
		return err
	}
	fmt.Println(res.ReverseAlias)
	return nil
}

func cmdAliases(ctx context.Context) error {
	eng, closeAll, err := build(ctx)
	if err != nil {
		return err
	}
	defer closeAll()

	aliases, err := eng.Aliases(ctx)
	if err != nil {
		return err
	}
	for _, alias := range aliases {
		fmt.Println(alias.Email)
	}
	return nil
}

func cmdServe(ctx context.Context, args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	addr := fs.String("addr", "127.0.0.1:8099", "listen address")
	if err := fs.Parse(args); err != nil {
		return err
	}

	token := os.Getenv("SLPC_API_TOKEN")
	if token == "" {
		return errors.New("SLPC_API_TOKEN is not set")
	}

	eng, closeAll, err := build(ctx)
	if err != nil {
		return err
	}
	defer closeAll()

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))
	srv := &http.Server{
		Addr:              *addr,
		Handler:           (&api.Server{Engine: eng, Token: token, Log: log}).Handler(),
		ReadHeaderTimeout: 10 * time.Second,
	}

	go func() {
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(shutdown)
	}()

	log.Info("listening", "addr", *addr)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func build(ctx context.Context) (*engine.Engine, func(), error) {
	key := os.Getenv("SLPC_SL_API_KEY")
	if key == "" {
		return nil, nil, errors.New("SLPC_SL_API_KEY is not set")
	}
	sec, err := secret()
	if err != nil {
		return nil, nil, err
	}

	dir := stateDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, err
	}

	px, err := protonx.Connect(ctx, filepath.Join(dir, "session.enc"), sec)
	if err != nil {
		if errors.Is(err, protonx.ErrNoSession) {
			return nil, nil, errors.New("no stored session: run 'slpc login' first")
		}
		return nil, nil, err
	}

	st, err := store.Open(filepath.Join(dir, "state.db"))
	if err != nil {
		px.Close()
		return nil, nil, err
	}

	eng := &engine.Engine{
		SL:    sl.New(os.Getenv("SLPC_SL_BASE_URL"), key),
		PX:    px,
		Store: st,
	}
	return eng, func() { st.Close(); px.Close() }, nil
}

func prompt(in *bufio.Reader, label string) (string, error) {
	fmt.Print(label)
	line, err := in.ReadString('\n')
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(line), nil
}

func promptSecret(label string) (string, error) {
	fmt.Print(label)
	defer fmt.Println()
	line, err := term.ReadPassword(int(syscall.Stdin))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(line)), nil
}
