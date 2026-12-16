package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"haeryong.local/haeryong/internal/contextrefs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	appconfig "haeryong.local/haeryong/internal/application/configuration"
	"haeryong.local/haeryong/internal/application/origins"
	"haeryong.local/haeryong/internal/application/service"
)

// Only the private, profile-bound plist emitted by this program is managed.
// We do not alter another job with the same label or adopt a manually edited
// plist as an authorized command line.
type launchAgent struct {
	Label             string
	ProgramArguments  []string
	RunAtLoad         bool
	KeepAlive         *bool
	StandardOutPath   string `json:",omitempty"`
	StandardErrorPath string `json:",omitempty"`
	legacy            bool
}

type launchJob struct {
	loaded       bool
	pid          int
	state        string
	lastExit     int
	lastExitSeen bool
}

type launchctlRunner func(context.Context, ...string) (string, error)

type launchdProfile struct {
	profile service.Profile
	domain  string
	label   string
	path    string
	control launchctlRunner
}

func manageOSService(ctx context.Context, command string, opt options, provider string, emit func(any) error) error {
	if os.Getuid() == 0 || os.Geteuid() != os.Getuid() {
		return commandError{3, errors.New("launchd management requires the regular account owner")}
	}
	p, err := loadProfileCtx(ctx, opt.selection)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			if command == "service install" {
				return commandError{4, errors.New("the selected profile is unavailable. Initialize a new profile only after verifying that any prior installation for this selection has been removed")}
			}
			return managedProfileUnavailable(err)
		}
		if errors.Is(err, os.ErrPermission) {
			return commandError{3, err}
		}
		return err
	}
	job, err := selectedLaunchdProfile(p)
	if err != nil {
		return err
	}
	lock, err := openLaunchdLock(p)
	if err != nil {
		return err
	}
	defer lock.Close()
	current, err := loadProfileCtx(ctx, opt.selection)
	if err != nil || current != p {
		return commandError{4, errors.New("profile changed while acquiring service management ownership")}
	}

	return job.apply(ctx, command, opt, provider, emit)
}

func selectedLaunchdProfile(profile service.Profile) (launchdProfile, error) {
	home, err := origins.AccountHome()
	if err != nil {
		return launchdProfile{}, err
	}
	label := "local.haeryong.profile." + profile.ProfileID
	path := filepath.Join(home, "Library", "LaunchAgents", label+".plist")
	return launchdProfile{profile, "gui/" + strconv.Itoa(os.Getuid()), label, path, launchctl}, nil
}

