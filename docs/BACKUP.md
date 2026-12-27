# Back up and restore Pilot

A backup contains a PostgreSQL dump in custom format, the vault key and the private certificate authority (CA) used by agents. Pilot encrypts the archive with AES-256-GCM using a key derived with scrypt. **Keep the passphrase separate. If you lose it, you cannot restore the backup.**

Keep a separate copy of the Compose configuration, `.env`, the Pilot version, local agent identities and the data of managed services. Host volumes, external logs and provider resources are outside the archive. Restoring a backup can reactivate credentials, agents and automations that were valid when you created it.

## From the web app

Sign in as an administrator over HTTPS or a local connection and open **Settings → Backup and restore**. The Pilot Docker image supports the full workflow in your browser.

- **Create backup**. Enter a unique passphrase of at least 12 characters twice and confirm with your current administrator password. Pilot stores the encrypted file in `/state/backups` on the persistent server volume.
- **Download**. Save a copy off the server. Check that the device running your browser has enough space.
- **Verify**. Supply the passphrase to check file integrity, keys and database schema compatibility.
- **Import backup**. Select a `.pilot` file exported from this installation. Pilot keeps a fingerprint on the volume even after you delete the server copy. It rejects modified or unknown files. To move to a new installation or recover after losing the volume, use the terminal procedure below.
- **Restore**. Wait for host operations to finish. Enter the archive passphrase, your current administrator password and the exact confirmation word `RIPRISTINA`. Leave the page open during the restart. Sign in again with the restored credentials. The automatic backup contains the previous state and uses the same passphrase as the archive you restored. You can download or restore it like any other backup.
- **Delete**. Confirm with your administrator password. Remove only copies you no longer need.

A local supervisor stops and restarts Pilot during the database swap without accessing the Docker socket. Do not update or restart the container during recovery. Replacing the database leaves web backups on the volume.

## From the terminal

Use the standard Pilot Docker Compose project, Python 3 and the `cryptography` module. On Debian or Ubuntu, install the module with `sudo apt install python3-cryptography`. Run the commands from the project root and enter the passphrase when prompted.

### Create and verify a backup

```sh
python3 deploy/backup.py create backups/pilot-01.pilot
python3 deploy/backup.py verify backups/pilot-01.pilot
```

Choose a new filename each time. The server can keep running during a backup. Avoid updates and host operations until it finishes. Pilot checks integrity and reads the dump index before saving the file. The `verify` command checks authenticity, keys and the header without Docker. Periodically test a full restore on an isolated network.

### Replace the current instance

Only restore archives from trusted installations. A dump can contain SQL commands. Use the same version of Pilot and wait for deployments and other operations to finish. Allow space for a second database, the automatic backup and two temporary dumps. Each archive is limited to 60 GiB. Verification uses unnamed temporary files containing plaintext. Set `TMPDIR` to an encrypted volume if needed.

```sh
python3 deploy/backup.py restore backups/pilot-01.pilot
```

1. Check the date and schema version. Type `RIPRISTINA` to authorize replacement.
2. Pilot imports the dump into a temporary database and checks the schema version and vault key fingerprint. It revokes restored sessions, setup codes and pending invitations, cancels queued jobs and stops pending deliveries.
3. The server stops. Pilot saves and verifies `backups/prima-del-ripristino-YYYYMMDD-HHMMSS.pilot` using **the selected archive’s passphrase**. If this fails, Pilot keeps the current data.
4. Pilot replaces the keys, swaps the databases, restarts and checks `/api/health`. If the check fails, it attempts to restore the previous database and keys. On success it removes the old database and keeps the backup file.
5. Sign in using the credentials and second factor from the restored backup. Check agents, automations and providers. Actions already performed on external systems remain in effect.

To roll back, run `restore` again with the automatic backup. Pilot saves the current state first. On a new host, initialize the same Pilot version with the standard Compose configuration before restoring. Keep the old instance disconnected.

Automatic recovery requires working Docker and PostgreSQL services. Do not interrupt the command. If power fails during the swap, preserve both volumes and the automatic backup. If the keys and database no longer match, restore the automatic backup on a freshly initialized instance.

## Tests

Run `python3 -B deploy/test_backup.py` with local PostgreSQL and server images. The default server image is `pilot-v2-server:latest`. Override it with `PILOT_TEST_IMAGE`. By default the test uses a temporary project on an internal network with no published ports.

Set `PILOT_WEB_TEST=1` for the HTTP restore test or `PILOT_BROWSER_TEST=1` for the browser test. The browser test requires Node.js and Playwright with Chromium and publishes the temporary server on a free loopback port.
