package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"math"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"syscall"
	"time"

	appconfig "github.com/timson/k9s-hotas/internal/config"
	"github.com/timson/k9s-hotas/internal/controller"
	"github.com/timson/k9s-hotas/internal/k9s"
	"github.com/timson/k9s-hotas/internal/mapping"
	hotasplugin "github.com/timson/k9s-hotas/internal/plugin"
	"github.com/timson/k9s-hotas/internal/runstate"
	"github.com/timson/k9s-hotas/internal/safety"
	"github.com/timson/k9s-hotas/internal/scale"
)

var version = "0.1.0-dev"

func main() {
	// SDL's event subsystem is main-thread sensitive on macOS.
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	os.Exit(run(os.Args[1:], os.Stdin, os.Stdout, os.Stderr))
}

func run(args []string, stdin *os.File, stdout, stderr io.Writer) int {
	if len(args) == 0 {
		printUsage(stderr)
		return 2
	}
	var err error
	switch args[0] {
	case "help", "-h", "--help":
		printUsage(stdout)
		return 0
	case "version", "--version":
		_, err = fmt.Fprintln(stdout, version)
	case "probe":
		err = runProbe(args[1:], stdout, stderr)
	case "calibrate":
		err = runCalibrate(args[1:], stdout, stderr)
	case "plugins":
		err = runPlugins(args[1:], stdout, stderr)
	case "request":
		err = runRequest(args[1:])
	case "run":
		err = runK9s(args[1:], stdin, stdout, stderr)
	default:
		err = fmt.Errorf("unknown command %q", args[0])
	}
	if errors.Is(err, flag.ErrHelp) {
		return 0
	}
	if err != nil {
		_, _ = fmt.Fprintf(stderr, "k9s-hotas: %v\n", err)
		return 1
	}
	return 0
}

func runRequest(args []string) error {
	if len(args) == 0 {
		return errors.New("request kind is required: scale, restart-workload, restart-pod, or delete")
	}
	kind := runstate.RequestKind(args[0])
	flags := flag.NewFlagSet("request", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	target := &runstate.ResourceTarget{}
	flags.StringVar(&target.Group, "resource-group", "", "selected Kubernetes resource group")
	flags.StringVar(&target.Version, "resource-version", "", "selected Kubernetes resource version")
	flags.StringVar(&target.Resource, "resource-name", "", "selected Kubernetes resource name")
	flags.StringVar(&target.Namespace, "namespace", "", "selected object namespace")
	flags.StringVar(&target.Name, "name", "", "selected object name")
	flags.StringVar(&target.Context, "context", "", "selected Kubernetes context")
	flags.StringVar(&target.Kubeconfig, "kubeconfig", "", "selected kubeconfig")
	if err := flags.Parse(args[1:]); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("unexpected request arguments: %s", strings.Join(flags.Args(), " "))
	}
	if kind != runstate.RequestScale {
		if len(args) != 1 {
			return fmt.Errorf("request metadata is only supported for scale requests")
		}
		target = nil
	}
	statePath := os.Getenv(runstate.StatePathEnv)
	if statePath == "" {
		return fmt.Errorf("%s is not set; run this request through k9s-hotas", runstate.StatePathEnv)
	}
	return runstate.SubmitRequestFor(statePath, kind, target)
}

func printUsage(writer io.Writer) {
	_, _ = fmt.Fprint(writer, `k9s-hotas - control k9s with a joystick or HOTAS

Usage:
  k9s-hotas probe [flags]
  k9s-hotas calibrate [flags]
  k9s-hotas plugins [flags]
  k9s-hotas run --config PATH [-- k9s flags]
  k9s-hotas version

Commands:
  probe       List SDL joysticks and print live axes, hats, and buttons
  calibrate   Interactively create a read-only navigation configuration
  plugins     Print or install the resource-scoped k9s plugin definitions
  run         Launch k9s and inject mapped input (read-only by default)

Run "k9s-hotas COMMAND --help" for command-specific flags.
`)
}

