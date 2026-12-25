package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode/utf8"

	"keben/internal/store"
)

type stringListFlag []string

type adminCommand struct {
	validate func() error
	run      func(context.Context, *store.Store) (any, error)
}

const (
	adminCommandTimeout = 30 * time.Second
	minCLIPasswordRunes = 6
	maxCLIPasswordBytes = 72
)

var ErrDataDirRequired = errors.New("data directory is required")

func (f *stringListFlag) String() string {
	return strings.Join(*f, ",")
}

func (f *stringListFlag) Set(value string) error {
	for _, part := range strings.Split(value, ",") {
		trimmed := strings.TrimSpace(part)
		if trimmed != "" {
			*f = append(*f, trimmed)
		}
	}
	return nil
}

func RunAdmin(args []string, dataDir string, stdout, stderr io.Writer) error {
	return RunAdminWithInput(args, dataDir, os.Stdin, stdout, stderr)
}

func RunAdminWithInput(args []string, dataDir string, stdin io.Reader, stdout, stderr io.Writer) (retErr error) {
	if stdout == nil {
		stdout = io.Discard
	}
	if stderr == nil {
		stderr = io.Discard
	}
	if len(args) == 0 {
		writeAdminUsage(stderr)
		return errors.New("an admin command is required")
	}

	command := strings.ToLower(strings.TrimSpace(args[0]))
	rest := args[1:]
	if command == "school" || command == "user" || command == "counselor" || command == "invite" {
		if len(rest) == 0 {
			writeAdminUsage(stderr)
			return fmt.Errorf("missing subcommand for admin %s", command)
		}
		sub := strings.ToLower(strings.TrimSpace(rest[0]))
		if sub == "help" || sub == "--help" || sub == "-h" {
			writeAdminGroupUsage(stdout, command)
			return nil
		}
		command += " " + sub
		rest = rest[1:]
	}

	var action adminCommand
	var err error

	switch command {
	case "help", "--help", "-h":
		writeAdminUsage(stdout)
		return nil
	case "add-school", "school create":
		action, err = parseSchoolCreate(rest, stdout, stderr)
	case "school list":
		action, err = parseSchoolList(rest, stdout, stderr)
	case "add-staff":
		action, err = parseUserCreate(rest, stdin, stdout, stderr, true)
	case "user create":
		action, err = parseUserCreate(rest, stdin, stdout, stderr, false)
	case "user list":
		action, err = parseUserList(rest, stdout, stderr)
	case "enable", "user enable":
		action, err = parseUserSetDisabled(rest, stdout, stderr, false)
	case "disable", "user disable":
		action, err = parseUserSetDisabled(rest, stdout, stderr, true)
	case "reset-password", "user reset-password":
		action, err = parseUserResetPassword(rest, stdin, stdout, stderr)
	case "assign", "counselor assign":
		action, err = parseCounselorAssign(rest, stdout, stderr)
	case "invite create":
		action, err = parseInviteCreate(rest, stdout, stderr)
	default:
		writeAdminUsage(stderr)
		return fmt.Errorf("unknown admin command: %s", command)
	}
	if errors.Is(err, flag.ErrHelp) {
		return nil
	}
	if err != nil {
		return err
	}

	if strings.TrimSpace(dataDir) == "" {
		return ErrDataDirRequired
	}
	if action.validate != nil {
		if err := action.validate(); err != nil {
			return err
		}
	}

	st, err := store.NewForCLI(dataDir)
	if err != nil {
		return err
	}
	storeClosed := false
	defer func() {
		if !storeClosed {
			retErr = errors.Join(retErr, st.Close())
		}
	}()

	ctx, cancel := context.WithTimeout(context.Background(), adminCommandTimeout)
	defer cancel()

	output, runErr := action.run(ctx, st)
	storeClosed = true
	if err := errors.Join(runErr, st.Close()); err != nil {
		return err
	}

	enc := json.NewEncoder(stdout)
	enc.SetIndent("", "  ")
	return enc.Encode(output)
}

