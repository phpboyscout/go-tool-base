---
title: "Static release channel layout"
description: "The exact layout a static release location must have for a GTB-built tool to discover and retrieve its releases: the pointer, the per-tag manifest, every field, the publish order and what a reader refuses."
date: 2026-09-19
tags: [reference, update, release, static-channel]
authors: [Matt Cockayne <matt@phpboyscout.com>]
---

# Static release channel layout

A tool on the static release channel (spec [0203](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0203-the-static-release-channel)) discovers and retrieves its releases from a plain HTTPS location with no forge involved. This page is the contract for that location: what must be there, named how, containing what, published in which order. Anything that produces this layout is a valid target, whether it is the scaffolded GoReleaser configuration, a hand-rolled uploader or another build system.

The examples use `https://pkg.example.com/acme/mytool` as the **base URL**, which is the one value a tool is configured with. It must be an `https` URL with no user name or password in it. Plain `http` is accepted only for a loopback address such as `http://127.0.0.1:8080`, so you can try a channel on your own machine.

## Paths

| Object | Path | Mutable |
|---|---|---|
| Pointer | `<base>/latest.json` | Yes, the only one. Moved forward on each stable publish; a prerelease tag leaves it. |
| Release manifest | `<base>/<tag>/release.json` | No. Written once with the release. |
| Archives | `<base>/<tag>/<name>` | No. |
| Checksums | `<base>/<tag>/checksums.txt` | No. Written after every archive. |
| Signature | `<base>/<tag>/checksums.txt.sig` | No. Present only for a signed release. |

`<tag>` is the release's tag as the tool reports it, `v1.2.0`, with the `v`. Everything for one release sits under its tag; nothing is shared between tags. The location needs no directory listing: a reader never lists, it fetches the pointer and follows what the documents say.

A reader follows a redirect only to a URL under the base, and at most 10 of them for one request. Its `Location` is resolved first, which removes a plain `..`, and the URL it resolves to is what must be under the base. `update` stops before installing when it meets any other on the way to a file the release needs, whatever the tool requires.

## The pointer: `latest.json`

```json
{
  "schema": 1,
  "tool": "mytool",
  "tag": "v1.2.0",
  "manifest": "https://pkg.example.com/acme/mytool/v1.2.0/release.json",
  "published_at": "2026-09-19T12:20:00Z"
}
```

| Field | Type | Required | Meaning |
|---|---|---|---|
| `schema` | integer | yes | Document schema. This page describes `1`. A reader refuses a value it does not know. |
| `tool` | string | yes | The tool's name, as `project_name` in GoReleaser. |
| `tag` | string | yes | The current release's tag, semver with an optional `v`. |
| `manifest` | string | yes | Absolute URL of that release's `release.json`. Must be under the base URL. |
| `published_at` | string | yes | RFC 3339 timestamp of the publish that moved the pointer. |

## The release manifest: `<tag>/release.json`

```json
{
  "schema": 1,
  "tool": "mytool",
  "tag": "v1.2.0",
  "released_at": "2026-09-19T12:17:26Z",
  "previous": "v1.1.0",
  "checksums": "https://pkg.example.com/acme/mytool/v1.2.0/checksums.txt",
  "signature": "https://pkg.example.com/acme/mytool/v1.2.0/checksums.txt.sig",
  "notes": "",
  "downloads": [
    {
      "os": "linux",
      "arch": "amd64",
      "name": "mytool_Linux_x86_64.tar.gz",
      "url": "https://pkg.example.com/acme/mytool/v1.2.0/mytool_Linux_x86_64.tar.gz",
      "size": 23456789,
      "sha256": "ec90dd6d7f33fcaa8179a6647e0ad6e2fe17e0551b8989760ff2ce33ed907d81"
    }
  ]
}
```

