# Kosync: Reading Progress Synchronization

Kosync is a progress synchronization protocol used by KOReader to sync reading positions across devices. ebookfs implements a kosync-compatible server that integrates with your library to automatically track reading progress and update book statuses.

When enabled, the server listens at `/sync/`.

## Configuration

Enable kosync by adding credentials to your config file:

```toml
[kosync]
enable = true
username = "myuser"
password = "mypassword"
reading_threshold = 0.05
read_threshold = 0.95
```

### Credentials

Kosync uses pre-provisioned credentials only. User registration is disabled.

- **username**: The username KOReader will use to authenticate
- **password**: The password in plaintext. ebookfs hashes it to MD5 at startup, which is what KOReader sends

Configure the same username and password in KOReader's kosync plugin settings.

### Status Thresholds

ebookfs automatically updates book statuses based on reading progress:

- **reading_threshold** (default: 0.05 = 5%): When progress reaches this percentage, the book status changes from "unread" to "reading"
- **read_threshold** (default: 0.95 = 95%): When progress reaches this percentage, the book status changes to "read"

Status transitions are one-way: once a book is marked "read", it will not be downgraded to "reading" or "unread" even if progress decreases.

## Storage

Each book's document IDs and current progress live in a sidecar at `{library_root}/{author}/{title} ({id})/.sidecar/kosync.json`.

The map from document ID to book is held in memory and rebuilt from the sidecars at every startup, at one small read per book. Persisting it would give the document IDs a second copy to drift from the sidecars. During the rebuild:
- A book without a sidecar gets one, with the document ID computed from the book file
- A book with a corrupt sidecar is skipped and logged as an error. The file is left untouched, so its progress can still be recovered by hand

## Protocol Compatibility

- **Endpoints**: `/sync/healthcheck`, `/sync/users/auth`, `/sync/syncs/progress`
- **Authentication**: HTTP headers `X-Auth-User` and `X-Auth-Key`
- **Document ID**: Partial MD5 algorithm (12 samples at geometric offsets) matching KOReader's `partial_md5_checksum`

KOReader clients should work without modification when configured with the ebookfs server URL.

## Troubleshooting

### Kosync not working

1. **Check logs**: Look for "kosync: computed document ID" messages during book ingest
2. **Verify credentials**: Ensure `enable = true`, and that username and password match in both ebookfs config and KOReader
3. **Check index**: Look for "kosync: index restored" in logs
4. **Verify sidecars**: Check that `{library_root}/{author}/{title} ({id})/.sidecar/kosync.json` exists for books you're reading

### Progress not syncing between devices

1. Ensure both devices are configured with the same ebookfs server URL
2. Verify the same username and password are used on both devices
3. Check that the book's document ID matches (visible in the sidecar file)
4. Look for "kosync: updated book status" messages in logs when progress is received

### Document ID mismatch

If KOReader computes a different document ID than ebookfs, the book file was probably changed outside ebookfs after ingest. An edit made through ebookfs records the new ID itself and keeps the old ones. To recompute it:
1. Delete the book's `.sidecar/kosync.json`
2. Restart ebookfs. Startup computes the document ID from the current file and writes a new sidecar

The book's stored progress is lost, and the device's next sync stores it again. Re-ingesting does not work, since ingest refuses a book the library already holds.

### Corrupt sidecar

The book's progress does not sync until the sidecar is fixed. To start over, delete it and restart, as for a document ID mismatch. The progress it held is lost.

## Limitations

- Single user only: kosync supports one pre-provisioned account per ebookfs instance
- No encryption: progress data is stored in plain JSON files
- No conflict resolution: last write wins (matches kosync protocol specification)
