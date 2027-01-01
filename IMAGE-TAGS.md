# offidia-server container tags

Each verified build on main publishes one signed multi-platform image to
`ghcr.io/mar0b/offidia-server` with three tags.

| Example | Meaning |
| --- | --- |
| `main` | Most recently published build from main. |
| `0.1.17` | Server build 17. The last number is the workflow run number. |
| `offidia-1.4.326` | Most recent build bundling editor template 1.4.326. |

Existing notebooks retain their editor when the container changes.
Run `/offidia version` to see the server version, short revision and bundled
template version. The OCI revision label contains the full commit ID.

Run numbers may have gaps. Retrying a workflow keeps its number and can
rebuild that tag. Pin by image digest for exact reproducibility. The workflow
creates no Git tags or GitHub releases and leaves `latest` untouched.
Publishing an image does not deploy it.