func parseFlags(fs *flag.FlagSet, args []string, stdout, stderr io.Writer) error {
	fs.SetOutput(io.Discard)
	fs.Usage = func() {}
	err := fs.Parse(args)
	if errors.Is(err, flag.ErrHelp) {
		fs.SetOutput(stdout)
		fmt.Fprintf(stdout, "Usage of %s:\n", fs.Name())
		fs.PrintDefaults()
		return flag.ErrHelp
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		fs.SetOutput(stderr)
		fmt.Fprintf(stderr, "Usage of %s:\n", fs.Name())
		fs.PrintDefaults()
		return err
	}
	if fs.NArg() > 0 {
		return fmt.Errorf("unexpected arguments: %v", fs.Args())
	}
	return nil
}

func parseSchoolCreate(args []string, stdout, stderr io.Writer) (adminCommand, error) {
	fs := flag.NewFlagSet("admin add-school", flag.ContinueOnError)

	name := fs.String("name", "", "school name")
	level := fs.String("level", "", "school level (thcs|thpt)")
	slaOrange := fs.Int("sla-orange", 240, "orange lane SLA in minutes")
	slaYellow := fs.Int("sla-yellow", 1440, "yellow lane SLA in minutes")
	inviteCode := fs.String("invite-code", "", "initial invite code (optional)")
	maxUses := fs.Int("max-uses", 100, "invite code max uses")
	expiresDays := fs.Int("expires-days", 90, "invite code expiry in days")

	if err := parseFlags(fs, args, stdout, stderr); err != nil {
		return adminCommand{}, err
	}

	validate := func() error {
		if strings.TrimSpace(*name) == "" {
			return fmt.Errorf("%w: --name is required", store.ErrValidation)
		}
		cleanLevel := strings.ToLower(strings.TrimSpace(*level))
		if cleanLevel == "" {
			return fmt.Errorf("%w: --level is required", store.ErrValidation)
		}
		if cleanLevel != store.SchoolLevelTHCS && cleanLevel != store.SchoolLevelTHPT {
			return fmt.Errorf("%w: --level must be thcs or thpt", store.ErrValidation)
		}
		if *slaOrange <= 0 {
			return fmt.Errorf("%w: --sla-orange must be positive", store.ErrValidation)
		}
		if *slaYellow <= 0 {
			return fmt.Errorf("%w: --sla-yellow must be positive", store.ErrValidation)
		}
		if *slaOrange > *slaYellow {
			return fmt.Errorf("%w: --sla-orange must not exceed --sla-yellow", store.ErrValidation)
		}
		if *maxUses <= 0 {
			return fmt.Errorf("%w: --max-uses must be positive", store.ErrValidation)
		}
		if *expiresDays <= 0 || *expiresDays > 3650 {
			return fmt.Errorf("%w: --expires-days must be between 1 and 3650", store.ErrValidation)
		}
		return nil
	}

	run := func(ctx context.Context, st *store.Store) (any, error) {
		expiresAt := time.Now().UTC().Add(time.Duration(*expiresDays) * 24 * time.Hour)
		school, invite, err := st.CreateSchool(ctx, *name, *level, *slaOrange, *slaYellow, *inviteCode, *maxUses, expiresAt)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"school":      school,
			"invite_code": invite,
		}, nil
	}
	return adminCommand{validate: validate, run: run}, nil
}

