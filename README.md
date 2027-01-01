<div align="center">

# offidia-server

A self-hosted [offidia](https://github.com/cr545l/offidia) notebook, served by a single Go binary.<br>
Edit in your browser. Your notes and the editor stay in one portable HTML file.

[![Build status](https://img.shields.io/github/actions/workflow/status/mar0b/offidia-server/release.yml?branch=main&style=flat&logo=githubactions&logoColor=white&label=build)](https://github.com/mar0b/offidia-server/actions/workflows/release.yml)
[![Container on GHCR](https://img.shields.io/badge/ghcr.io-offidia--server-2563eb?logo=docker&logoColor=white)](https://github.com/mar0b/offidia-server/pkgs/container/offidia-server)
[![Linux amd64 and arm64](https://img.shields.io/badge/linux-amd64%20%7C%20arm64-0e8595?logo=linux&logoColor=white)](.github/workflows/release.yml)
[![MIT license](https://img.shields.io/badge/license-MIT-64748b)](LICENSE)

[Quick start](#quick-start) &nbsp;·&nbsp; [Docker Compose](#docker-compose) &nbsp;·&nbsp; [Podman](examples/offidia.container) &nbsp;·&nbsp; [Storage](#notebook-storage) &nbsp;·&nbsp; [Updates](#updates)

</div>

## Quick start

Start the container on your local machine.

```sh
docker run -d --name offidia \
  -p 127.0.0.1:8080:8080 \
  -v offidia-data:/data \
  -e OFFIDIA_AUTH=none \
  ghcr.io/mar0b/offidia-server:main
```

> [!IMPORTANT]
> This example binds to **localhost** and skips login. Anyone who can reach the container can edit the notebook. For password protection, use [Docker Compose](#docker-compose).

Open **[offidia.html](http://127.0.0.1:8080/offidia.html)**. You should see the demo notebook.
Check that offidia shows a server connection before you start writing.

Stop with `docker stop offidia` and resume with `docker start offidia`.
Your notebook stays in the `offidia-data` volume.

## Docker Compose

The [Compose example](examples/compose.yaml) uses a password and a separate volume.
If you tried the quick start, stop that container first to free port 8080.

<details>
<summary><strong>Set up a password and start the server</strong></summary>

Run once from the repository root with Bash and rootful Docker on Linux.
The container runs as UID 65532 and needs read access to the password file.

```bash
cd examples
(
  set -eC
  umask 077
  read -rsp 'Choose a password: ' password
  echo
  printf '%s' "${password:?Password required}" > offidia-password
  sudo chown 65532:65532 offidia-password
  docker compose up -d --wait
)
```

Open [the notebook](http://127.0.0.1:8080/offidia.html) and sign in as **admin**.

</details>

<details>
<summary><strong>Configuration and remote access</strong></summary>

Set these under `services.offidia.environment` in [compose.yaml](examples/compose.yaml).

| Variable | Default | Purpose |
| --- | --- | --- |
| `OFFIDIA_AUTH` | `basic` | Set to `none` for anonymous reads and writes |
| `OFFIDIA_USERNAME` | `admin` | HTTP Basic username |
| `OFFIDIA_PASSWORD_FILE` | `/run/secrets/offidia-password` | Password file inside the container |
| `OFFIDIA_MAX_SIZE` | `128MiB` | Upload limit in whole MiB |
| `OFFIDIA_ALLOWED_HOSTS` | Empty | Extra hostnames for anonymous access, e.g. `offidia.lan,notes.home.arpa` |

Anonymous mode accepts `localhost` and IP literals by default. The hostname list checks
the requested host. It does not filter client IP addresses. Anyone who can write to the notebook
can change the JavaScript it runs.

For remote access, keep authentication enabled and use a dedicated hostname with an
HTTPS reverse proxy. Preserve `Host`, `Authorization`, `Origin` and conditional headers.
Allow `GET`, `HEAD`, `OPTIONS` and `PUT`.

</details>

## Notebook storage

| File | Contents |
| --- | --- |
| `/data/offidia.html` | Your notebook. Copy it to open it offline. |
| `/data/offidia.html.bak` | The previous save, kept by offidia-server. |

Each changed save replaces the previous copy. Keep independent backups and stop the
server before replacing files by hand. Avoid `docker compose down -v` as it deletes the volume.

> [!NOTE]
> When you turn on encryption, the previous save in `offidia.html.bak` may still contain
> plaintext. Reopen and unlock the notebook, make a small edit and check that it saves.
> Older backups and snapshots may still contain unencrypted notes.

If the logs say `writes disabled until restart`, stop the server and copy the entire
data directory before investigating. Check the disk and notebook files before restarting.
The health check only confirms that the server responds.

If two tabs edit the same notebook, the server rejects an outdated save.
Copy your unsaved changes before reloading that tab.

## Updates

### Server

For a Compose installation, run these commands from `examples/`.

```sh
docker compose pull
docker compose up -d --wait
```

### Editor

Back up your notebook, then use offidia’s built-in updater while connected.
A new container image only supplies the editor for new notebooks.

<details>
<summary><strong>Build from source on Linux</strong></summary>

Run these commands from the repository root after cloning or updating the checkout.
The fetch script checks the cached editor against `offidia.lock` and downloads the
pinned release if needed. It leaves your notebook untouched.

```sh
bash scripts/fetch-offidia.sh &&
  go test ./... &&
  go build -o offidia-server .
```

</details>

---

<div align="center">

Unofficial community project · [Server license](LICENSE) · [offidia license](LICENSE.offidia)

</div>