| Field | Type | Required | Meaning |
|---|---|---|---|
| `schema` | integer | yes | Document schema, `1`. |
| `tool` | string | yes | The tool's name. |
| `tag` | string | yes | This release's tag. |
| `released_at` | string | yes | RFC 3339 timestamp of the build. |
| `previous` | string | yes, may be empty | The tag of the release published before this one, or `""` for the first. A tag, never a URL: the chain cannot leave the base. |
| `checksums` | string | yes | Absolute URL of `checksums.txt`, under the base. |
| `signature` | string | no | Absolute URL of the detached signature over `checksums.txt`, under the base. Omit the key for an unsigned release. |
| `rotation` | string | no | Absolute URL of the key-rotation manifest, `rotate-keys.json`, under the base. Present only on a release that carries one, after a release key has been revoked ([spec 0101](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0101-signing-key-rotation)). Requires `rotation_signature`. |
| `rotation_signature` | string | no | Absolute URL of its minisign signature, `rotate-keys.json.minisig`, under the base. Present exactly when `rotation` is. |
| `notes` | string | no | Release notes as markdown, without the release's own heading. Omit or leave empty when there are none, and `update` shows no entry for that release. |
| `downloads` | array | yes, at least one | One entry per archive. |

Each download:

| Field | Type | Required | Meaning |
|---|---|---|---|
| `os` | string | yes | Go's `GOOS`: `linux`, `darwin`, `windows`, … |
| `arch` | string | yes | Go's `GOARCH`: `amd64`, `arm64`, … |
| `name` | string | yes | The archive's file name, as it appears in `checksums.txt`. |
| `url` | string | yes | Absolute URL of the archive, under the base. |
| `size` | integer | yes | Size in bytes, greater than zero. |
| `sha256` | string | yes | Lowercase hex SHA-256 of the archive, 64 characters, the same digest `checksums.txt` carries. |

Downloads are ordered by `os` then `arch`, so the document is stable whatever order the build ran in.

## Discovery and retrieval, from the reader's side

