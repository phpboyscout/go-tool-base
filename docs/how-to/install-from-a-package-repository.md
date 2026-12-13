---
title: Install gtb from the apt or yum repository
description: Add gtb's apt or yum repository with the release key, then install and upgrade gtb through apt or dnf.
date: 2026-12-13
tags: [how-to, install, apt, dnf, yum, linux, packages]
authors: [Matt Cockayne <matt@phpboyscout.uk>]
---

# Install gtb from the apt or yum repository

Import the release key, add the repository once, then install and upgrade gtb with `apt` or `dnf` like any other
package. The repositories hold every stable release from the first one published there; a prerelease is only ever
downloaded by hand.

The key is the one gtb's own releases are signed with, the same key published over WKD for
`release-v2@phpboyscout.uk`. Its armoured copy is at
`https://pkg.phpboyscout.uk/go-tool-base/keys/signing-key-v2.asc`.

## apt (Debian, Ubuntu)

```bash
sudo install -d -m 0755 /etc/apt/keyrings
sudo curl -fsSL -o /etc/apt/keyrings/gtb.asc https://pkg.phpboyscout.uk/go-tool-base/keys/signing-key-v2.asc
echo "deb [signed-by=/etc/apt/keyrings/gtb.asc] https://pkg.phpboyscout.uk/go-tool-base/apt/ ./" \
  | sudo tee /etc/apt/sources.list.d/gtb.list
sudo apt update
sudo apt install gtb
```

Keep the `.asc` extension on the key file. apt reads a `signed-by` file without it as a binary keyring and fails with
an error that does not say why.

The repository is flat, so the source line ends in `./` and names no suite or component. It serves `amd64` and `arm64`.

## dnf (Fedora, RHEL and derivatives)

```bash
sudo tee /etc/yum.repos.d/gtb.repo <<'EOF'
[gtb]
name=gtb
baseurl=https://pkg.phpboyscout.uk/go-tool-base/rpm/
enabled=1
repo_gpgcheck=1
gpgcheck=0
gpgkey=https://pkg.phpboyscout.uk/go-tool-base/keys/signing-key-v2.asc
EOF
sudo dnf install gtb
```

`gpgcheck=0` is deliberate. The packages themselves are not signed, and `repo_gpgcheck=1` makes dnf verify the
signed `repomd.xml` instead. That metadata carries each package's SHA-256, so a package that does not match it is
refused.

## Upgrading

`apt upgrade` or `dnf upgrade` brings gtb up to the latest stable release. `gtb update` sees that the package manager
owns the binary and leaves it alone, and gtb no longer reminds you that a newer version exists; the package manager
is that install's update channel.

## When the release key changes

The key's file name carries its version, so a new key arrives under a new name and the old URL keeps serving the old
key. After a key change, the repository's metadata is signed by the new key, and `apt update` or `dnf` fails
verification until you fetch it. Re-run the key line above with the new file name (for apt), or change `gpgkey=`
(for dnf), as that release's notes say.
