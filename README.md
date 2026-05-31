# Hermes Profile Relay

Hermes Profile Relay exposes one OpenAI-compatible endpoint and routes requests
to Hermes profile API servers by `model`. The relay itself is a Go binary; the
Hermes plugin under `plugin/profile-relay/` is only a thin CLI wrapper.

## Build

```sh
go build -o bin/hermes-profile-relay ./cmd/hermes-profile-relay
```

For a copied plugin install, build the binary into the plugin directory instead:

```sh
mkdir -p plugin/profile-relay/bin
go build -o plugin/profile-relay/bin/hermes-profile-relay ./cmd/hermes-profile-relay
```

## Install The Hermes Plugin

Symlink install keeps the plugin connected to this checkout:

```sh
mkdir -p ~/.hermes/plugins
ln -sfn "$PWD/plugin/profile-relay" ~/.hermes/plugins/profile-relay
```

Copy install is more self-contained:

```sh
mkdir -p ~/.hermes/plugins
rm -rf ~/.hermes/plugins/profile-relay
cp -R plugin/profile-relay ~/.hermes/plugins/profile-relay
```

Enable `profile-relay` through Hermes:

```sh
hermes plugins enable profile-relay
hermes profile-relay status
```

The Python wrapper searches for the Go binary in this order:

1. `HERMES_PROFILE_RELAY_BIN`
2. `plugin/profile-relay/bin/hermes-profile-relay`
3. `plugin/profile-relay/hermes-profile-relay`
4. repository `bin/hermes-profile-relay` when the plugin is symlinked from this checkout
5. `hermes-profile-relay` on `PATH`

## Config

Default config path:

```sh
~/.hermes/profile-relay.yaml
```

Minimal example:

```yaml
listen:
  host: 127.0.0.1
  port: 18080
  key: relay-key
profiles:
  - name: work
    port: 10001
    key: work-profile-key
  - name: personal
    port: 10002
    key: personal-profile-key
```

Use a different config path through the plugin wrapper:

```sh
hermes profile-relay --config /path/to/profile-relay.yaml status
hermes profile-relay --config /path/to/profile-relay.yaml start
```

Then point OpenAI-compatible clients at:

```text
http://127.0.0.1:18080/v1/chat/completions
```

Set the request `model` to a profile name such as `work` or `personal`.
Relay authentication uses `listen.key`; per-profile upstream authentication
uses each profile's `key`.

## Verify

```sh
go test ./...
python3 -m unittest discover -s tests -v
```