func (job launchdProfile) inspectDirectories(ctx context.Context) error {
	dir := filepath.Dir(job.path)
	for _, path := range []string{filepath.Dir(dir), dir} {
		if err := inspectLaunchAgentsDirectory(ctx, path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	return nil
}

func (job launchdProfile) apply(ctx context.Context, command string, opt options, provider string, emit func(any) error) error {
	dir := filepath.Dir(job.path)
	// A symlink or writable parent must not redirect a no-login install.
	if err := job.inspectDirectories(ctx); err != nil {
		return err
	}
	installed, err := job.read(ctx)
	if err != nil {
		return err
	}
	domainPresent, err := job.guiDomain(ctx)
	if err != nil {
		return err
	}
	var state launchJob
	if domainPresent {
		state, err = job.status(ctx, installed)
		if err != nil {
			return err
		}
	} else if command != "service install" || installed != nil {
		return errors.New("this service operation requires the owner's graphical login domain. Use haeryong daemon run with the same profile selection for foreground operation")
	}
	switch command {
	case "service install":
		fsys := fsFor(ctx)
		for _, path := range []string{filepath.Dir(dir), dir} {
			if err := fsys.Mkdir(path, 0700); err != nil && !errors.Is(err, os.ErrExist) {
				return err
			}
			if err := inspectLaunchAgentsDirectory(ctx, path); err != nil {
				return err
			}
		}
		installedAgent, err := job.install(ctx, installed, state, opt, provider)
		if err != nil {
			return err
		}
		var portOverride any
		portSource := "persisted_config"
		portToken := "<port>"
		if pinned, ok := installedAgent.pinnedPort(job); ok {
			portOverride = pinned
			portSource = "launchd_override"
			portToken = strconv.Itoa(pinned)
		}
		return emit(map[string]any{
			"installed":            true,
			"label":                job.label,
			"profile_id":           job.profile.ProfileID,
			"port_override":        portOverride,
			"port_source":          portSource,
			"precedence":           "foreground --port > launchd --port > network.listener.port",
			"log_paths":            map[string]string{"stdout": job.stdoutLogPath(), "stderr": job.stderrLogPath()},
			"tailscale_serve_hint": fmt.Sprintf("Use `tailscale serve --bg --https=%s http://127.0.0.1:%s` for persistent background routing (foreground `tailscale serve` exits when the terminal closes). Changing port requires re-authentication on the new origin.", portToken, portToken),
		})
	case "service start":
		if installed == nil {
			return commandError{4, errors.New("service is not installed for this profile. Run service install first")}
		}
		if installed.legacy {
			return commandError{4, errors.New("the earlier LaunchAgent has no protected profile binding. Stop any running instance, then run service install from the new executable before starting it")}
		}
		return job.start(ctx, installed, state, emit)
	case "service uninstall":
		if installed != nil {
			if err := job.uninstall(ctx, installed, state); err != nil {
				return err
			}
		}
		return emit(map[string]any{"uninstalled": true, "profile_id": job.profile.ProfileID})
	default:
		return invalid("unknown launchd operation")
	}
}

func openLaunchdLock(p service.Profile) (*os.File, error) {
	f, err := os.OpenFile(filepath.Join(p.DataDir, "runtime", "launchd.lock"), os.O_RDWR|os.O_CREATE|syscall.O_NOFOLLOW, 0600)
	if err != nil {
		return nil, err
	}
	if err := privateLaunchdFile(f); err != nil {
		f.Close()
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, service.ErrLocked
		}
		return nil, err
	}
	return f, nil
}

func privateLaunchdFile(f cmdFile) error {
	return privateLaunchdFileWithFS(osCmdFS{}, f)
}

func privateLaunchdFileWithFS(fsys cmdFS, f cmdFile) error {
	info, err := f.Stat()
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		return commandError{3, errors.New("launchd state must be a private user-owned regular file")}
	}
	return fsys.CheckPrivateFileOwner(info)
}

func inspectLaunchAgentsDirectory(ctx context.Context, path string) error {
	fsys := fsFor(ctx)
	info, err := fsys.Lstat(path)
	if err != nil {
		return err
	}
	if !info.IsDir() || info.Mode().Perm()&022 != 0 {
		return commandError{3, errors.New("LaunchAgent directories must be real, user-owned directories without group/world write access")}
	}
	return fsys.CheckOwnedDir(info)
}

func (job launchdProfile) stdoutLogPath() string {
	return filepath.Join(job.profile.DataDir, "runtime", "daemon.stdout.log")
}

func (job launchdProfile) stderrLogPath() string {
	return filepath.Join(job.profile.DataDir, "runtime", "daemon.stderr.log")
}

func (a launchAgent) pinnedPort(job launchdProfile) (int, bool) {
	baseLen := 1 + len(job.baseArguments())
	if len(a.ProgramArguments) <= baseLen {
		return 0, false
	}
	tail := a.ProgramArguments[baseLen:]
	if len(tail) >= 2 && tail[0] == "--"+managedProfileFlag {
		tail = tail[2:]
	}
	if len(tail) >= 2 && tail[0] == "--port" {
		if port, err := strconv.Atoi(tail[1]); err == nil {
			return port, true
		}
	}
	return 0, false
}

func validateLaunchdPort(ctx context.Context, port int) error {
	if err := appconfig.ValidateReservedPort(port); err != nil {
		return commandError{2, err}
	}
	records, err := configuredOriginRecordsCtx(ctx)
	if err != nil {
		return commandError{4, fmt.Errorf("origin-state/ledger.json could not be verified (%w); recover origin-state/ledger.json or omit --port / choose an unreserved alternate non-privileged port", err)}
	}
	if err := appconfig.ValidatePortAgainstLedger(port, records); err != nil {
		return commandError{2, err}
	}
	return nil
}

func (job launchdProfile) baseArguments() []string {
	args := []string{"daemon", "run", "--profile", job.profile.Name, "--data-dir", job.profile.DataDir}
	if job.profile.VolumeRoot != "" {
		args = append(args, "--volume-root", job.profile.VolumeRoot)
	}
	return args
}