type deviceFlags struct {
	index int
	guid  string
	name  string
}

func addDeviceFlags(flags *flag.FlagSet) *deviceFlags {
	device := &deviceFlags{index: -1}
	flags.IntVar(&device.index, "device", -1, "SDL device index (used when no GUID or name is supplied)")
	flags.StringVar(&device.guid, "guid", "", "exact SDL joystick GUID")
	flags.StringVar(&device.name, "name", "", "case-insensitive substring of the joystick name")
	return device
}

func (d deviceFlags) selector() controller.Selector {
	selector := controller.Selector{GUID: d.guid, NameContains: d.name}
	if d.index >= 0 {
		selector.Index = intPointer(d.index)
	}
	return selector
}

func runProbe(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("probe", flag.ContinueOnError)
	flags.SetOutput(stderr)
	device := addDeviceFlags(flags)
	listOnly := flags.Bool("list", false, "list detected devices without listening for events")
	if err := flags.Parse(args); err != nil {
		return err
	}

	backend, err := controller.NewSDL()
	if err != nil {
		return err
	}
	defer backend.Close()

	devices := backend.List()
	if len(devices) == 0 {
		return errors.New("no SDL joysticks found; connect a joystick or HOTAS and try again")
	}
	_, _ = fmt.Fprintln(stdout, "Detected SDL joysticks:")
	for _, info := range devices {
		_, _ = fmt.Fprintf(stdout, "  %s\n", info)
	}
	if *listOnly {
		return nil
	}

	info, err := backend.Open(device.selector())
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "\nListening to %s\n", info)
	printSnapshot(stdout, backend)
	_, _ = fmt.Fprintln(stdout, "Move controls; press Ctrl-C to stop.")

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	lastAxis := make(map[int]int)
	lastAxisPrint := make(map[int]time.Time)
	for {
		select {
		case <-ctx.Done():
			return nil
		default:
		}
		event, ok, err := backend.Poll(50 * time.Millisecond)
		if err != nil {
			return err
		}
		if !ok {
			continue
		}
		if event.Kind == controller.EventDisconnected {
			return errors.New("joystick disconnected")
		}
		if event.Kind == controller.EventAxis {
			previous, seen := lastAxis[event.Index]
			lastAxis[event.Index] = event.Value
			if seen && abs(event.Value-previous) < 128 && event.At.Sub(lastAxisPrint[event.Index]) < 100*time.Millisecond {
				continue
			}
			lastAxisPrint[event.Index] = event.At
		}
		_, _ = fmt.Fprintln(stdout, formatEvent(event))
	}
}

type calibrationStep struct {
	action string
	prompt string
	repeat bool
}

var calibrationSteps = []calibrationStep{
	{action: "nav.up", prompt: "Move selection UP", repeat: true},
	{action: "nav.down", prompt: "Move selection DOWN", repeat: true},
	{action: "view.back", prompt: "Go BACK / close a view"},
	{action: "item.open", prompt: "OPEN the selected item"},
	{action: "item.mark", prompt: "MARK or unmark the selected item"},
	{action: "resource.previous", prompt: "Select the PREVIOUS resource type"},
	{action: "resource.next", prompt: "Select the NEXT resource type"},
	{action: "page.up", prompt: "Move one PAGE UP", repeat: true},
	{action: "page.down", prompt: "Move one PAGE DOWN", repeat: true},
}

