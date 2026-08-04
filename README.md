# terraform-provider-nerdctl

A Terraform provider that manages containers on [containerd](https://containerd.io/)
hosts by wrapping the [nerdctl](https://github.com/containerd/nerdctl) CLI,
locally or over ssh. Modeled on the resource shapes of the
[kreuzwerker/docker](https://registry.terraform.io/providers/kreuzwerker/docker/latest)
provider.

containerd has no remote-manageable API like the Docker Engine API — nerdctl
is the layer that provides networking (CNI), named volumes, restart policies,
and port publishing. This provider treats the nerdctl CLI as its contract and
shells out to it (via `ssh` for remote hosts), parsing `inspect` JSON for
reads.

**Status: functional, pre-1.0.** Most container attribute changes force a
replacement (the docker provider does this for most attributes too);
`memory`, `cpus`, and `restart` update in place. Known limitations:

- `command` and `entrypoint` drift is not detected: the OCI spec merges
  them, so neither can be recovered from inspect output. `workdir` is absent
  from inspect output entirely. `user`, `hostname`, `healthcheck`, and
  `no_healthcheck` drift is tracked only when set in config (unset means
  image/runtime defaults, which inspect cannot distinguish from explicit
  values). Everything else (image, restart, networks, env, ports, labels,
  volumes, memory, cpus, privileged, cap_add, cap_drop, sysctls, tmpfs,
  log_driver, log_opts) is refreshed on read.
- `healthcheck` needs nerdctl >= 2.1.5, and `log_driver` omits `none`
  (inspect cannot tell it from the default). Capabilities are not tracked on
  privileged containers, which hold all of them.
- Network `driver` drift is not detected (`network inspect` does not report
  it) and imported networks assume `bridge`.
- Remote hosts need non-interactive ssh (key auth in your agent) and, for
  rootful containerd as a non-root user, passwordless sudo (`sudo = true`).
- For rootless containerd on remote hosts, enable lingering
  (`loginctl enable-linger <user>`) so containerd outlives ssh sessions —
  otherwise containers stop when the last session closes and provider calls
  race containerd's startup. The provider appends the sbin dirs to the remote
  `PATH` (Debian-family non-interactive ssh omits them) so CNI can find
  iptables; a POSIX login shell is assumed on the remote host.

## Build and use locally

```sh
go install .
```

Then point Terraform at your `$GOBIN` with a `dev_overrides` block in
`~/.terraformrc` (no registry publish or `terraform init` lockfile needed):

```hcl
provider_installation {
  dev_overrides {
    "kmaris/nerdctl" = "/home/you/go/bin" # your $GOPATH/bin or $GOBIN
  }
  direct {}
}
```

macOS has no native containerd, so the provider needs a Linux VM to talk
to. Lima's default template provisions rootless containerd and nerdctl and
exposes them over ssh; see the
[macOS with Lima guide](docs/guides/macos-lima.md) for the instance setup
and the matching provider block.

Registry-style docs live in `docs/`, generated from schema descriptions,
the snippets under `examples/provider`, `examples/resources`, and
`examples/data-sources`, and the page templates in `templates/` (the
provider index and the rootless-host guide carry hand-written prose there).
Regenerate after schema or template changes:

```sh
go tool tfplugindocs generate
```

## Testing

`go test ./...` runs the unit tests (argument building, inspect parsing,
refresh semantics). The acceptance suite runs real plan/apply/destroy
cycles against a real containerd host via terraform-plugin-testing and is
gated behind `TF_ACC`:

```sh
NERDCTL_TEST_HOST=ssh://host TF_ACC=1 go test -v -run TestAcc ./internal/provider/ -timeout 30m
```

- Test objects use randomized `tfacc-*` names in a dedicated containerd
  namespace (`NERDCTL_TEST_NAMESPACE`, default `tfacc`), so they never mix
  with real workloads — but host port bindings (18080, 16969) and CNI
  networks are host-global.
- Leave `NERDCTL_TEST_HOST` empty to run against local nerdctl.
- The Terraform CLI is taken from `TF_ACC_TERRAFORM_PATH`,
  `TF_ACC_TERRAFORM_VERSION`, or `PATH`, and auto-downloaded otherwise.
  The actions test skips itself below Terraform 1.14.
- `nerdctl_system_prune` is not acceptance-tested: unused-network pruning
  reaches across containerd namespaces. Its arguments are unit-tested.
- Known leftovers: the actions test writes tarballs under `/tmp` on the
  target host that the suite cannot remove.

## CI and releases

Pushes and pull requests run build, vet, gofmt, tests, and a docs-freshness
gate (regenerate + diff) in GitHub Actions. A separate Acceptance workflow
runs the full `TF_ACC` suite against real containerd on the runner itself,
in both rootless mode (set up per the rootless-host guide) and rootful mode
(the nerdctl-full release's bundled containerd, as root), each against two
nerdctl versions: a pinned floor and the latest release. The suite needs
nerdctl 2.3+ (`nerdctl_registry_image` uses `manifest inspect`), but the
pin is v2.3.2 — the oldest nerdctl-full tarball that bundles a stable
containerd; the v2.3.0/1 tarballs ship containerd v2.3.0-beta.2, whose
inspect intermittently reports an empty State right after a container
starts or restarts. A red latest
cell alongside a green pinned cell points at an upstream nerdctl change
rather than a provider regression. Pushing a `v*` tag runs
goreleaser: multi-platform zips, a GPG-signed `SHA256SUMS`, and the registry
manifest attached to the GitHub release. Two repository secrets are
required for releases: `GPG_PRIVATE_KEY` (ASCII-armored signing key) and
`PASSPHRASE`. To publish on the Terraform Registry, add the key's public
half to the registry account and publish the repository; tagged releases
are then ingested automatically. The release procedure itself — changelog
promotion, tagging, release notes — is in
[CONTRIBUTING.md](CONTRIBUTING.md).

## Provider configuration

```hcl
provider "nerdctl" {
  host         = "ssh://user@host:22" # omit to run nerdctl locally
  ssh_opts     = ["-i", "~/.ssh/deploy_key"] # extra ssh options (docker provider shape)
  sudo         = true                 # run nerdctl under `sudo -n`
  namespace    = "default"            # containerd namespace
  nerdctl_path = "nerdctl"            # binary path on the target host
}
```

ssh connections run in batch mode with a 30s connect timeout; entries in
`ssh_opts` take precedence over those defaults.

## Resources

### `nerdctl_image`

```hcl
resource "nerdctl_image" "traefik" {
  name         = "traefik:v3"
  platform     = "linux/amd64" # host platform when unset
  keep_locally = true          # leave the image on the host on destroy
}

# Or build instead of pull (requires a running buildkitd on the host):
resource "nerdctl_image" "app" {
  name = "app:dev"

  build = {
    context    = "/srv/app"
    dockerfile = "/srv/app/Dockerfile.prod" # <context>/Dockerfile when unset
    build_args = { VERSION = "1.2.3" }
  }

  # Sources are not tracked; force a rebuild when they change.
  triggers = {
    dockerfile_sha1 = filesha1("/srv/app/Dockerfile.prod")
  }
}
```

Exports `id` (the image digest) and `repo_digest`, an immutable digest
reference usable as a container `image`. Built images get theirs at build
time (a containerd nicety docker lacks), but it resolves from a registry
only after a push.

### `nerdctl_registry_image`

Pushes a local image (typically a built `nerdctl_image`) to its registry.
Refresh checks the remote manifest with `nerdctl manifest inspect`
(requires nerdctl >= 2.3) without pulling, so an image deleted from the
registry is re-pushed on the next apply. Credentials come from the host's
`nerdctl login` state.

```hcl
resource "nerdctl_registry_image" "app" {
  name = nerdctl_image.app.name # must be tagged with the registry ref

  # Re-push whenever the local image changes.
  triggers = {
    image_id = nerdctl_image.app.id
  }

  # platform / all_platforms select what to push; insecure_registry
  # allows plain-HTTP registries.
}
```

Exports `sha256_digest`, the remote manifest digest. Destroy removes only
the Terraform state — nerdctl cannot delete from a registry.

### `nerdctl_volume`

```hcl
resource "nerdctl_volume" "config" {
  name = "app_config"

  labels = {
    "some.label" = "value"
  }
}
```

Exports `mountpoint`, the backing directory on the host.

### `nerdctl_network`

```hcl
resource "nerdctl_network" "app" {
  name        = "app-net"
  driver      = "bridge"        # default; also macvlan, ipvlan
  subnet      = "10.5.0.0/24"   # auto-assigned when unset
  gateway     = "10.5.0.1"      # requires subnet
  ip_range    = "10.5.0.128/25" # allocate container IPs from a sub-range
  ipv6_subnet = "fd00:5::/64"   # enables --ipv6

  options = {
    "mtu" = "1450" # driver options passed with -o; drift not detected
  }

  labels = {
    "some.label" = "value"
  }
}
```

Exports `id`, the CNI network ID.

### `nerdctl_container`

```hcl
resource "nerdctl_container" "app" {
  name    = "app"
  image   = nerdctl_image.traefik.name
  restart = "unless-stopped" # default
  command = ["--flag=value"]

  entrypoint = "/bin/app"  # override image entrypoint binary
  user       = "1000:1000" # user[:group], image default when unset
  workdir    = "/srv"
  hostname   = "app-host"
  memory     = "512m" # docker-style size; updates in place
  cpus       = 1.5    # cores; updates in place

  read_only    = true                  # root filesystem; use tmpfs/volumes for writable paths
  security_opt = ["no-new-privileges"] # also seccomp=<file>, apparmor=<profile>, ...
  group_add    = ["video"]             # extra groups, by name or GID
  shm_size     = "128m"                # /dev/shm, 64m when unset
  pid          = "host"                # or container:<name>
  init         = true                  # needs an init binary (tini) on the host
  stop_signal  = "SIGQUIT"             # SIGTERM when unset
  stop_timeout = 5                     # seconds before the runtime kills it
  platform     = "linux/amd64"         # use the normalized os/arch form

  devices = [
    { host_path = "/dev/fuse" }, # container_path defaults to host_path, permissions to rwm
  ]

  ulimits = [
    { name = "nofile", soft = 1024, hard = 2048 },
  ]

  networks    = [nerdctl_network.app.name] # default bridge when unset
  ip          = "10.5.0.5"                  # static IPv4; needs a known subnet
  mac_address = "02:ac:ce:55:00:01"         # bridge and macvlan networks

  extra_hosts = {
    "db.internal" = "10.5.0.20"     # /etc/hosts entries; "host-gateway" works too
  }

  dns        = ["1.1.1.1"]          # host resolver config when unset
  dns_opts   = ["ndots:2"]
  dns_search = ["example.internal"]

  env = {
    SOME_VAR = "value"
  }

  ports = [
    { internal = 80, external = 8080 },            # protocol defaults to tcp
    { internal = 69, external = 69, protocol = "udp" },
  ]

  labels = {
    "some.label" = "value"
  }

  volumes = [
    { container_path = "/data", volume_name = nerdctl_volume.config.name },
    { container_path = "/etc/app", host_path = "/srv/app", read_only = true },
  ]
}
```

Each `volumes` entry takes exactly one of `host_path` (bind mount) or
`volume_name` (named volume). Containers on the same named network resolve
each other by container name; nerdctl has no `--network-alias`.

Changing `memory`, `cpus`, or `restart` updates the running container in
place with `nerdctl update` (removing a limit still replaces — update
cannot unset one); every other change replaces the container. Set
`wait = true` (with an optional `wait_timeout`, default 60s) to block
create until the healthcheck reports healthy.

### `nerdctl_compose`

Manage a compose project as a unit. The compose files live on the host
(`config_paths`); `nerdctl compose up`/`down` reconciles the services, so
Terraform tracks the project rather than each service.

```hcl
resource "nerdctl_compose" "app" {
  project_name = "app"
  config_paths = ["/opt/app/compose.yaml"]
  env_files    = ["/opt/app/.env"]
  profiles     = ["prod"]
}
```

## Actions

Imperative operations (Terraform 1.14+), mirroring the docker provider's
action set: `nerdctl_exec`, `nerdctl_container_export`,
`nerdctl_container_start`, `nerdctl_container_stop`,
`nerdctl_container_restart`, `nerdctl_image_import`, `nerdctl_image_load`,
`nerdctl_image_save`, and `nerdctl_system_prune`. Trigger them from a
resource lifecycle:

```hcl
resource "nerdctl_container" "app" {
  # ...
  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [action.nerdctl_exec.mark_ready]
    }
  }
}

action "nerdctl_exec" "mark_ready" {
  config {
    container = nerdctl_container.app.name
    command   = ["sh", "-c", "echo ready > /srv/status"]
  }
}
```

Two caveats: file paths in the archive actions (`image_save`, `image_load`,
`image_import`, `container_export`) are on the **target host**, not the
machine running Terraform; and `system_prune` is destructive to objects
Terraform does not manage.

## Data sources

`nerdctl_container`, `nerdctl_image`, `nerdctl_volume`, and `nerdctl_network`
read existing objects by name, failing when absent:

```hcl
data "nerdctl_container" "app" {
  # exports id, image, status, running, pid, restart, memory, cpus,
  # privileged, networks, labels, env, and ports
  name = "app"
}

data "nerdctl_network" "bridge" {
  name = "bridge" # exports id, subnet, gateway, labels
}

data "nerdctl_image" "existing" {
  name = "nginx:alpine" # exports id (digest)
}

data "nerdctl_volume" "existing" {
  name = "app_config" # exports mountpoint
}
```

The plural data sources — `nerdctl_containers`, `nerdctl_images`,
`nerdctl_volumes`, and `nerdctl_networks` — list objects instead of looking one
up, each element carrying the same fields as its singular counterpart. They
take zero or more repeatable `filter` blocks, passed straight through to
`nerdctl <kind> ls --filter <name>=<value>` (nerdctl ANDs them and validates
the keys). An empty data source lists everything:

```hcl
data "nerdctl_containers" "web" {
  filter {
    name   = "label"
    values = ["tier=web"]
  }
  filter {
    name   = "status"
    values = ["running"]
  }
  # .containers is a list; each element has the nerdctl_container fields
}

data "nerdctl_volumes" "all" {} # no filter → every volume
```

`nerdctl_registry_image` instead reads from the remote registry (via
`nerdctl manifest inspect`, no pull), exporting the manifest digest — key a
`nerdctl_image`'s `triggers` on it to re-pull when the remote tag moves:

```hcl
data "nerdctl_registry_image" "upstream" {
  name = "traefik:v3" # exports sha256_digest
}
```

## Importing existing objects

Every resource except `nerdctl_registry_image` imports by name (the image
reference for images, the project name for compose):

```sh
terraform import nerdctl_image.traefik traefik:v3
terraform import nerdctl_volume.config app_config
terraform import nerdctl_network.app app-net
terraform import nerdctl_container.app app
terraform import nerdctl_compose.app app
```

Container import recovers every attribute except `command`, `entrypoint`,
`workdir`, `user`, `hostname`, and `healthcheck` (see limitations above) — if
the container was started with any of these, set them in config to match
before the next apply, or the plan will propose a replacement.
Anonymous volumes from image `VOLUME` directives are not imported; they are
image-implied, not configuration.
Compose import recovers only the project name — read cannot see the compose
file paths, so set `config_paths` in config to match before applying.

Note that Traefik's docker label discovery does not work against containerd —
there is no docker socket to watch. Labels are still applied to containers,
but route Traefik with its file provider instead (see `examples/main.tf`).
