# k9s-hotas

`k9s-hotas` is a companion process that lets a joystick or HOTAS control
[k9s](https://github.com/derailed/k9s).

It can:

- inspect raw joystick axes, hats, switches, encoders, and buttons;
- interactively bind physical controls;
- navigate, open, close, and mark k9s resources;
- cycle through namespaces, Pods, Deployments, StatefulSets, and other views;
- drive the replica field in k9s's native Scale dialog with a throttle axis;
- open k9s's native workload Restart dialog;
- open k9s's native Pod/resource Delete dialog;
- delete a selected resource through an ADMIN-only held action.

Everything is read-only by default. Mutations require two explicit software
opt-ins, a physical mode change after startup, a resource-scoped k9s plugin,
and a visible confirmation.

## Architecture

```text
Joystick/HOTAS -> SDL events -> mapping -> SAFE / OPERATE / ADMIN gate
                                      |                  |
                                      | navigation       | mutation shortcut
                                      v                  v
                                  PTY -> k9s -> scoped background plugin
                                   ^                  |
                                   |                  v
                                   +---- native action request
```

The PTY confines generated keys to the child k9s process. Navigation uses
ordinary terminal sequences. Mutation buttons use reserved plugin shortcuts;
the plugin's resource scope verifies that the current view supports the action,
then asks the wrapper to inject k9s's native Scale, Restart, or Delete key. k9s
continues to own the dialog, selection, validation, and Kubernetes operation.

## Prerequisites

`k9s-hotas` targets macOS and Linux and requires Go 1.25 or newer, SDL2,
`pkg-config`, k9s, and kubectl. kubectl is optional when automatic HPA discovery
is disabled. Windows is not currently supported because the wrapper relies on a
Unix PTY and signals.

On macOS with Homebrew:

```sh
brew install go sdl2 pkg-config k9s kubectl
```

On Debian or Ubuntu, install the build dependencies with:

```sh
sudo apt-get update
sudo apt-get install build-essential libsdl2-dev pkg-config
```

Install Go, k9s, and kubectl using their upstream instructions if suitable
packages are not available for your distribution.

Build and verify:

```sh
make check
```

The binary is written to `bin/k9s-hotas`.

For a release build, override the embedded version:

```sh
make VERSION=v0.1.0 build
```

## 1. Discover the controller

Connect the throttle and list SDL devices:

```sh
./bin/k9s-hotas probe --list
```

Listen to one device by index, name, or GUID:

```sh
./bin/k9s-hotas probe --device 0
./bin/k9s-hotas probe --name VKB
./bin/k9s-hotas probe --guid 03000000...
```

Move every hat, encoder, switch, button, and throttle axis. `probe` prints the
raw control ID and value. VKB firmware profiles can expose a physical hat as
one SDL hat or as several ordinary buttons; both forms are supported.

## 2. Create navigation bindings

```sh
./bin/k9s-hotas calibrate --name VKB --output stecs.yaml
```

The wizard captures:

1. row up and down;
2. back and open;
3. mark/unmark;
4. previous and next resource type;
5. page up and down.

It stores the SDL GUID and device name. See
[`configs/stecs.example.yaml`](configs/stecs.example.yaml) for the full format.

## 3. Run read-only

```sh
./bin/k9s-hotas run --config stecs.yaml
```

The wrapper appends `--readonly` to k9s. Additional k9s flags go after `--`:

```sh
./bin/k9s-hotas run --config stecs.yaml -- --context kind-k9s-hotas -n default
```

Keyboard input continues to work alongside the controller.

## Navigation actions

| Action | k9s input |
| --- | --- |
| `nav.up` / `nav.down` | Arrow up/down |
| `nav.left` / `nav.right` | Arrow left/right |
| `page.up` / `page.down` | Page Up/Down |
| `item.open` | Enter |
| `item.mark` | Space |
| `view.back` | Escape |
| `resource.next` / `resource.previous` | Cycle `resources` and issue `:alias` |
| `view.ALIAS` | Open a specific safe resource alias |

Bindings use `button.N` or `hat.N.up|right|down|left`. A repeatable binding can
set `repeat: true`. A guarded action can set `holdMs: 1500`.

## Enabling mutation controls

Do this only after verifying every physical control in read-only mode.

First install the generated resource-scoped plugins:

```sh
mkdir -p "${HOME}/Library/Application Support/k9s/plugins"
./bin/k9s-hotas plugins \
  --output "${HOME}/Library/Application Support/k9s/plugins/k9s-hotas.yaml"
```

The generator embeds the absolute path of the current binary. Regenerate the
file if the binary moves. This path matches `k9s info` on macOS; on another
platform, use the `Plugins` location reported by `k9s info` and place the file
in a sibling `plugins/` directory.

Then edit `stecs.yaml`:

```yaml
mutations:
  enabled: true

scale:
  axis: 2                 # discovered with probe
  invert: true
  minRaw: -32768
  maxRaw: 32767
  hysteresis: 0.001       # ~0.1% axis deadband
  allowZero: false
  defaultProfile: auto
  auto:
    discoverHPA: true
    minReplicas: 1        # fallback when no matching HPA is available
    maxReplicas: 10
    kubectl: kubectl
    timeoutMs: 2000
  profiles:
    - {name: "10", minReplicas: 1, maxReplicas: 10}
    - {name: "100", minReplicas: 1, maxReplicas: 100}
    - {name: "1000", minReplicas: 1, maxReplicas: 1000, requireAdmin: true}
    - {name: "10000", minReplicas: 1, maxReplicas: 10000, requireAdmin: true}

bindings:
  # Keep the navigation bindings generated by calibrate.
  button.20:
    action: mode.safe
  button.21:
    action: mode.operate
  button.22:
    action: mode.admin
  button.30:
    action: resource.restart
  button.31:
    action: resource.scale
  button.33:
    action: scale.profile.previous
  button.34:
    action: scale.profile.next
  button.32:
    action: resource.delete
    holdMs: 1500
```

The actual button IDs are placeholders. Use `probe` to identify the fixed
three-position switch, action buttons, and two controls for profile selection.
If the middle switch position produces no distinct event, use separate buttons
for the three mode actions until switch-state inference is calibrated.

Finally, provide the second software opt-in:

```sh
./bin/k9s-hotas run --config stecs.yaml --allow-mutations
```

With both opt-ins active, the wrapper appends `--write` to k9s so a persistent
k9s read-only preference cannot silently disable the scoped action plugins.

The session always starts in **SAFE**, regardless of the physical switch's
position. Deliberately move the switch to arm another mode. The terminal tab or
window title continuously shows the safety mode, scale profile, effective
bounds, and throttle target, for example
`[OPERATE] K9s HOTAS | SCALE AUTO:HPA 3-40 =17`. It changes to
`[STOPPED] K9s HOTAS` when the wrapper exits. Disable this indicator with
`--mode-title=false` if the shell manages its own terminal title.

### Scale profiles and automatic bounds

- `AUTO` is the default profile. When Scale is requested, the background k9s
  plugin identifies the selected object and the wrapper performs a read-only
  HPA lookup. A matching HPA's `minReplicas` and `maxReplicas` become the axis
  bounds.
- Kubernetes's Scale subresource contains desired/current replicas but no
  generic minimum or maximum. If there is no matching HPA, HPA listing is not
  permitted by RBAC, `kubectl` is unavailable, or the lookup exceeds
  `timeoutMs`, AUTO uses its configured fallback bounds.
- `scale.profile.next` and `scale.profile.previous` cycle through `AUTO` and
  the manual profiles in YAML order. `scale.profile.auto` or
  `scale.profile.NAME` selects one directly.
- While the native Scale form is open, existing `page.up` / `page.down`
  controls are interpreted as previous / next profile. Outside that form they
  retain their normal paging behavior, so profile switching works without
  consuming two additional controller buttons.
- Manual profiles map the complete physical axis linearly from `minReplicas`
  to `maxReplicas`; they can be changed before or during the native Scale form.
- Profile selection is local state and is allowed in SAFE. The Scale action and
  confirmation still require OPERATE/ADMIN and all existing safety checks.
- A profile with `requireAdmin: true` can be selected in any mode for preview,
  but its Scale form opens only in ADMIN. The built-in `1000` and `10000`
  profiles use this guard by default.

### Safety behavior

- **SAFE:** navigation only.
- **OPERATE:** restart and scale are permitted.
- **ADMIN:** restart, scale, and held delete are permitted.
- Delete bindings must use at least a one-second hold; mutation actions cannot
  be configured to auto-repeat.
- `resource.scale` opens k9s's native `<Scale>` form only on scalable resource
  views. While its `Replicas` field has focus, throttle movement clears that
  field and types the current profile's replica target.
- Scaling to zero additionally requires `allowZero: true` and ADMIN mode.
- `resource.restart` opens k9s's native Restart form for workloads. On a Pod it
  opens the native Delete form; a controller-managed Pod is normally replaced,
  while a standalone Pod is not.
- `resource.delete` opens k9s's native Delete form and requires ADMIN mode.
- Moving the physical mode to a level that no longer authorizes an open native
  dialog sends Escape and cancels it. Native dialog tracking also times out and
  cancels after 30 seconds.
- All generated plugins are marked `dangerous: true`, so k9s disables them in
  read-only sessions.

### Operating native k9s dialogs

The navigation bindings continue working while a k9s dialog has focus:

- In the Scale form, move the throttle while `Replicas` is active, press the
  controls bound to `page.up` / `page.down` to choose a range, press the control
  bound to `nav.down` to focus **OK**, then press `item.open` for Enter.
- In the usual confirmation forms, **Cancel** starts focused; `nav.down` moves
  to **OK**, and `item.open` activates it.
- `view.back` sends Escape and cancels the native dialog.
- `item.mark` sends Space, so it can toggle a focused checkbox such as Force in
  k9s's Delete form.

A Pod is not itself scalable. Select its Deployment, StatefulSet, ReplicaSet,
or another resource with a Kubernetes scale subresource before invoking Scale.

Manual scaling of an HPA-managed workload may still be overwritten by the HPA;
AUTO uses the HPA's permitted range but does not disable or reconfigure the
autoscaler.

## Compatibility and testing

The native-dialog integration is tested against k9s v0.51.0. It relies on k9s's
current shortcuts and dialog focus order, so future k9s UI changes may require
an update here.

Run the local checks with:

```sh
make check
make race
```

The test suite exercises input mapping, safety gates, plugin generation, native
dialog tracking, runtime state, and scale-range resolution without contacting a
cluster or performing a live Kubernetes mutation.

## License

Licensed under the [MIT License](LICENSE).