func runCalibrate(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("calibrate", flag.ContinueOnError)
	flags.SetOutput(stderr)
	device := addDeviceFlags(flags)
	output := flags.String("output", "stecs.yaml", "configuration file to create")
	force := flags.Bool("force", false, "replace an existing output file")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if !*force {
		if _, err := os.Stat(*output); err == nil {
			return fmt.Errorf("output %q already exists; use --force to replace it", *output)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}

	backend, err := controller.NewSDL()
	if err != nil {
		return err
	}
	defer backend.Close()
	info, err := backend.Open(device.selector())
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "Calibrating %s\n", info)
	_, _ = fmt.Fprintln(stdout, "Axes are intentionally ignored in navigation-only mode. Press Ctrl-C to cancel.")
	_, _ = fmt.Fprintln(stdout)

	snapshot, err := backend.Snapshot()
	if err != nil {
		return err
	}
	hatValues := make(map[int]int, len(snapshot.Hats))
	for index, value := range snapshot.Hats {
		hatValues[index] = int(value)
	}
	used := make(map[string]bool)
	bindings := make(map[string]appconfig.Binding, len(calibrationSteps))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	for stepIndex, step := range calibrationSteps {
		_, _ = fmt.Fprintf(stdout, "[%d/%d] %s: ", stepIndex+1, len(calibrationSteps), step.prompt)
		input, err := captureInput(ctx, backend, hatValues, used, stdout)
		if err != nil {
			return err
		}
		key := input.String()
		used[key] = true
		bindings[key] = appconfig.Binding{Action: step.action, Repeat: step.repeat}
		_, _ = fmt.Fprintf(stdout, "%s\n", key)
	}

	config := appconfig.Default()
	config.Device.Index = intPointer(info.Index)
	config.Device.GUID = info.GUID
	config.Device.NameContains = info.Name
	config.Bindings = bindings
	if err := appconfig.Save(*output, config); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "\nWrote %s. Test it with:\n  k9s-hotas run --config %s\n", *output, *output)
	return nil
}

func captureInput(
	ctx context.Context,
	backend *controller.SDL,
	hatValues map[int]int,
	used map[string]bool,
	stdout io.Writer,
) (mapping.Input, error) {
	for {
		select {
		case <-ctx.Done():
			return mapping.Input{}, ctx.Err()
		default:
		}
		event, ok, err := backend.Poll(50 * time.Millisecond)
		if err != nil {
			return mapping.Input{}, err
		}
		if !ok {
			continue
		}
		if event.Kind == controller.EventDisconnected {
			return mapping.Input{}, errors.New("joystick disconnected")
		}
		previousHat := 0
		if event.Kind == controller.EventHat {
			previousHat = hatValues[event.Index]
			hatValues[event.Index] = event.Value
		}
		for _, input := range mapping.PressedInputs(event, previousHat) {
			if used[input.String()] {
				_, _ = fmt.Fprintf(stdout, "\n  %s is already assigned; try another control: ", input)
				continue
			}
			return input, nil
		}
	}
}

func runPlugins(args []string, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("plugins", flag.ContinueOnError)
	flags.SetOutput(stderr)
	output := flags.String("output", "", "write plugin YAML to this path instead of stdout")
	command := flags.String("command", "", "absolute k9s-hotas binary path embedded in the plugins")
	force := flags.Bool("force", false, "replace an existing output file")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if flags.NArg() != 0 {
		return fmt.Errorf("plugins does not accept positional arguments")
	}
	if *command == "" {
		executable, err := os.Executable()
		if err != nil {
			return fmt.Errorf("locate k9s-hotas executable: %w", err)
		}
		*command = executable
	}
	absoluteCommand, err := filepath.Abs(*command)
	if err != nil {
		return fmt.Errorf("resolve plugin command path: %w", err)
	}
	data, err := hotasplugin.Render(absoluteCommand)
	if err != nil {
		return err
	}
	if *output == "" {
		_, err = stdout.Write(data)
		return err
	}
	if err := writeGeneratedFile(*output, data, *force); err != nil {
		return err
	}
	_, _ = fmt.Fprintf(stdout, "Wrote k9s plugins to %s\n", *output)
	return nil
}