1. Fetch `<base>/latest.json`. Refuse an unknown `schema`; refuse a `manifest` that is not under the base.
2. Fetch the manifest it names; validate it the same way.
3. Pick the download whose `os` and `arch` match the running binary. None means this release does not ship for the platform.
4. Fetch `checksums.txt` and, when named, `checksums.txt.sig`; verify the signature against the trust set and the archive against the checksum exactly as on the forge channel. The manifest's `sha256` lets a reader refuse a mismatched archive before it ever reaches the verifier.
5. To list versions, follow `previous` from manifest to manifest. To pin a version, fetch `<base>/<tag>/release.json` directly, and refuse a manifest whose `tag` is another.
6. Before installing, check that the version recorded in the binary is the one asked for ([version check](cli/update.md#version-check)).

A reader trusts nothing in a document that would take it off the base: every URL must share the base URL's scheme and host and sit under its path, compared as a request sends it, so the same path percent-encoded another way is outside. A URL that names `.` or `..` as a path segment after the base is refused, percent-encoded or not, with a backslash read as a slash and anything from a `;`, or trailing spaces, left off. `https` cannot be walked down to `http`.

Every request a gtb tool makes to the channel, from `update` and from `doctor`, sends `User-Agent: <tool>/<version>`, for example `mytool/v1.4.2`. That lets the store's request analytics count update checks per release. Nothing else identifies the caller, and a build with no version stamped sends the tool name alone. Characters a header token can't carry are replaced with `-`.

## gtb's package repositories

gtb's own store also carries its apt and yum repositories beside the releases (spec 0097). A tool built on gtb gets
none of this from the channel: it is gtb's release pipeline, not the layout.

| Object | Path | Mutable |
|---|---|---|
| apt indexes | `<base>/apt/Packages`, `Packages.gz`, `Release`, `Release.gpg` | Yes |
| yum metadata | `<base>/rpm/repodata/repomd.xml`, `repomd.xml.asc` | Yes |
| yum data | `<base>/rpm/repodata/<sha256>-{primary,filelists,other}.xml.gz` | No. Named by content, never removed. |
| Release key | `<base>/keys/signing-key-v2.asc` | No. A new key arrives under a new name. |

The indexes are the store's second mutable exception after `latest.json`. They point at each package in its tag
directory (`../v0.58.0/gtb_0.58.0_amd64.deb`), so a package is stored once. Two jobs on a stable tag write them after
goreleaser: `package-index` builds them from the store and signs `Release` and `repomd.xml` with the release key, and
`package-publish` writes the key, the yum data, then `repomd.xml` before its signature and `Packages` before
`Release` before its signature. Each mutable write is conditional on what `package-index` read, so a second publish
racing it fails rather than overwriting.

## Publishing, in order

The order is what keeps a reader safe at every instant:

1. Upload every archive.
2. Upload `checksums.txt` (and `checksums.txt.sig` when signing). On the estate's store this is the completion sentinel: a tag with `checksums.txt` is a finished publish.
3. Upload `<tag>/release.json`.
4. Only then move `<base>/latest.json` to name the new tag, with a conditional write (`If-Match` on the ETag read at the start of the publish) so two publishes cannot silently clobber each other.

A pointer that is behind (a publish that died before step 4) offers nobody a release the location does not fully hold, which is safe, and is fixed by re-running step 4. A pointer that is ahead is impossible in this order.

Nothing under `<tag>/` is ever modified or removed once published. The pointer is the one object that changes.

## Producing the documents with GoReleaser

The framework ships a tool that writes both documents from a GoReleaser `dist/`, and a project generated with `--release-channel static` gets the three pieces below in its `.goreleaser.yaml` (gtb's own carries the same). They need GoReleaser **Pro**: the manifest has to be written after `checksums.txt` and its signature exist and before anything is uploaded, and only Pro's `before_publish` hooks run in that slot (GoReleaser's `artifacts.json` is written after publishing, in both editions, so the tool does not read it).

```yaml
before_publish:
  - cmd: go tool releasemanifest --dist dist --base-url https://pkg.example.com/acme/mytool --changelog CHANGELOG.md
    artifacts: [checksum]   # the checksum artifact is one object, so the hook runs once

blobs:
  - provider: s3
    bucket: "{{ .Env.RELEASE_STORE_BUCKET }}"
    endpoint: "{{ .Env.RELEASE_STORE_ENDPOINT }}"
    directory: "acme/mytool/{{ .Tag }}"   # the base URL's path, then the tag
    extra_files:
      - glob: dist/release.json

publishers:
  - name: latest-pointer
    checksum: true
    ids: [latest-pointer]   # no archive carries this id; the checksum artifact belongs to every id, so this runs once
    env:                    # a publisher runs with a scrubbed environment; the store credentials are passed through
      - AWS_ACCESS_KEY_ID={{ .Env.AWS_ACCESS_KEY_ID }}
      - AWS_SECRET_ACCESS_KEY={{ .Env.AWS_SECRET_ACCESS_KEY }}
    cmd: bash scripts/move-pointer.sh dist/latest.json {{ .Env.RELEASE_STORE_ENDPOINT }}/{{ .Env.RELEASE_STORE_BUCKET }}/acme/mytool/latest.json
```

1. **`releasemanifest`** (`go tool releasemanifest`, declared in the framework's `go.mod` `tool` block) reads `dist/metadata.json` for the tool name, tag and date, `dist/checksums.txt` for the archives and their digests, and each archive itself: its size from the file and its `os` and `arch` from the build info of the Go binary inside, so the archive's name never matters. The binary read is the one named for the tool, which is the one `update` installs, or the first Go binary when none has that name. It reads the current pointer at the base URL to fill `previous` (empty when there is none yet) and writes `dist/release.json` and `dist/latest.json`. For a prerelease tag (`v1.2.0-rc.1`) it writes `dist/release.json` only, so the pointer stays on the last stable release. The prerelease is reachable by its tag, and is off the chain: the next stable release's `previous` names the stable tag before it, so a walk of the chain never meets the prerelease. It refuses a `dist/` with an archive that `checksums.txt` does not list, two archives for one platform, an archive holding no Go binary, or a binary whose recorded version is not the tag, because `update` would refuse it. Build in a checkout whose `HEAD` carries the tag, with Go 1.24 or later and without `-buildvcs=false`. A `main` in a nested module needs the tag with the module's prefix too. From v2 the module path needs its major version, such as `/v2`, or Go records no release. `--previous <tag>` overrides the pointer lookup. `--changelog <file>` takes the notes from the tag's section of a changelog: the body under its `## [<tag>]` or `## <tag>` heading, up to the next one. Only a `## ` line at the start of a line ends the section, and colophon indents every line of a release note after its first, so a note cannot end it early. colophon commits that section before it tags, so the tagged commit's `CHANGELOG.md` already holds it. A missing file or section is a warning, and the release goes out with no notes. `--notes <file>` supplies the notes from a file instead, and the two flags cannot be combined. A `release.json` larger than 1 MiB, the most `update` reads, is refused rather than written, so overlong notes fail the hook instead of publishing a release nobody can update to. `--changelog` needs go-tool-base v0.52.0 or later in the project's `go.mod`, because `go tool releasemanifest` runs the version pinned there. With an older pin the hook fails on the unknown flag, at release time, after the build has finished. `--rotation <dir>` carries a key-rotation manifest: when `<dir>` holds `rotate-keys.json` and `rotate-keys.json.minisig`, both are copied into `dist/` and named in `release.json` as `rotation` and `rotation_signature`. Once a release key has been revoked, the latest manifest stays committed there, so every later release carries it and a binary that skipped the release introducing it still finds it ([spec 0101](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0101-signing-key-rotation) D12). A missing or empty directory adds nothing, and one file without the other stops the release. gtb's own release passes `release/rotation`, and so does a generated project that already holds a release-rotation key. `--rotation` has the same v0.52.0 floor as `--changelog`. A carried manifest is checked before anything is written: it must verify against one of the minisign `*.pub` keys in the directory `--rotation-authority` names, and its `not_after` must be at least 30 days away. Otherwise the release stops. A manifest past `not_after` fails the update of every install that has not applied it yet, so a committed manifest has to be reissued with a later `not_after` before it gets that close. `--verify-only` applies the same checks to `--rotation` where it is and writes nothing, which is how a signed GitHub, Gitea or Codeberg forge-channel release checks the manifest it attaches; it needs no `--base-url`, and without `--rotation` it exits 2. `--verify-only` needs go-tool-base v0.53.0 or later.
2. **`blobs:`** uploads `release.json` with the archives, checksums and signature, and the rotation files when there are any, immutable like them.
3. **`publishers:`** runs last in the publish pipe (and not at all when publishing is skipped) and moves the pointer. `scripts/move-pointer.sh` (scaffolded with the channel; the framework repository carries the same file) is the conditional write of the publish order above: given the pointer file and the object's URL on the store's S3 endpoint, it exits 0 without touching the store when the pointer file is absent (a prerelease), otherwise reads the pointer's ETag with a signed `GET`, then `PUT`s `dist/latest.json` with `If-Match` on it (`If-None-Match: *` for a first release) and `Cache-Control: no-cache`, using `curl`'s own SigV4 signing (`AWS_ACCESS_KEY_ID` / `AWS_SECRET_ACCESS_KEY`, the same credentials as `blobs:`). A 412 fails the job and names the condition that failed.

The pipeline supplies `GORELEASER_KEY`, `RELEASE_STORE_ENDPOINT`, `RELEASE_STORE_BUCKET` and the store credentials; the public base URL must serve the bucket's path prefix. [Secure releases](../how-to/secure-releases.md#publishing-on-the-static-channel) is the how-to.

A publisher without GoReleaser writes both documents from this page and follows the order above.

## Related

- [Configure self-updating](../how-to/configure-self-updating.md): choosing the channel for a generated tool.
- [Secure releases](../how-to/secure-releases.md): checksums, signatures and the trust set the reader verifies against.
- [Spec 0203](https://gitlab.com/phpboyscout/go-tool-base/-/wikis/specs/0203-the-static-release-channel): the decisions behind the layout.