func (job launchdProfile) invocation(path string, opt options, provider string) []string {
	args := append([]string{path}, job.baseArguments()...)
	args = append(args, "--"+managedProfileFlag, job.profile.ProfileID)
	if opt.portSelected {
		args = append(args, "--port", strconv.Itoa(opt.port))
	}
	if provider != "" {
		args = append(args, "--provider-binary", provider)
	}
	return args
}

func validateManagedDaemon(ctx context.Context, opt options, profile service.Profile, provider string) error {
	ownedFlags := 1
	if provider != "" {
		ownedFlags++
	}
	if !opt.profileSelected || opt.selection.DataDir != profile.DataDir || opt.selection.VolumeRoot != profile.VolumeRoot ||
		opt.json || opt.noInput || len(opt.flags) != ownedFlags {
		return managedProfileMismatch()
	}
	job, err := selectedLaunchdProfile(profile)
	if err != nil {
		return err
	}
	if err := job.inspectDirectories(ctx); err != nil {
		return err
	}
	installed, err := job.read(ctx)
	if err != nil {
		return err
	}
	path, err := launchdExecutableCtx(ctx)
	if err != nil {
		return err
	}
	if installed == nil || installed.legacy || !slices.Equal(installed.ProgramArguments, job.invocation(path, opt, provider)) {
		return managedProfileMismatch()
	}
	return nil
}

func (job launchdProfile) read(ctx context.Context) (*launchAgent, error) {
	f, err := fsFor(ctx).OpenFile(job.path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		if errors.Is(err, syscall.ELOOP) || errors.Is(err, os.ErrPermission) {
			return nil, commandError{3, errors.New("cannot open the protected LaunchAgent")}
		}
		return nil, err
	}
	defer f.Close()
	if err := privateLaunchdFileWithFS(fsFor(ctx), f); err != nil {
		return nil, err
	}
	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() == 0 {
		return nil, invalidLaunchAgent()
	}
	env := append(contextrefs.WithoutEnv(os.Environ()), "LC_ALL=C")
	res := runCommandCtx(ctx, "", env, f, "/usr/bin/plutil", "-convert", "json", "-o", "-", "-")
	if res.Err != nil {
		if res.ExitCode == 1 {
			diagnostic := strings.TrimSpace(string(res.Stderr))
			if strings.HasPrefix(diagnostic, "<stdin>: Property List error: ") || diagnostic == "<stdin>: Invalid object in plist for JSON format" {
				return nil, invalidLaunchAgent()
			}
		}
		return nil, fmt.Errorf("cannot decode the installed LaunchAgent: %w", res.Err)
	}
	data := res.Stdout
	var a launchAgent
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&a); err != nil {
		return nil, invalidLaunchAgent()
	}
	if !a.RunAtLoad || a.KeepAlive == nil || *a.KeepAlive || len(a.ProgramArguments) == 0 || !filepath.IsAbs(a.ProgramArguments[0]) {
		return nil, invalidLaunchAgent()
	}
	if a.StandardOutPath != "" && a.StandardOutPath != job.stdoutLogPath() {
		return nil, invalidLaunchAgent()
	}
	if a.StandardErrorPath != "" && a.StandardErrorPath != job.stderrLogPath() {
		return nil, invalidLaunchAgent()
	}
	base := job.baseArguments()
	args := a.ProgramArguments
	if a.Label != job.label || len(args) < 1+len(base) || !slices.Equal(args[1:1+len(base)], base) {
		return nil, managedProfileMismatch()
	}
	tail := args[1+len(base):]
	a.legacy = len(tail) == 0 || tail[0] != "--"+managedProfileFlag
	if !a.legacy {
		if len(tail) < 2 || tail[1] != job.profile.ProfileID {
			return nil, managedProfileMismatch()
		}
		tail = tail[2:]
	}
	if len(tail) >= 2 && tail[0] == "--port" {
		port, err := strconv.Atoi(tail[1])
		if err != nil || port < 1024 || port > 65535 {
			return nil, invalidLaunchAgent()
		}
		tail = tail[2:]
	}
	if len(tail) == 2 && tail[0] == "--provider-binary" && filepath.IsAbs(tail[1]) {
		tail = nil
	}
	if len(tail) != 0 {
		return nil, invalidLaunchAgent()
	}
	return &a, nil
}