func writeGeneratedFile(path string, data []byte, force bool) error {
	if !force {
		if _, err := os.Stat(path); err == nil {
			return fmt.Errorf("output %q already exists; use --force to replace it", path)
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	temporary, err := os.CreateTemp(dir, ".k9s-hotas-plugins-*.yaml")
	if err != nil {
		return err
	}
	temporaryPath := temporary.Name()
	defer func() { _ = os.Remove(temporaryPath) }()
	if err := temporary.Chmod(0o644); err != nil {
		_ = temporary.Close()
		return err
	}
	if _, err := temporary.Write(data); err != nil {
		_ = temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	if err := os.Rename(temporaryPath, path); err != nil {
		return err
	}
	return nil
}

func runK9s(args []string, stdin *os.File, stdout, stderr io.Writer) error {
	flags := flag.NewFlagSet("run", flag.ContinueOnError)
	flags.SetOutput(stderr)
	configPath := flags.String("config", "stecs.yaml", "path to the controller configuration")
	allowMutations := flags.Bool("allow-mutations", false, "permit configured mutation actions; starts in SAFE mode")
	showModeTitle := flags.Bool("mode-title", true, "show the current HOTAS safety mode in the terminal title")
	if err := flags.Parse(args); err != nil {
		return err
	}

	config, err := appconfig.Load(*configPath)
	if err != nil {
		return err
	}
	if *allowMutations && !config.Mutations.Enabled {
		return errors.New("--allow-mutations also requires mutations.enabled: true in the configuration")
	}
	mutationsEnabled := *allowMutations && config.Mutations.Enabled
	mapper, err := mapping.New(config.Bindings, config.Repeat)
	if err != nil {
		return fmt.Errorf("create input mapper: %w", err)
	}
	encoder, err := k9s.NewEncoder(config.Resources)
	if err != nil {
		return fmt.Errorf("create k9s encoder: %w", err)
	}

	backend, err := controller.NewSDL()
	if err != nil {
		return err
	}
	defer backend.Close()
	info, err := backend.Open(controller.Selector{
		Index:        config.Device.Index,
		GUID:         config.Device.GUID,
		NameContains: config.Device.NameContains,
	})
	if err != nil {
		return err
	}

	var scaleController *scale.ProfileController
	var hpaResolver *scale.HPAResolver
	var pendingReplicas *int
	var scaleState scale.ProfileState
	if config.Scale.Axis != nil {
		profiles := make([]scale.Profile, 0, len(config.Scale.Profiles))
		for _, profile := range config.Scale.Profiles {
			profiles = append(profiles, scale.Profile{
				Name:         profile.Name,
				Min:          profile.MinReplicas,
				Max:          profile.MaxReplicas,
				RequireAdmin: profile.RequireAdmin,
			})
		}
		scaleController, err = scale.NewProfileController(
			*config.Scale.Axis,
			config.Scale.MinRaw,
			config.Scale.MaxRaw,
			config.Scale.Invert,
			config.Scale.Hysteresis,
			scale.Bounds{Min: config.Scale.Auto.MinReplicas, Max: config.Scale.Auto.MaxReplicas},
			profiles,
			config.Scale.DefaultProfile,
		)
		if err != nil {
			return fmt.Errorf("create throttle profile controller: %w", err)
		}
		if config.Scale.Auto.DiscoverHPA {
			hpaResolver, err = scale.NewHPAResolver(
				config.Scale.Auto.Kubectl,
				time.Duration(config.Scale.Auto.TimeoutMS)*time.Millisecond,
			)
			if err != nil {
				return fmt.Errorf("create HPA bounds resolver: %w", err)
			}
		}
		deviceSnapshot, err := backend.Snapshot()
		if err != nil {
			return err
		}
		if *config.Scale.Axis >= len(deviceSnapshot.Axes) {
			return fmt.Errorf("scale axis %d does not exist; controller has %d axes", *config.Scale.Axis, len(deviceSnapshot.Axes))
		}
		target, _ := scaleController.Handle(controller.Event{
			Kind:  controller.EventAxis,
			Index: *config.Scale.Axis,
			Value: int(deviceSnapshot.Axes[*config.Scale.Axis]),
		})
		pendingReplicas = intPointer(target)
		scaleState = scaleController.State()
	}

	gate := safety.NewGate(mutationsEnabled)
	runtimeStore, err := runstate.New(runstate.Snapshot{
		MutationsEnabled:   mutationsEnabled,
		Mode:               string(gate.Mode()),
		PendingReplicas:    pendingReplicas,
		AllowScaleToZero:   config.Scale.AllowZero,
		ScaleProfile:       scaleState.Name,
		ScaleMin:           scaleState.Bounds.Min,
		ScaleMax:           scaleState.Bounds.Max,
		ScaleSource:        scaleState.Bounds.Source,
		ScaleRequiresAdmin: scaleState.RequireAdmin,
	})
	if err != nil {
		return err
	}
	defer func() { _ = runtimeStore.Close() }()

	k9sArgs := k9sLaunchArgs(config.K9s.Args, flags.Args(), mutationsEnabled)
	_, _ = fmt.Fprintf(stderr, "Using controller: %s\n", info)
	if mutationsEnabled {
		_, _ = fmt.Fprintln(stderr, "MUTATIONS ENABLED; controller mode starts SAFE.")
	} else {
		_, _ = fmt.Fprintln(stderr, "Launching k9s in forced read-only mode...")
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	session, err := k9s.StartSession(
		ctx,
		config.K9s.Binary,
		k9sArgs,
		stdin,
		stdout,
		map[string]string{runstate.StatePathEnv: runtimeStore.Path()},
	)
	if err != nil {
		return fmt.Errorf("start k9s: %w", err)
	}
	defer session.Close()
	modeStatus := newModeIndicator(stderr, *showModeTitle)
	modeStatus.Set(gate.Mode(), scaleProfileLabel(scaleController), time.Now())
	defer modeStatus.Stop()
	nativeDialogs := &k9s.NativeDialogs{}
	var lastScaleTarget *runstate.ResourceTarget
	scaleRequestActive := false
	userInput := session.UserInput()

	for {
		select {
		case <-ctx.Done():
			return nil
		case sessionErr := <-session.Done():
			return sessionErr
		default:
		}

		drainingInput := true
		for drainingInput && userInput != nil {
			select {
			case data, open := <-userInput:
				if !open {
					userInput = nil
					continue
				}
				nativeDialogs.ObserveUserInput(data)
			default:
				drainingInput = false
			}
		}

		now := time.Now()
		modeStatus.Refresh(gate.Mode(), scaleProfileLabel(scaleController), now)
		if keys := nativeDialogs.CancelExpired(now); len(keys) > 0 {
			if err := session.Inject(keys); err != nil {
				return fmt.Errorf("cancel expired native k9s dialog: %w", err)
			}
		}
		if scaleRequestActive && !nativeDialogs.Active() {
			scaleRequestActive = false
			lastScaleTarget = nil
			if scaleController != nil && scaleController.State().Name == scale.AutoProfile {
				_, _ = scaleController.ResetAutoBounds()
				if err := updateScaleRuntimeState(runtimeStore, scaleController); err != nil {
					return err
				}
				modeStatus.Set(gate.Mode(), scaleProfileLabel(scaleController), time.Now())
			}
		}
		requests, err := runtimeStore.DrainRequests()
		if err != nil {
			return err
		}
		for _, request := range requests {
			if nativeDialogs.Active() {
				_, _ = fmt.Fprint(stderr, "\a")
				continue
			}
			mappedAction, err := nativeRequestAction(request.Kind)
			if err != nil {
				return err
			}
			decision := gate.Decide(mappedAction)
			if decision.Denied {
				_, _ = fmt.Fprint(stderr, "\a")
				continue
			}
			if request.Kind == runstate.RequestScale && scaleController != nil {
				lastScaleTarget = copyResourceTarget(request.Target)
				if scaleController.State().Name == scale.AutoProfile {
					resolveAutoScaleBounds(ctx, hpaResolver, scaleController, lastScaleTarget)
				}
				if err := updateScaleRuntimeState(runtimeStore, scaleController); err != nil {
					return err
				}
				modeStatus.Set(gate.Mode(), scaleProfileLabel(scaleController), time.Now())
			}
			snapshot := runtimeStore.Snapshot()
			if request.Kind == runstate.RequestScale && !nativeScaleTargetAllowed(
				snapshot.PendingReplicas,
				snapshot.AllowScaleToZero,
				snapshot.ScaleRequiresAdmin,
				decision.Mode,
			) {
				_, _ = fmt.Fprint(stderr, "\a")
				continue
			}
			keys, err := nativeDialogs.Open(request.Kind, snapshot.PendingReplicas, now)
			if err != nil {
				return err
			}
			if err := session.Inject(keys); err != nil {
				return fmt.Errorf("open native k9s %s dialog: %w", request.Kind, err)
			}
			if request.Kind == runstate.RequestScale {
				scaleRequestActive = true
			}
		}

		event, ok, err := backend.Poll(20 * time.Millisecond)
		if err != nil {
			return err
		}
		if ok && event.Kind == controller.EventDisconnected {
			return errors.New("joystick disconnected; k9s session stopped")
		}
		if ok && scaleController != nil {
			if target, changed := scaleController.Handle(event); changed {
				if err := updateScaleRuntimeState(runtimeStore, scaleController); err != nil {
					return err
				}
				if kind, _, active := nativeDialogs.Current(); active && kind == runstate.RequestScale {
					if !nativeScaleTargetAllowed(
						intPointer(target),
						config.Scale.AllowZero,
						scaleController.State().RequireAdmin,
						gate.Mode(),
					) {
						if err := session.Inject(nativeDialogs.Cancel()); err != nil {
							return fmt.Errorf("cancel disallowed native scale dialog: %w", err)
						}
						_, _ = fmt.Fprint(stderr, "\a")
					} else if keys := nativeDialogs.UpdateScaleTarget(target, time.Now()); len(keys) > 0 {
						if err := session.Inject(keys); err != nil {
							return fmt.Errorf("update native k9s scale input: %w", err)
						}
					}
				}
			}
		}
		actions := make([]string, 0, 2)
		if ok {
			actions = append(actions, mapper.Handle(event)...)
		}
		actions = append(actions, mapper.Tick(time.Now())...)
		for _, mappedAction := range actions {
			if profileAction := contextualScaleProfileAction(mappedAction, nativeDialogs); profileAction != "" {
				mappedAction = profileAction
			}
			if scale.IsProfileAction(mappedAction) {
				if scaleController == nil {
					_, _ = fmt.Fprint(stderr, "\a")
					continue
				}
				state, err := scaleController.ApplyAction(mappedAction)
				if err != nil {
					return err
				}
				kind, _, dialogActive := nativeDialogs.Current()
				scaleDialogActive := dialogActive && kind == runstate.RequestScale
				if state.Name == scale.AutoProfile {
					if scaleDialogActive {
						resolveAutoScaleBounds(ctx, hpaResolver, scaleController, lastScaleTarget)
					} else {
						_, _ = scaleController.ResetAutoBounds()
					}
					state = scaleController.State()
				}
				if err := updateScaleRuntimeState(runtimeStore, scaleController); err != nil {
					return err
				}
				modeStatus.Set(gate.Mode(), state.Label(), time.Now())
				if scaleDialogActive && state.HasTarget {
					if !nativeScaleTargetAllowed(
						intPointer(state.Target),
						config.Scale.AllowZero,
						state.RequireAdmin,
						gate.Mode(),
					) {
						if err := session.Inject(nativeDialogs.Cancel()); err != nil {
							return fmt.Errorf("cancel disallowed native scale dialog: %w", err)
						}
						_, _ = fmt.Fprint(stderr, "\a")
					} else if keys := nativeDialogs.UpdateScaleTarget(state.Target, time.Now()); len(keys) > 0 {
						if err := session.Inject(keys); err != nil {
							return fmt.Errorf("update native k9s scale input: %w", err)
						}
					}
				}
				continue
			}
			if strings.HasPrefix(mappedAction, "resource.") && nativeDialogs.Active() {
				_, _ = fmt.Fprint(stderr, "\a")
				continue
			}
			decision := gate.Decide(mappedAction)
			if decision.ModeChanged {
				if err := runtimeStore.Update(func(snapshot *runstate.Snapshot) {
					snapshot.Mode = string(decision.Mode)
				}); err != nil {
					return err
				}
				modeStatus.Set(decision.Mode, scaleProfileLabel(scaleController), time.Now())
				if !nativeDialogAllowed(
					nativeDialogs,
					decision.Mode,
					config.Scale.AllowZero,
					scaleController != nil && scaleController.State().RequireAdmin,
				) {
					if err := session.Inject(nativeDialogs.Cancel()); err != nil {
						return fmt.Errorf("cancel disarmed native k9s dialog: %w", err)
					}
				}
			}
			if decision.Denied {
				_, _ = fmt.Fprint(stderr, "\a")
				continue
			}
			if !decision.Forward {
				continue
			}
			nativeDialogs.ObserveMappedAction(mappedAction)
			keys, err := encoder.Encode(mappedAction)
			if err != nil {
				return err
			}
			if err := session.Inject(keys); err != nil {
				return fmt.Errorf("inject %s: %w", mappedAction, err)
			}
		}
	}
}

func k9sLaunchArgs(configured, supplied []string, mutationsEnabled bool) []string {
	args := make([]string, 0, len(configured)+len(supplied)+1)
	args = append(args, configured...)
	args = append(args, supplied...)
	if mutationsEnabled {
		return append(args, "--write")
	}
	return append(args, "--readonly")
}

func nativeRequestAction(kind runstate.RequestKind) (string, error) {
	switch kind {
	case runstate.RequestScale:
		return "resource.scale", nil
	case runstate.RequestRestartWorkload, runstate.RequestRestartPod:
		return "resource.restart", nil
	case runstate.RequestDelete:
		return "resource.delete", nil
	default:
		return "", fmt.Errorf("unsupported native k9s request %q", kind)
	}
}

func scaleProfileLabel(controller *scale.ProfileController) string {
	if controller == nil {
		return ""
	}
	return controller.State().Label()
}

func updateScaleRuntimeState(store *runstate.Store, controller *scale.ProfileController) error {
	state := controller.State()
	return store.Update(func(snapshot *runstate.Snapshot) {
		if state.HasTarget {
			snapshot.PendingReplicas = intPointer(state.Target)
		} else {
			snapshot.PendingReplicas = nil
		}
		snapshot.ScaleProfile = state.Name
		snapshot.ScaleMin = state.Bounds.Min
		snapshot.ScaleMax = state.Bounds.Max
		snapshot.ScaleSource = state.Bounds.Source
		snapshot.ScaleRequiresAdmin = state.RequireAdmin
	})
}

func resolveAutoScaleBounds(
	ctx context.Context,
	resolver *scale.HPAResolver,
	controller *scale.ProfileController,
	target *runstate.ResourceTarget,
) {
	if resolver != nil && target != nil {
		if bounds, found, err := resolver.Resolve(ctx, *target); err == nil && found {
			if _, _, err := controller.SetAutoBounds(bounds); err == nil {
				return
			}
		}
	}
	_, _ = controller.ResetAutoBounds()
}

func copyResourceTarget(target *runstate.ResourceTarget) *runstate.ResourceTarget {
	if target == nil {
		return nil
	}
	copy := *target
	return &copy
}

func contextualScaleProfileAction(action string, dialogs *k9s.NativeDialogs) string {
	kind, _, active := dialogs.Current()
	if !active || kind != runstate.RequestScale {
		return ""
	}
	switch action {
	case "page.up":
		return scale.ProfileActionPrefix + "previous"
	case "page.down":
		return scale.ProfileActionPrefix + "next"
	default:
		return ""
	}
}

func nativeDialogAllowed(
	dialogs *k9s.NativeDialogs,
	mode safety.Mode,
	allowScaleToZero bool,
	scaleRequiresAdmin bool,
) bool {
	kind, target, active := dialogs.Current()
	if !active {
		return true
	}
	switch kind {
	case runstate.RequestScale:
		return nativeScaleTargetAllowed(target, allowScaleToZero, scaleRequiresAdmin, mode)
	case runstate.RequestRestartWorkload, runstate.RequestRestartPod:
		return mode == safety.ModeOperate || mode == safety.ModeAdmin
	case runstate.RequestDelete:
		return mode == safety.ModeAdmin
	default:
		return false
	}
}

func nativeScaleTargetAllowed(target *int, allowScaleToZero, requireAdmin bool, mode safety.Mode) bool {
	if target == nil || (mode != safety.ModeOperate && mode != safety.ModeAdmin) {
		return false
	}
	if requireAdmin && mode != safety.ModeAdmin {
		return false
	}
	return *target != 0 || (allowScaleToZero && mode == safety.ModeAdmin)
}

func printSnapshot(writer io.Writer, backend *controller.SDL) {
	snapshot, err := backend.Snapshot()
	if err != nil {
		_, _ = fmt.Fprintf(writer, "Unable to read initial state: %v\n", err)
		return
	}
	for index, value := range snapshot.Axes {
		_, _ = fmt.Fprintf(writer, "  axis.%d=%d (%.3f)\n", index, value, normalizeAxis(int(value)))
	}
	for index, value := range snapshot.Hats {
		_, _ = fmt.Fprintf(writer, "  hat.%d=%s (%d)\n", index, hatName(int(value)), value)
	}
	pressed := make([]int, 0)
	for index, value := range snapshot.Buttons {
		if value != 0 {
			pressed = append(pressed, index)
		}
	}
	if len(pressed) > 0 {
		_, _ = fmt.Fprintf(writer, "  pressed buttons=%v\n", pressed)
	}
}

func formatEvent(event controller.Event) string {
	switch event.Kind {
	case controller.EventAxis:
		return fmt.Sprintf("axis.%d value=%d normalized=%.3f", event.Index, event.Value, normalizeAxis(event.Value))
	case controller.EventButton:
		state := "up"
		if event.Value != 0 {
			state = "down"
		}
		return fmt.Sprintf("button.%d %s", event.Index, state)
	case controller.EventHat:
		return fmt.Sprintf("hat.%d %s (%d)", event.Index, hatName(event.Value), event.Value)
	default:
		return string(event.Kind)
	}
}

func normalizeAxis(value int) float64 {
	return math.Max(0, math.Min(1, float64(value+32768)/65535.0))
}

func hatName(value int) string {
	if value == controller.HatCentered {
		return "centered"
	}
	parts := make([]string, 0, 2)
	for _, direction := range []struct {
		bit  int
		name string
	}{
		{controller.HatUp, "up"},
		{controller.HatRight, "right"},
		{controller.HatDown, "down"},
		{controller.HatLeft, "left"},
	} {
		if value&direction.bit != 0 {
			parts = append(parts, direction.name)
		}
	}
	if len(parts) == 0 {
		return "unknown"
	}
	sort.Strings(parts)
	return strings.Join(parts, "+")
}

func abs(value int) int {
	if value < 0 {
		return -value
	}
	return value
}

func intPointer(value int) *int {
	return &value
}