func parseUserCreate(args []string, stdin io.Reader, stdout, stderr io.Writer, staffOnly bool) (adminCommand, error) {
	command := "admin user create"
	if staffOnly {
		command = "admin add-staff"
	}
	fs := flag.NewFlagSet(command, flag.ContinueOnError)

	username := fs.String("username", "", "username")
	password := fs.String("password", "", "password (min 6 chars, max 72 bytes)")
	passwordStdin := fs.Bool("password-stdin", false, "read password from stdin")
	name := fs.String("name", "", "display name")
	var role, schoolID string
	var triage bool
	if staffOnly {
		role = store.RoleSchoolStaff
		fs.StringVar(&schoolID, "school", "", "school ID (required)")
		fs.BoolVar(&triage, "triage", false, "grant case triage permissions for the school")
	} else {
		fs.StringVar(&role, "role", "", "role (counselor|school_staff|admin)")
		fs.StringVar(&schoolID, "school-id", "", "school ID (required for school_staff, optional initial assignment for counselor)")
	}

	if err := parseFlags(fs, args, stdout, stderr); err != nil {
		return adminCommand{}, err
	}

	var resolvedPassword string
	validate := func() error {
		if strings.TrimSpace(*username) == "" {
			return fmt.Errorf("%w: --username is required", store.ErrValidation)
		}
		schoolID = strings.TrimSpace(schoolID)
		if staffOnly {
			if schoolID == "" {
				return fmt.Errorf("%w: --school is required", store.ErrValidation)
			}
		} else {
			role = strings.ToLower(strings.TrimSpace(role))
			if role == "" {
				return fmt.Errorf("%w: --role is required", store.ErrValidation)
			}
			switch role {
			case store.RoleCounselor, store.RoleSchoolStaff, store.RoleAdmin:
			default:
				return fmt.Errorf("%w: --role must be counselor, school_staff, or admin", store.ErrValidation)
			}
			if role == store.RoleSchoolStaff && schoolID == "" {
				return fmt.Errorf("%w: --school-id is required for school_staff", store.ErrValidation)
			}
		}
		var err error
		resolvedPassword, err = resolveCLIPassword(fs, *password, *passwordStdin, stdin, stderr)
		return err
	}

	run := func(ctx context.Context, st *store.Store) (any, error) {
		var user store.User
		var err error
		if triage {
			user, err = st.CreateCounselorForSchool(ctx, *username, *name, resolvedPassword, schoolID)
		} else {
			user, err = st.CreateStaffUser(ctx, *username, *name, resolvedPassword, role, schoolID)
		}
		if err != nil {
			return nil, err
		}
		if staffOnly {
			return map[string]any{"user": user, "school_ids": []string{schoolID}}, nil
		}
		return map[string]any{"user": user}, nil
	}
	return adminCommand{validate: validate, run: run}, nil
}

func parseSchoolList(args []string, stdout, stderr io.Writer) (adminCommand, error) {
	fs := flag.NewFlagSet("admin school list", flag.ContinueOnError)
	if err := parseFlags(fs, args, stdout, stderr); err != nil {
		return adminCommand{}, err
	}
	run := func(ctx context.Context, st *store.Store) (any, error) {
		schools, err := st.ListSchools(ctx, store.User{Role: store.RoleAdmin})
		if err != nil {
			return nil, err
		}
		return map[string]any{"schools": schools}, nil
	}
	return adminCommand{run: run}, nil
}

func parseUserList(args []string, stdout, stderr io.Writer) (adminCommand, error) {
	fs := flag.NewFlagSet("admin user list", flag.ContinueOnError)

	schoolID := fs.String("school-id", "", "filter by school ID")
	role := fs.String("role", "", "filter by role (student|counselor|school_staff|admin)")
	if err := parseFlags(fs, args, stdout, stderr); err != nil {
		return adminCommand{}, err
	}

	var schoolFilter, roleFilter string
	validate := func() error {
		schoolFilter = strings.TrimSpace(*schoolID)
		roleFilter = strings.ToLower(strings.TrimSpace(*role))
		if roleFilter != "" {
			switch roleFilter {
			case store.RoleStudent, store.RoleCounselor, store.RoleSchoolStaff, store.RoleAdmin:
			default:
				return fmt.Errorf("%w: invalid role %q", store.ErrValidation, *role)
			}
		}
		return nil
	}

	run := func(ctx context.Context, st *store.Store) (any, error) {
		users, err := st.ListManagedUsersFiltered(ctx, store.User{
			Role: store.RoleAdmin,
		}, schoolFilter, roleFilter)
		if err != nil {
			return nil, err
		}
		return map[string]any{"users": users}, nil
	}
	return adminCommand{validate: validate, run: run}, nil
}

func parseUserSetDisabled(args []string, stdout, stderr io.Writer, disabled bool) (adminCommand, error) {
	cmdName := "admin enable"
	if disabled {
		cmdName = "admin disable"
	}
	fs := flag.NewFlagSet(cmdName, flag.ContinueOnError)

	userRef := fs.String("user", "", "user ID or username")
	if err := parseFlags(fs, args, stdout, stderr); err != nil {
		return adminCommand{}, err
	}

	validate := func() error {
		if strings.TrimSpace(*userRef) == "" {
			return fmt.Errorf("%w: --user is required", store.ErrValidation)
		}
		return nil
	}

	run := func(ctx context.Context, st *store.Store) (any, error) {
		user, err := st.SetUserDisabled(ctx, *userRef, disabled)
		if err != nil {
			return nil, err
		}
		return map[string]any{"user": user}, nil
	}
	return adminCommand{validate: validate, run: run}, nil
}