func invalidLaunchAgent() error {
	return commandError{4, errors.New("the protected LaunchAgent configuration is malformed or unsupported; preserve it and verify the owning installation")}
}

type launchctlError struct {
	verb string
	code int
	err  error
}

func (e launchctlError) Error() string { return fmt.Sprintf("launchctl %s failed: %v", e.verb, e.err) }
func (e launchctlError) Unwrap() error { return e.err }

func launchctl(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "/bin/launchctl", args...)
	cmd.Env = append(contextrefs.WithoutEnv(os.Environ()), "LC_ALL=C")
	out, err := cmd.CombinedOutput()
	if err != nil {
		var exit *exec.ExitError
		code := -1
		if errors.As(err, &exit) {
			code = exit.ExitCode()
		}
		// Output is used only for exact local state observations. It can
		// contain other jobs and environment data and never enters CLI errors.
		return string(out), launchctlError{args[0], code, err}
	}
	return string(out), nil
}

func launchctlMatches(out string, err error, code int, line string) bool {
	var failure launchctlError
	return errors.As(err, &failure) && failure.code == code && slices.Contains(strings.Split(out, "\n"), line)
}

func (job launchdProfile) guiDomain(ctx context.Context) (bool, error) {
	out, err := job.control(ctx, "print", job.domain)
	if err == nil {
		return true, nil
	}
	uid := strings.TrimPrefix(job.domain, "gui/")
	if launchctlMatches(out, err, 112, "Could not find domain for user gui: "+uid) {
		return false, nil
	}
	return false, fmt.Errorf("cannot inspect the owner's launchd domain: %w", err)
}

func (job launchdProfile) target() string { return job.domain + "/" + job.label }

func (job launchdProfile) status(ctx context.Context, installed *launchAgent) (launchJob, error) {
	out, err := job.control(ctx, "print", job.target())
	if err != nil {
		uid := strings.TrimPrefix(job.domain, "gui/")
		if launchctlMatches(out, err, 113, "Could not find service \""+job.label+"\" in domain for user gui: "+uid) {
			return launchJob{}, nil
		}
		return launchJob{}, err
	}
	if installed == nil || !strings.Contains(out, "\n\tpath = "+job.path+"\n") || !strings.Contains(out, "\n\tprogram = "+installed.ProgramArguments[0]+"\n") {
		return launchJob{}, commandError{3, errors.New("live launchd job does not match the installed Haeryong LaunchAgent")}
	}
	observed := launchJob{loaded: true}
	for line := range strings.SplitSeq(out, "\n") {
		if !strings.HasPrefix(line, "\t") {
			continue
		}
		name, value, _ := strings.Cut(line[1:], " = ")
		switch name {
		case "pid":
			pid, err := strconv.Atoi(value)
			if err != nil || pid <= 0 {
				return launchJob{}, errors.New("launchctl reported an invalid managed process ID")
			}
			observed.pid = pid
		case "last exit code":
			if code, err := strconv.Atoi(value); err == nil {
				observed.lastExit, observed.lastExitSeen = code, true
			}
		case "state":
			switch value {
			case "running", "not running", "spawn scheduled", "waiting", "exited":
				observed.state = value
			}
		}
	}
	return observed, nil
}

func launchdExecutableCtx(ctx context.Context) (string, error) {
	if env := envFrom(ctx); env != nil && env.Executable != nil {
		return env.Executable()
	}
	return launchdExecutable()
}

func launchdExecutable() (string, error) {
	path, err := os.Executable()
	if err != nil {
		return "", err
	}
	return filepath.EvalSymlinks(path)
}

