# Opt-in SSH commit signing in Docker agent sandboxes

This startup feature forwards an operator-selected SSH agent socket, **not private
key bytes**. It is disabled by default. It does not mount HOME, .ssh, .gitconfig,
or a Docker socket, and does not change container privilege or ownership.

## Prerequisites and activation

On the ctgbot host, configure Git's global file with:

- commit.gpgsign=true
- gpg.format=ssh
- user.signingkey: one Ed25519 public key (inline key::ssh-ed25519 ..., or an
  absolute key path with an accessible associated .pub file, or an explicit .pub).
  Public files must be regular files (no symlinks), at most 64 KiB.
  A ~/ prefix is supported. Relative paths and other key types are not supported.

The opt-in reads only those three global values, with Git includes disabled.
It never reads the private-key path or imports credential helpers, signer
programs, or the rest of the host configuration. Missing/malformed settings fail
startup with an actionable error; opt-in does not silently select unsigned mode.

A root operator sets the existing config surface's git.ssh-agent-socket to an
absolute source socket path. It is not inferred from ambient SSH_AUTH_SOCK.
For Docker Desktop this may be /run/host-services/ssh-auth.sock, which exists
in the daemon VM rather than the CLI host. No host Stat check is required.
Commas/control characters are rejected because Docker's mount syntax cannot
represent them safely through the current mount builder.

Restart ctgbot to resolve these startup defaults. Rebuild/upgrade the selected
Docker images (both generic development bases now include openssh-client),
then refresh the selected thread containers through the normal container flow.
No per-thread key copying or manual package installation is needed. Existing
containers must be refreshed to acquire the new mount/environment; removing the
opt-in also requires refresh to revoke it from existing containers.

Normal non-null Docker thread sandboxes receive one socket bind mount at
/ctgbot/ssh-agent.sock plus SSH_AUTH_SOCK and three GIT_CONFIG_COUNT entries.
Existing valid, unrelated command-scoped Git entries are preserved. Conflicting,
duplicate, or malformed config environment is rejected, not overwritten.
Auth/null-thread sandboxes and local/backend runtimes receive none of this.
Docker mount/access errors are errors; there is no unsigned retry/fallback.

## Security and operations

**The agent can USE the keys exposed by the socket**, including for SSH
authentication, not just Git signatures. Use a dedicated signing agent/key
rather than exposing your general-purpose agent with unrelated identities.
Private bytes remain with the host agent, but socket access is still a
significant delegated capability.

The configured container process must have socket access (see optional group
setting below). This feature does
not chmod/chown the socket or retry as root. Keep the agent/socket alive for
container lifetime. If an agent restart recreates its Unix socket inode/path,
refresh affected containers to obtain a fresh bind mount; do not assume the old
mount follows recreation. Socket existence/access and actual signing require
separate acceptance testing on the intended work laptop.

Injected Git settings are defaults, **not immutable policy**: agents can use
explicit command-line overrides/change their environment. Repository/global
configuration inside a container remains outside this feature's control.
Signature trust/allowed-signers verification is separate from producing a
signature; this feature does not install an allowed-signers file.

There is no GPG, custom signer, 1Password, key provisioning, live-agent probing,
or credential framework here. Live signed-commit acceptance, host key loading,
and verification must be coordinated separately by the operator.

## Recovery and file trust

Invalid opted-in host signing settings fail runtime startup. This may also
prevent a one-shot ctgbot config command from starting. Repair the host-global
signing settings/public key first, or edit the operator-owned ctgbot config file
directly to remove/empty git.ssh-agent-socket, then restart. Do not rely on the
config CLI being available to recover a failed startup.

Public file reads compare preflight identity with the opened regular file and
bound the actual read to 64 KiB. The operator must trust the host parent
directories and exclude same-user tampering. These checks are not openat-rooted
filesystem containment or a race-free filesystem guarantee.

## Optional socket supplementary group

For a socket such as Docker Desktop's root:root 0660 bridge, a root operator can
explicitly add its numeric group to signing thread sandboxes:

    /config set git.ssh-agent-group 0

The default is empty: no supplementary group is added. Explicit zero is valid,
not treated as unset. Other decimal GIDs in 0..4294967294 are supported; negative,
named, malformed, and out-of-range values are rejected. Set the value to an empty
string to clear it. A configured group has no effect when git.ssh-agent-socket
is unset. No group is inferred from host filesystem metadata.

Restart ctgbot and refresh only the selected containers to apply or remove this
startup option. No image rebuild is needed solely for the group option.
Docker receives one --group-add <gid>; UID/primary GID (e.g. 1000:1000), HOME
ownership, images, sudo, seccomp, capabilities, and other policies are unchanged.
Auth/null-thread, local, and backend runtimes gain no signing group.

Supplementary membership grants process-wide group access, not a per-socket
ACL. Real container id output, socket/agent accessibility and a signed commit
must be verified separately by the operator on the remote host. Argv/unit tests
do not establish those live results.