func parseInviteCreate(args []string, stdout, stderr io.Writer) (adminCommand, error) {
	fs := flag.NewFlagSet("admin invite create", flag.ContinueOnError)

	var schoolID string
	fs.StringVar(&schoolID, "school-id", "", "school ID (required)")
	fs.StringVar(&schoolID, "school", "", "alias for --school-id")
	code := fs.String("code", "", "invite code (optional, auto-generated if empty)")
	maxUses := fs.Int("max-uses", 100, "invite code max uses")
	expiresDays := fs.Int("expires-days", 90, "invite code expiry in days")

	if err := parseFlags(fs, args, stdout, stderr); err != nil {
		return adminCommand{}, err
	}

	validate := func() error {
		schoolID = strings.TrimSpace(schoolID)
		if schoolID == "" {
			return fmt.Errorf("%w: --school-id is required", store.ErrValidation)
		}
		if *maxUses <= 0 {
			return fmt.Errorf("%w: --max-uses must be positive", store.ErrValidation)
		}
		if *expiresDays <= 0 || *expiresDays > 3650 {
			return fmt.Errorf("%w: --expires-days must be between 1 and 3650", store.ErrValidation)
		}
		return nil
	}

	run := func(ctx context.Context, st *store.Store) (any, error) {
		expiresAt := time.Now().UTC().Add(time.Duration(*expiresDays) * 24 * time.Hour)
		invite, err := st.CreateInviteCode(ctx, schoolID, *code, *maxUses, expiresAt)
		if err != nil {
			return nil, err
		}
		return map[string]any{"invite_code": invite}, nil
	}
	return adminCommand{validate: validate, run: run}, nil
}

func parseUserResetPassword(args []string, stdin io.Reader, stdout, stderr io.Writer) (adminCommand, error) {
	fs := flag.NewFlagSet("admin reset-password", flag.ContinueOnError)

	userRef := fs.String("user", "", "user ID or username")
	password := fs.String("password", "", "new password (min 6 chars, max 72 bytes)")
	passwordStdin := fs.Bool("password-stdin", false, "read new password from stdin")
	if err := parseFlags(fs, args, stdout, stderr); err != nil {
		return adminCommand{}, err
	}

	var resolvedPassword string
	validate := func() error {
		if strings.TrimSpace(*userRef) == "" {
			return fmt.Errorf("%w: --user is required", store.ErrValidation)
		}
		var err error
		resolvedPassword, err = resolveCLIPassword(fs, *password, *passwordStdin, stdin, stderr)
		return err
	}

	run := func(ctx context.Context, st *store.Store) (any, error) {
		user, err := st.ResetUserPassword(ctx, *userRef, resolvedPassword)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"user":   user,
			"status": "password_reset",
		}, nil
	}
	return adminCommand{validate: validate, run: run}, nil
}

func resolveCLIPassword(fs *flag.FlagSet, passwordFlag string, passwordStdin bool, stdin io.Reader, stderr io.Writer) (string, error) {
	passwordExplicit := false
	fs.Visit(func(flagItem *flag.Flag) {
		if flagItem.Name == "password" {
			passwordExplicit = true
		}
	})
	if passwordExplicit && passwordStdin {
		return "", fmt.Errorf("%w: --password and --password-stdin are mutually exclusive", store.ErrValidation)
	}
	if !passwordExplicit && !passwordStdin {
		return "", fmt.Errorf("%w: --password or --password-stdin is required", store.ErrValidation)
	}

	resolved := passwordFlag
	if passwordStdin {
		if stdin == nil {
			return "", fmt.Errorf("%w: stdin is required with --password-stdin", store.ErrValidation)
		}
		raw, err := io.ReadAll(io.LimitReader(stdin, 256))
		if err != nil {
			return "", err
		}
		trimmed := strings.TrimSuffix(string(raw), "\n")
		trimmed = strings.TrimSuffix(trimmed, "\r")
		if strings.ContainsAny(trimmed, "\x00\r\n") {
			return "", fmt.Errorf("%w: password from stdin must be a single line without NUL bytes", store.ErrValidation)
		}
		resolved = trimmed
	}

	if utf8.RuneCountInString(resolved) < minCLIPasswordRunes || len(resolved) > maxCLIPasswordBytes {
		return "", fmt.Errorf("%w: password must be at least %d characters and at most %d bytes", store.ErrValidation, minCLIPasswordRunes, maxCLIPasswordBytes)
	}
	if passwordExplicit && stderr != nil {
		_, _ = fmt.Fprintln(stderr, "warning: passing --password exposes secrets in process lists; use --password-stdin instead")
	}
	return resolved, nil
}