func (job launchdProfile) install(ctx context.Context, installed *launchAgent, state launchJob, opt options, provider string) (launchAgent, error) {
	path, err := launchdExecutableCtx(ctx)
	if err != nil {
		return launchAgent{}, err
	}
	args := job.invocation(path, opt, provider)
	keepAlive := false
	desired := launchAgent{
		Label:             job.label,
		ProgramArguments:  args,
		RunAtLoad:         true,
		KeepAlive:         &keepAlive,
		StandardOutPath:   job.stdoutLogPath(),
		StandardErrorPath: job.stderrLogPath(),
	}
	if installed != nil {
		previous := installed.ProgramArguments
		legacyOptionsStart := 1 + len(job.baseArguments())
		boundOptionsStart := legacyOptionsStart + 2
		previousOptionsStart := boundOptionsStart
		if installed.legacy {
			previousOptionsStart = legacyOptionsStart
		}
		requestedOptions := args[boundOptionsStart:]
		previousOptions := previous[previousOptionsStart:]
		// Preserve the entire existing selection. Explicit conflicting settings
		// require uninstall and install, which are separate user operations.
		for _, flag := range []string{"--port", "--provider-binary"} {
			index := slices.Index(requestedOptions, flag)
			if index >= 0 {
				oldIndex := slices.Index(previousOptions, flag)
				if oldIndex < 0 || requestedOptions[index+1] != previousOptions[oldIndex+1] {
					if flag == "--port" {
						return launchAgent{}, commandError{4, fmt.Errorf("reinstall preserves %s. Stop the verified service, run service uninstall, then run service install (omit --port to follow persisted network.listener.port or pass an unreserved --port); changing port requires re-authentication and Tailscale Serve cutover (`tailscale serve --bg --https=<port> http://127.0.0.1:<port>`)", flag)}
					}
					return launchAgent{}, commandError{4, fmt.Errorf("reinstall preserves %s. Uninstall first to change it", flag)}
				}
			}
		}
		desired.ProgramArguments = append(args[:boundOptionsStart], previousOptions...)
		if pinned, ok := desired.pinnedPort(job); ok {
			if err := validateLaunchdPort(ctx, pinned); err != nil {
				return launchAgent{}, err
			}
		}
		if slices.Equal(previous, desired.ProgramArguments) &&
			installed.StandardOutPath == desired.StandardOutPath &&
			installed.StandardErrorPath == desired.StandardErrorPath {
			return desired, nil
		}
		if state.startPending() {
			return launchAgent{}, commandError{4, errors.New("stop the managed service before changing its executable path")}
		}
		if state.loaded {
			if err := job.bootout(ctx, installed, 0); err != nil {
				return launchAgent{}, err
			}
		}
	} else if opt.portSelected {
		if err := validateLaunchdPort(ctx, opt.port); err != nil {
			return launchAgent{}, err
		}
	}
	if err := writeLaunchAgent(ctx, job.path, desired); err != nil {
		return launchAgent{}, err
	}
	return desired, nil
}

func writeLaunchAgent(ctx context.Context, path string, agent launchAgent) error {
	data, err := json.Marshal(agent)
	if err != nil {
		return err
	}
	env := contextrefs.WithoutEnv(os.Environ())
	res := runCommandCtx(ctx, "", env, bytes.NewReader(data), "/usr/bin/plutil", "-convert", "xml1", "-o", "-", "-")
	if res.Err != nil {
		return fmt.Errorf("encode LaunchAgent: %w", res.Err)
	}
	xml := res.Stdout
	fsys := fsFor(ctx)
	dir := filepath.Dir(path)
	f, err := fsys.CreateTemp(dir, ".haeryong-launch-agent-*")
	if err != nil {
		return err
	}
	defer fsys.Remove(f.Name())
	_, writeErr := f.Write(xml)
	if err := errors.Join(writeErr, f.Sync(), f.Close()); err != nil {
		return err
	}
	if err := fsys.Rename(f.Name(), path); err != nil {
		return err
	}
	return fsys.SyncDir(dir)
}

