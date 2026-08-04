---
page_title: "Running on macOS with Lima"
subcategory: ""
description: |-
  Using a Lima VM as the provider's containerd host on macOS: instance
  setup, BuildKit, the ssh provider block, and how host paths resolve.
---

# Running on macOS with Lima

macOS has no native containerd, so the provider needs a Linux VM.
[Lima](https://lima-vm.io/) asks for the least ceremony: its default
template provisions rootless containerd and nerdctl, and it exposes the
instance over ssh — the same shape this provider already speaks to remote
Linux hosts.

Everything below is the macOS equivalent of the
[rootless host guide](rootless-host); Lima does steps 1 through 3 of it for
you.

## 1. Create the instance

```sh
brew install lima
limactl start --name=default
```

The default template installs rootless containerd (`user`) and leaves
rootful containerd (`system`) off, so the provider needs no `sudo = true`.
On macOS 13.5 and later the VM runs on Virtualization.framework rather
than QEMU.

Confirm the bundled nerdctl is new enough — `nerdctl_registry_image` needs
2.3 or later, and Lima 2.2 ships nerdctl 2.3.5:

```sh
limactl shell default nerdctl version
```

## 2. Install BuildKit — only for `nerdctl_image` builds

The default template provisions containerd and nerdctl but not buildkitd,
which `nerdctl build` requires:

```sh
limactl shell default containerd-rootless-setuptool.sh install-buildkit
```

Skip this if you only ever pull images.

## 3. Point the provider at the instance

Lima writes a per-instance ssh config at `~/.lima/<instance>/ssh.config`,
containing a `Host lima-<instance>` stanza with the user, port, and
identity file already filled in. Hand that file to `ssh_opts` and the
provider needs nothing else:

```terraform
provider "nerdctl" {
  host     = "ssh://lima-default"
  ssh_opts = ["-F", "/Users/you/.lima/default/ssh.config"]
}
```

Give `-F` an absolute path — the provider execs `ssh` directly rather than
through a shell.

Prefer this over the `nerdctl.lima` wrapper and `nerdctl_path`. The wrapper
shells through `limactl shell`, stacking a second round of quoting on top
of the provider's own, and it only works in rootless mode.

## 4. Verify resource limits

Rootless `memory` and `cpus` limits need the cgroup controllers delegated
to the VM user's systemd slice:

```sh
limactl shell default nerdctl run --rm --memory 128m alpine echo ok
```

If that fails, apply the delegation drop-in from
[step 4 of the rootless host guide](rootless-host) *inside the VM*
(`limactl shell default`), then restart the instance with
`limactl stop default && limactl start default`.

## Running the acceptance suite against the VM

The suite builds its own provider block from `NERDCTL_TEST_HOST` and passes
no `ssh_opts`, so `ssh` has to resolve `lima-default` unaided. Pull Lima's
config into your own by adding this line at the **top** of `~/.ssh/config`
(ssh keeps the first value it obtains for each parameter, so an `Include`
below a `Host *` stanza may be shadowed):

```
Include ~/.lima/default/ssh.config
```

Then:

```sh
NERDCTL_TEST_HOST=ssh://lima-default TF_ACC=1 \
  go test -v -run TestAcc ./internal/provider/ -timeout 30m
```

The suite uses only VM-internal absolute paths (`/tmp`, `/etc`, `/srv`), so
it needs no host mounts — but it does need BuildKit from step 2 for the
`nerdctl_image` build tests.

## Host paths are VM paths

Every filesystem path in provider config is interpreted inside the VM, not
on macOS — `volumes` `host_path`, `build.context`, and the file arguments
to the archive actions (`nerdctl_image_save`, `nerdctl_image_load`,
`nerdctl_image_import`, `nerdctl_container_export`).

Lima mounts your macOS home directory **read-only** into the VM at the same
path (`/Users/you`), so read-only binds and build contexts under your home
directory resolve identically on both sides:

```terraform
resource "nerdctl_image" "app" {
  name = "app:dev"

  build = {
    context = "/Users/you/src/app" # readable in the VM at the same path
  }
}
```

Writes are the exception. Anything the container or an action writes back
to a home path fails on the read-only mount; target a VM-local path such as
`/tmp` instead, or start the instance with a writable mount
(`limactl start --mount-writable`, or `--mount <dir>:w` for a single
directory). Since Lima v2.0, `/tmp/lima` is no longer mounted by default.

## Published ports

Lima forwards published container ports out to `127.0.0.1` on macOS
automatically, so a container started with
`ports = [{ internal = 80, external = 8080 }]` is reachable at
`http://127.0.0.1:8080` from the host with no extra configuration.
