# Deployment

How to run `ebookfs` as a long-lived service and mount it, locally and over the network.

## Prerequisites

`ebookfs` has no runtime dependencies. The binary is statically compiled with `CGO_ENABLED=0` and runs on any Linux system regardless of installed packages.

```bash
# Native build
CGO_ENABLED=0 go build -trimpath -o ebookfs .

# Cross-compile for an ARM server
CGO_ENABLED=0 GOOS=linux GOARCH=arm64 go build -trimpath -o ebookfs .
```

Config lives at `/etc/ebookfs/config.toml` (or wherever `--config` points). See `configs/config.example.toml` for all options. `library.inbox_temp` must be on the same filesystem as `library.root` so ingestion can finalize with `rename(2)`.

`ebookfs` refuses to start on an SMB/CIFS `library.root`, where atomic rename and file locking are unreliable. `--allow-smb` overrides this, for when you accept the risk or the mount is misdetected. On NFS, avoid the `nolock` and `local_lock` mount options if more than one host can reach the library: the startup lock then only works within one host, and `ebookfs` can't detect that.

Before deciding what `server.listen` should bind to and whether to publish the port, read [security.md](./security.md). The server has no authentication or transport encryption today.

## SQLite and filesystem behavior

The SQLite index detects the filesystem type at startup and selects the appropriate journal mode:

- **Local filesystems**: WAL (Write-Ahead Logging) journal mode. Concurrent reads, good performance.
- **NFS**: DELETE journal mode. WAL requires shared memory support, which NFS doesn't provide. DELETE mode is slower but reliable on network filesystems.
- **SMB/CIFS**: Refused by default. SMB/CIFS has unreliable atomic rename and locking behavior. If you understand the risks, pass `--allow-smb` to permit SMB mounts. When permitted, the index uses DELETE journal mode with EXCLUSIVE locking and a single connection, for one host at a time. If a client dies uncleanly, the server can hold its locks until it drops the client's handles, so the next start may report the library as locked, or wait up to a minute on the index. The `nobrl` mount option makes locks local to the client, so they no longer stop a second host, and `ebookfs` can't detect it.

Memory mapping is off on NFS and SMB/CIFS, since an I/O error on a mapped file would kill the process.

The index path defaults to `<state_dir>/.index.db`, where `state_dir` defaults to `library.root`. You can place the index on different storage (e.g., local SSD when the library is on NFS) by setting `library.index_path` explicitly. This allows you to keep the derived index on fast local storage while the library files remain on network storage, which is the recommended setup on any network mount: the filesystem check then sees a local path, and the index uses WAL.

## Mounting from a client

`9pfuse` is the tested client:

```bash
9pfuse tcp!<server-ip>!5640 /mnt/ebookfs
```

The kernel `v9fs` client should also work but is untested. The server speaks plain 9P2000 (not `9p2000.L` or `9p2000.u`), so the mount must say so:

```bash
mount -t 9p -o trans=tcp,port=5640,version=9p2000 <server-ip> /mnt/ebookfs
```

Or in `/etc/fstab`:

```
<server-ip>  /mnt/ebookfs  9p  trans=tcp,port=5640,version=9p2000,_netdev,nofail  0  0
```

`nofail` and `_netdev` let the client boot even when the server is unreachable.

## Local loopback mount on the server host

The server host can mount its own 9P export over loopback so that any local process interacts with the library through ordinary filesystem operations. This is what lets external tools (LazyLibrarian, scripts, cron jobs) drop files into `inbox/` without speaking 9P themselves.

With the filesystem mounted at `/mnt/ebookfs`, a downloader's post-processing destination becomes `/mnt/ebookfs/inbox/`. A `cp` into that directory translates to `Tcreate`+`Twrite`+`Tclunk` on the loopback connection, triggering the same ingestion pipeline as a remote write.

## Docker

See the README for the Docker build and run commands. The container listens on 5640 and expects the library volume at `/var/lib/ebookfs/library`.

## HTTP reverse proxy

The OPDS catalog and kosync endpoints speak plain HTTP. Bind `http.listen` to loopback and put a TLS-terminating proxy in front. Set `http.base_url` to the public URL so generated links are absolute and correct regardless of the `Host` header a client sends.

Caddy (auto-TLS, no separate certificate files):

```caddyfile
ebooks.example.com {
    reverse_proxy 127.0.0.1:8080
}
```

nginx:

```nginx
server {
    listen 443 ssl;
    server_name ebooks.example.com;

    ssl_certificate     /etc/letsencrypt/live/ebooks.example.com/fullchain.pem;
    ssl_certificate_key /etc/letsencrypt/live/ebooks.example.com/privkey.pem;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_set_header Host $host;
        proxy_set_header X-Forwarded-Proto https;
    }
}
```

In `config.toml`:

```toml
[http]
listen = "127.0.0.1:8080"
base_url = "https://ebooks.example.com"
```

## Backups

The library is plain files and the SQLite index is a derived cache, rebuilt from the filesystem whenever startup finds the two disagree (adrs/0022-reindex-only-on-drift.md). Any file-based backup tool pointed at `library.root` captures everything; `.index.db`, `.inbox-tmp/` and `.trash/` can be excluded. Keep `.last-id`: it records the highest book id ever issued, so a rebuilt index never hands a deleted book's id to a new one.