func parseCounselorAssign(args []string, stdout, stderr io.Writer) (adminCommand, error) {
	fs := flag.NewFlagSet("admin assign", flag.ContinueOnError)

	userRef := fs.String("user", "", "counselor user ID or username")
	var schools stringListFlag
	fs.Var(&schools, "school", "school ID to assign (repeatable or comma-separated)")
	fs.Var(&schools, "schools", "comma-separated school IDs to assign")

	if err := parseFlags(fs, args, stdout, stderr); err != nil {
		return adminCommand{}, err
	}

	validate := func() error {
		if strings.TrimSpace(*userRef) == "" {
			return fmt.Errorf("%w: --user is required", store.ErrValidation)
		}
		if len(schools) == 0 {
			return fmt.Errorf("%w: --school is required", store.ErrValidation)
		}
		return nil
	}

	run := func(ctx context.Context, st *store.Store) (any, error) {
		user, assigned, err := st.AssignCounselorSchools(ctx, *userRef, schools)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"user":       user,
			"school_ids": assigned,
		}, nil
	}
	return adminCommand{validate: validate, run: run}, nil
}

func writeAdminGroupUsage(w io.Writer, group string) {
	switch group {
	case "school":
		_, _ = fmt.Fprintln(w, `Usage:
  ./keben admin school create --name <name> --level <thcs|thpt> [--sla-orange 240] [--sla-yellow 1440] [--invite-code <c>] [--max-uses 100] [--expires-days 90]
  ./keben admin school list`)
	case "user":
		_, _ = fmt.Fprintln(w, `Usage:
  ./keben admin user create --username <u> (--password <p> | --password-stdin) --role <counselor|school_staff|admin> [--school-id <id>] [--name <n>]
  ./keben admin user list [--school-id <id>] [--role <role>]
  ./keben admin user enable --user <id|username>
  ./keben admin user disable --user <id|username>
  ./keben admin user reset-password --user <id|username> (--password <p> | --password-stdin)`)
	case "counselor":
		_, _ = fmt.Fprintln(w, `Usage:
  ./keben admin counselor assign --user <id|username> --school <id> [--school <id2> ...]`)
	case "invite":
		_, _ = fmt.Fprintln(w, `Usage:
  ./keben admin invite create --school-id <id> [--code <c>] [--max-uses 100] [--expires-days 90]`)
	default:
		writeAdminUsage(w)
	}
}

func writeAdminUsage(w io.Writer) {
	_, _ = fmt.Fprintln(w, `Usage:
  ./keben admin add-school --name <name> --level <thcs|thpt>
  ./keben admin school list
  ./keben admin invite create --school-id <id> [--code <c>] [--max-uses 100] [--expires-days 90]
  ./keben admin add-staff --username <u> (--password <p> | --password-stdin) --school <id> [--name <n>] [--triage]
  ./keben admin user create --username <u> (--password <p> | --password-stdin) --role <counselor|school_staff|admin> [--school-id <id>] [--name <n>]
  ./keben admin user list [--school-id <id>] [--role <role>]
  ./keben admin assign --user <id|username> --school <id> [--school <id2> ...]
  ./keben admin enable --user <id|username>
  ./keben admin disable --user <id|username>
  ./keben admin reset-password --user <id|username> (--password <p> | --password-stdin)

Use --help after a command to see its flags.`)
}
