# Offidia Server releases

A successful push build on `main` publishes the same signed multi-platform
image as `ghcr.io/mar0b/offidia-server:main` and `:0.1.N`. The workflow
then creates a GitHub release and tag `v0.1.N` pointing to the tested commit.
Use the digest in the release notes to pin the exact image.

N is the Release workflow run number. Gaps are normal. A retry keeps the
same number. The workflow refuses to replace an existing automatic tag or
republish an outdated checkout. If only release creation failed, rerun the
failed job and check the repository's tag rules and Actions write permissions.
Do not reset this workflow's counter or reuse the reserved 0.1.x series.

Manual stable Git tags outside 0.1.x still publish the exact version, minor,
major and `latest` image aliases. Publish those tags in ascending order.
Automatic builds leave `latest` alone. Publishing never restarts a deployment.

Run `/offidia version` to see the server version, short revision and embedded
editor version. The editor inside an existing notebook can differ from the
template. The OCI label `org.opencontainers.image.revision` retains the full
commit. For local builds pass VERSION and REVISION as build arguments.
Without them the binary reports `dev (unknown)`.

The startup log reports the configured upload limit and authentication mode.
`backup: true` describes the enabled one-version backup mechanism. The file
is first created when a different document replaces the current one.
