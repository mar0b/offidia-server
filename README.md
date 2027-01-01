<div align="center">

# offidia-server

[**offidia**](https://github.com/cr545l/offidia) by [Dong-hun. Lim](https://github.com/cr545l) keeps your notes and the editor in one HTML file.<br>
This unofficial server lets you open that file in your browser and save changes back to your own machine.

[![Build status](https://img.shields.io/github/actions/workflow/status/mar0b/offidia-server/release.yml?branch=main&style=flat&logo=githubactions&logoColor=white&label=build)](https://github.com/mar0b/offidia-server/actions/workflows/release.yml)
[![Container on GHCR](https://img.shields.io/badge/ghcr.io-offidia--server-2563eb?logo=docker&logoColor=white)](https://github.com/mar0b/offidia-server/pkgs/container/offidia-server)
[![Linux amd64 and arm64](https://img.shields.io/badge/linux-amd64%20%7C%20arm64-0e8595?logo=linux&logoColor=white)](.github/workflows/release.yml)
[![MIT license](https://img.shields.io/badge/license-MIT-64748b)](LICENSE)

[Quick start](#quick-start) · [Password protection](#password-protection) · [Backups](#backups) · [More options](#more-options)

</div>

![The Website redesign page in the offidia demo notebook, with the page list on the left and Edit at the top right](docs/offidia.png)

*The editor and sample notebook shown above are part of [offidia](https://github.com/cr545l/offidia). You can also [download offidia](https://github.com/cr545l/offidia/releases/latest) and use it offline without a server.*

## Quick start

You’ll need Docker running on the computer where you’ll open the notebook.
This example uses **no password**. Keep the port bound to `127.0.0.1` and use it only on a trusted machine.

### 1. Start the server

Paste this into a Linux or macOS terminal. Docker downloads the image on the first run.

```sh
docker run -d --name offidia \
  -p 127.0.0.1:8080:8080 \
  -v offidia-data:/data \
  -e OFFIDIA_AUTH=none \
  ghcr.io/mar0b/offidia-server:main
```

### 2. Open your notebook

Go to **[http://127.0.0.1:8080/offidia.html](http://127.0.0.1:8080/offidia.html)**.
The first page is **Getting started**. Select **Demo: Website redesign** in the sidebar to see the page pictured above.

### 3. Save your first note

Click **Edit** in the top right and type a few words. Wait for the save to finish,
then reload the page. If your words are still there, you’re ready to go.

Docker keeps your notebook in a volume called `offidia-data`. You only need the long command once.

| Action | Command |
| --- | --- |
| Stop the server | `docker stop offidia` |
| Start it again | `docker start offidia` |
| Check the server logs | `docker logs offidia` |

## Password protection

For a password-protected notebook, use the [Docker Compose example](examples/compose.yaml).
It creates a **separate notebook**. Your quick start notes stay in `offidia-data`.
If the first container is running, stop it with `docker stop offidia` to free port 8080.

<details>
<summary><strong>Set up Docker Compose on Linux</strong></summary>

With Git, Bash and rootful Docker installed, download the repository and choose a password.
The password file must be readable by the container user (UID 65532).

```bash
git clone https://github.com/mar0b/offidia-server.git &&
cd offidia-server/examples &&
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

## Backups

Your notes and the editor live together in `/data/offidia.html`. To keep an offline copy,
wait for your changes to save and run this from the quick start computer.

```sh
docker cp offidia:/data/offidia.html ./my-notebook.html
```

Open `my-notebook.html` in your browser to check the copy. Use a new filename for each
backup you want to keep. Changes to the offline copy stay on your computer.

The server keeps one previous save in `/data/offidia.html.bak`. Each changed save replaces it.
**Avoid `docker compose down -v`** because it deletes the Compose volume.

> [!NOTE]
> When you turn on encryption, the previous save in `offidia.html.bak` may still contain
> plaintext. Reopen and unlock the notebook, make a small edit and check that it saves.
> Older backups and snapshots may still contain unencrypted notes.

## More options

<details>
<summary><strong>Troubleshooting</strong></summary>

If the logs say `writes disabled until restart`, stop the server and copy the entire
data directory before investigating. Check the disk and notebook files before restarting.
The health check only confirms that the server responds.

If two tabs edit the same notebook, the server rejects an outdated save.
Copy your unsaved changes before reloading that tab.

</details>

<details>
<summary><strong>Update the server or editor</strong></summary>

**Quick start** — Back up your notebook, then run these commands. The volume stays in place.

```sh
docker pull ghcr.io/mar0b/offidia-server:main &&
  docker stop offidia &&
  docker rm offidia
```

Repeat [step 1](#1-start-the-server) to use the new image with your existing volume.

**Docker Compose** — Run these commands from `offidia-server/examples/`.

```sh
docker compose pull
docker compose up -d --wait
```

**Editor**

Back up your notebook, then use offidia’s built-in updater while connected.
A new container image only supplies the editor for new notebooks.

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

[Original offidia project](https://github.com/cr545l/offidia) · [Server license](LICENSE) · [offidia license](LICENSE.offidia)

</div>