func (job launchdProfile) start(ctx context.Context, installed *launchAgent, state launchJob, emit func(any) error) error {
	if pinned, ok := installed.pinnedPort(job); ok {
		if err := validateLaunchdPort(ctx, pinned); err != nil {
			return err
		}
	}
	wait, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if !state.startPending() {
		// A writer launched in the foreground must not be adopted as a
		// launchd service or stopped to make room for this command.
		lock, err := openWriterCtx(ctx, service.Selection{Profile: job.profile.Name, DataDir: job.profile.DataDir})
		if err != nil {
			return err
		}
		if err := lock.Close(); err != nil {
			return err
		}
		if !state.loaded {
			if _, err := job.control(wait, "bootstrap", job.domain, job.path); err != nil {
				return errors.Join(err, state.startFailure())
			}
		} else if _, err := job.control(wait, "kickstart", job.target()); err != nil {
			return errors.Join(err, state.startFailure())
		}
	}
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()
	for {
		observed, err := job.status(wait, installed)
		if err != nil {
			if wait.Err() != nil {
				return state.startFailure()
			}
			return err
		}
		state = observed
		if state.pid != 0 {
			actual, err := job.startIdentity(wait, installed, state.pid)
			if err != nil {
				if wait.Err() != nil {
					return state.startFailure()
				}
				return err
			}
			if actual.ControlReady {
				return emit(actual)
			}
		}
		select {
		case <-wait.Done():
			return state.startFailure()
		case <-ticker.C:
		}
	}
}

func (job launchdProfile) startIdentity(ctx context.Context, installed *launchAgent, pid int) (service.Identity, error) {
	// An abrupt exit can leave discovery in place until the new process
	// publishes. Only a live authenticated publication can establish a conflict.
	id, err := readDiscoveryCtx(ctx, job.profile)
	if err != nil {
		return service.Identity{}, nil
	}
	actual, err := verifyLocalCtx(ctx, job.profile, id)
	if err != nil {
		return service.Identity{}, nil
	}
	confirmed, err := job.status(ctx, installed)
	if err != nil || confirmed.pid != pid {
		return service.Identity{}, err
	}
	bound, err := readDiscoveryProcCtx(ctx, job.profile, pid)
	if err == nil && bound == actual {
		return actual, nil
	}
	if errors.Is(err, service.ErrDiscoveryProcessMismatch) {
		// Recheck the publication in case it changed during verification.
		if current, err := readDiscoveryCtx(ctx, job.profile); err == nil && current == actual {
			return service.Identity{}, commandError{3, service.ErrDiscoveryProcessMismatch}
		}
	}
	return service.Identity{}, nil
}

func (job launchJob) startPending() bool {
	return job.pid != 0 || job.state == "running" || job.state == "spawn scheduled"
}

func (job launchJob) startFailure() error {
	state := job.state
	if !job.loaded {
		state = "not loaded"
	} else if state == "" {
		state = "unknown"
	}
	diagnostic := "launchd state: " + state
	if job.startPending() {
		return fmt.Errorf("launchd start was still pending at the last observation (%s). Retry service start with the same profile selection to check the existing job", diagnostic)
	}
	if (state == "not running" || state == "exited") && job.lastExitSeen && job.lastExit != 0 {
		return fmt.Errorf("launchd did not establish readiness and last reported a stopped job (%s, last reported exit: %d). After confirming the job is stopped, run haeryong daemon run with the same profile and install options for foreground diagnostics", diagnostic, job.lastExit)
	}
	return fmt.Errorf("launchd start did not establish verified local service identity (%s). Retry service start with the same profile selection", diagnostic)
}

func (job launchdProfile) bootout(ctx context.Context, agent *launchAgent, drainedPID int) error {
	current, err := job.status(ctx, agent)
	if err != nil || !current.loaded {
		return err
	}
	if current.pid != 0 && current.pid != drainedPID {
		return commandError{4, errors.New("launchd process changed before unloading the selected agent")}
	}
	if _, err := job.control(ctx, "bootout", job.target()); err != nil {
		return err
	}
	remaining, err := job.status(ctx, agent)
	if err != nil {
		return err
	}
	if remaining.loaded {
		return errors.New("launchd did not unload the selected profile")
	}
	return nil
}

func (job launchdProfile) uninstall(ctx context.Context, installed *launchAgent, state launchJob) error {
	if state.pid != 0 {
		id, err := readDiscoveryProcCtx(ctx, job.profile, state.pid)
		if err != nil {
			return commandError{3, fmt.Errorf("cannot authenticate service for graceful uninstall: %w", err)}
		}
		if err := stopService(ctx, job.profile, id); err != nil {
			return err
		}
	}
	if state.loaded {
		if err := job.bootout(ctx, installed, state.pid); err != nil {
			return err
		}
	}
	fsys := fsFor(ctx)
	if err := fsys.Remove(job.path); err != nil {
		return err
	}
	return fsys.SyncDir(filepath.Dir(job.path))
}
