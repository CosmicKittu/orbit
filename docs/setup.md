# Setup

## What the installer does

`./install.sh` builds Orbit if needed and copies these files. It needs no root.

| File | Purpose |
| --- | --- |
| `~/.local/bin/orbit` | The program |
| `~/.config/systemd/user/orbit.service` | Starts it at login |
| `~/.local/share/applications/orbit.desktop` | Orbit in the app menu |
| `~/.local/share/applications/orbit-capture.desktop` | The capture window and its shortcut |

Your data is in `~/.local/share/orbit`: `orbit.db`, a daily copy in `backups/` for seven days, and `spool/` for thoughts saved while Orbit was stopped.

## Run it by hand

```sh
systemctl --user status orbit      # is it running?
systemctl --user restart orbit
journalctl --user -u orbit -f      # the log
orbit daemon                       # run in this terminal instead; stop the service first
```

## Configuration

Most options are on the Settings page. The file `~/.config/orbit/config.toml` is only for what is needed before the database opens. All of it is optional:

```toml
listen = "127.0.0.1:4747"   # must be an address of this computer
data_dir = ""               # empty means ~/.local/share/orbit
log_level = "info"          # debug, info, warn or error
```

`ORBIT_LISTEN` and `ORBIT_DATA_DIR` override the file. The systemd service does not see variables from your shell, so use the file for it.

## The capture shortcut

The installer registers `Meta+Shift+Space` with KDE Plasma. If nothing happens when you press it:

1. Open System Settings, then Keyboard, then Shortcuts.
2. Find "Orbit: save a thought" and set the keys there. This is also where you change them.
3. If it isn't listed, choose Add New, then Command, and enter the full path, such as `/home/you/.local/bin/orbit capture`.

## Restore a backup

```sh
systemctl --user stop orbit
cd ~/.local/share/orbit
mv orbit.db orbit.db.old && rm -f orbit.db-wal orbit.db-shm
cp backups/orbit-2027-01-31.db orbit.db     # the day you want
systemctl --user start orbit
```

## Delete everything

```sh
./install.sh --uninstall
rm -r ~/.local/share/orbit ~/.config/orbit
```

## Troubleshooting

| What you see | What to do |
| --- | --- |
| "Git has no user.email set" | `git config --global user.email you@example.com` |
| Some of your commits are missing | Add your older addresses in Settings, under "Your other Git addresses" |
| A repository is listed as "not tracked" | It has none of your commits. Press Track on the Integrations page |
| "address already in use" | Another program has port 4747. Set `listen` to another port |
| "Orbit is already running with this data folder" | Stop the service before using `orbit daemon` |
